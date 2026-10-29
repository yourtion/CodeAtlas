package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/api/handlers"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/client"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func gitIndexRequest(t *testing.T, repoID, name, pathValue, comment string) client.IndexRequest {
	t.Helper()
	content := []byte("package sample\nfunc Entry(){ Helper() }\nfunc Helper(){}\n// " + comment + "\n")
	blob, err := source.GitObjectID("sha1", "blob", content)
	require.NoError(t, err)
	raw, err := hex.DecodeString(blob)
	require.NoError(t, err)
	tree := append([]byte("100644 "+pathValue+"\x00"), raw...)
	treeID, err := source.GitObjectID("sha1", "tree", tree)
	require.NoError(t, err)
	commit := []byte("tree " + treeID + "\nauthor Test <test@example.invalid> 0 +0000\ncommitter Test <test@example.invalid> 0 +0000\n\nfixture\n")
	revision, err := source.GitObjectID("sha1", "commit", commit)
	require.NoError(t, err)
	sum := sha256.Sum256(content)
	fid, entry, helper := uuid.NewString(), uuid.NewString(), uuid.NewString()
	entryStart, helperStart := bytes.Index(content, []byte("func Entry")), bytes.Index(content, []byte("func Helper"))
	return client.IndexRequest{RepoID: repoID, RepoName: name, CommitHash: revision, Options: client.IndexOptions{SkipVectors: true, IdentityScheme: schema.RepositoryIdentityV1}, ParseOutput: schema.ParseOutput{
		SourceManifest: &source.GitManifest{Version: 1, Algorithm: "sha1", Revision: revision, Selection: "indexed_files", Commit: commit, Trees: map[string][]byte{treeID: tree}, Files: []source.ManifestFile{{Path: pathValue, Content: content}}},
		Metadata:       schema.ParseMetadata{Version: "test", TotalFiles: 1, SuccessCount: 1},
		Files: []schema.File{{FileID: fid, Path: pathValue, Language: "go", Checksum: hex.EncodeToString(sum[:]), Size: int64(len(content)),
			Symbols: []schema.Symbol{{SymbolID: entry, FileID: fid, Name: "Entry", Kind: schema.SymbolFunction, Signature: "func Entry()", Span: schema.Span{StartLine: 2, EndLine: 2, StartByte: entryStart, EndByte: helperStart - 1}}, {SymbolID: helper, FileID: fid, Name: "Helper", Kind: schema.SymbolFunction, Signature: "func Helper()", Span: schema.Span{StartLine: 3, EndLine: 3, StartByte: helperStart, EndByte: helperStart + len("func Helper(){}")}}},
			Nodes:   []schema.ASTNode{{NodeID: uuid.NewString(), FileID: fid, Type: "source_file", Span: schema.Span{StartLine: 1, EndLine: 4, EndByte: len(content)}}},
		}}, Relationships: []schema.DependencyEdge{{EdgeID: uuid.NewString(), SourceID: entry, TargetID: helper, EdgeType: schema.EdgeCall, SourceFile: pathValue, TargetFile: pathValue}},
	}}
}

func sendFixture(t *testing.T, router http.Handler, method, path string, body interface{}) *httptest.ResponseRecorder {
	t.Helper()
	var data []byte
	if body != nil {
		var err error
		data, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func indexFixture(t *testing.T, router http.Handler, request client.IndexRequest) source.ReadScope {
	t.Helper()
	response := sendFixture(t, router, http.MethodPost, "/api/v1/index", request)
	require.Equal(t, 200, response.Code, response.Body.String())
	var receipt struct {
		Summary struct {
			Publication models.IndexPublication `json:"index_publication"`
		} `json:"summary"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &receipt))
	require.Equal(t, source.GitContentVerified, receipt.Summary.Publication.RevisionStatus)
	require.NotNil(t, receipt.Summary.Publication.Manifest)
	require.Equal(t, 1, receipt.Summary.Publication.Manifest.Files)
	return source.ReadScope{RepoID: request.RepoID, Revision: request.CommitHash, Generation: receipt.Summary.Publication.Generation}
}

func readIndexSymbols(t *testing.T, router http.Handler, scope source.ReadScope) models.ScopedSymbols {
	t.Helper()
	query := url.Values{"generation": {scope.Generation}, "revision": {scope.Revision}}
	response := sendFixture(t, router, "GET", "/api/v1/repositories/"+scope.RepoID+"/files?"+query.Encode(), nil)
	require.Equal(t, 200, response.Code, response.Body.String())
	var files models.ScopedFiles
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &files))
	require.Len(t, files.Files, 1)
	query.Set("repo_id", scope.RepoID)
	response = sendFixture(t, router, "GET", "/api/v1/files/"+files.Files[0].FileID+"/symbols?"+query.Encode(), nil)
	require.Equal(t, 200, response.Code, response.Body.String())
	var symbols models.ScopedSymbols
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &symbols))
	return symbols
}

func TestGitVerifiedPublicationRejectsTamperingAndPreservesOldGeneration(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(1)
	router := NewServer(db.DB, nil).SetupRouter()
	request := gitIndexRequest(t, uuid.NewString(), "git-verified", "main.go", "中文 CRLF")
	scope := indexFixture(t, router, request)
	symbols := readIndexSymbols(t, router, scope)
	require.Equal(t, source.GitContentVerified, symbols.Symbols[0].SourceRef.RevisionStatus)
	for _, scenario := range []string{"commit", "matching_fake_checksum", "tree", "bad_span", "extra_file", "wrong_revision", "legacy_mode"} {
		t.Run(scenario, func(t *testing.T) {
			data, err := json.Marshal(request)
			require.NoError(t, err)
			var bad client.IndexRequest
			require.NoError(t, json.Unmarshal(data, &bad))
			switch scenario {
			case "commit":
				bad.ParseOutput.SourceManifest.Commit = append(bad.ParseOutput.SourceManifest.Commit, 'x')
			case "matching_fake_checksum":
				body := append(bad.ParseOutput.SourceManifest.Files[0].Content, []byte("// forged\n")...)
				bad.ParseOutput.SourceManifest.Files[0].Content = body
				sum := sha256.Sum256(body)
				bad.ParseOutput.Files[0].Checksum = hex.EncodeToString(sum[:])
				bad.ParseOutput.Files[0].Size = int64(len(body))
			case "tree":
				for id := range bad.ParseOutput.SourceManifest.Trees {
					bad.ParseOutput.SourceManifest.Trees[id] = []byte("fake")
				}
			case "bad_span":
				bad.ParseOutput.Files[0].Symbols[0].Span.EndByte = 10000
			case "extra_file":
				bad.ParseOutput.SourceManifest.Files = append(bad.ParseOutput.SourceManifest.Files, source.ManifestFile{Path: "extra.go"})
			case "wrong_revision":
				bad.CommitHash = strings.Repeat("f", 40)
			case "legacy_mode":
				bad.Options.IdentityScheme = schema.LegacyIdentity
			}
			response := sendFixture(t, router, "POST", "/api/v1/index", bad)
			require.Equal(t, 400, response.Code, response.Body.String())
			current, err := models.NewRepositoryRepository(db.DB).GetByID(context.Background(), request.RepoID)
			require.NoError(t, err)
			require.Equal(t, scope.Generation, current.Metadata["index_publication"].(map[string]interface{})["generation"])
		})
	}
	firstBad := gitIndexRequest(t, uuid.NewString(), "bad-first", "main.go", "bad")
	firstBad.ParseOutput.SourceManifest.Commit = append(firstBad.ParseOutput.SourceManifest.Commit, 'x')
	response := sendFixture(t, router, "POST", "/api/v1/index", firstBad)
	require.Equal(t, 400, response.Code)
	absent, err := models.NewRepositoryRepository(db.DB).GetByID(context.Background(), firstBad.RepoID)
	require.NoError(t, err)
	require.Nil(t, absent)
	next := gitIndexRequest(t, request.RepoID, request.RepoName, "renamed.go", "B")
	scopeB := indexFixture(t, router, next)
	_, err = models.NewRepositoryRepository(db.DB).ReadFiles(context.Background(), scope)
	require.ErrorIs(t, err, models.ErrScopeUnavailable)
	newSymbols := readIndexSymbols(t, router, scopeB)
	require.Equal(t, "renamed.go", newSymbols.File.Path)
	failure := gitIndexRequest(t, request.RepoID, request.RepoName, "failed.go", "C")
	failure.ParseOutput.Files[0].Nodes[0].Type = strings.Repeat("x", 101)
	response = sendFixture(t, router, "POST", "/api/v1/index", failure)
	require.Equal(t, 500, response.Code, response.Body.String())
	still, err := models.NewRepositoryRepository(db.DB).ReadFiles(context.Background(), scopeB)
	require.NoError(t, err)
	require.Equal(t, "renamed.go", still.Files[0].Path)
	require.Zero(t, db.Stats().InUse)
}

func TestScopedSearchQAChunksAndRelationships(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(1)
	embedding := make([]float32, 1024)
	embedding[0] = 1
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if db.Stats().InUse != 0 {
			t.Error("model request ran while holding the scoped SQL connection")
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"data": []interface{}{map[string]interface{}{"index": 0, "embedding": embedding}}})
	}))
	defer model.Close()
	router := NewServer(db.DB, &ServerConfig{EmbedderConfig: &handlers.EmbedderConfig{APIEndpoint: model.URL, Model: "test", Dimensions: 1024, MaxRetries: 0, MaxRequestsPerSecond: 100}}).SetupRouter()
	a := gitIndexRequest(t, uuid.NewString(), "query-a", "main.go", "A")
	b := gitIndexRequest(t, uuid.NewString(), "query-b", "main.go", "B")
	sa, sb := indexFixture(t, router, a), indexFixture(t, router, b)
	aSymbols, bSymbols := readIndexSymbols(t, router, sa), readIndexSymbols(t, router, sb)
	byName := func(symbols models.ScopedSymbols, name string) string {
		for _, s := range symbols.Symbols {
			if s.Name == name {
				return s.SymbolID
			}
		}
		t.Fatalf("missing %s", name)
		return ""
	}
	entryA, helperA, helperB := byName(aSymbols, "Entry"), byName(aSymbols, "Helper"), byName(bSymbols, "Helper")
	var chunkIDs []string
	for _, symbols := range []models.ScopedSymbols{aSymbols, bSymbols} {
		for _, symbol := range symbols.Symbols {
			id := uuid.NewString()
			require.NoError(t, models.NewVectorRepository(db.DB).Create(context.Background(), &models.Vector{VectorID: id, EntityID: symbol.SymbolID, EntityType: "symbol", Embedding: embedding, Content: symbol.Name + " sample function", Model: "test"}))
			chunkIDs = append(chunkIDs, id)
		}
	}
	scopes := []source.ReadScope{sa, sb}
	for _, mode := range []string{"keyword", "vector", "hybrid"} {
		response := sendFixture(t, router, "POST", "/api/v1/search", map[string]interface{}{"query": "Entry", "mode": mode, "scopes": scopes, "limit": 10})
		require.Equal(t, 200, response.Code, response.Body.String())
		var results client.SearchResponse
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &results))
		require.Len(t, results.Scopes, 2)
		require.GreaterOrEqual(t, len(results.Results), 2)
		for _, result := range results.Results {
			require.NotNil(t, result.SourceRef)
			require.Equal(t, source.GitContentVerified, result.SourceRef.RevisionStatus)
		}
	}
	response := sendFixture(t, router, "POST", "/api/v1/qa", map[string]interface{}{"query": "Entry", "mode": "keyword", "scopes": scopes, "include_source": true})
	require.Equal(t, 200, response.Code, response.Body.String())
	var qaResponse client.QAResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &qaResponse))
	require.Len(t, qaResponse.Scopes, 2)
	require.NotEmpty(t, qaResponse.Blocks)
	require.Contains(t, qaResponse.Prompt, sa.Generation)
	require.Contains(t, qaResponse.Prompt, sb.Generation)
	for _, block := range qaResponse.Blocks {
		require.NotNil(t, block.Symbol.SourceRef)
		require.Equal(t, "embedding_text", block.SourceKind)
		for _, s := range block.Callees {
			require.NotNil(t, s.SourceRef)
		}
	}
	single := url.Values{"repo_id": {sa.RepoID}, "revision": {sa.Revision}, "generation": {sa.Generation}}
	for _, endpoint := range []string{"callers", "callees", "dependencies", "transitive-callers", "transitive-callees"} {
		response = sendFixture(t, router, "GET", "/api/v1/symbols/"+entryA+"/"+endpoint+"?"+single.Encode(), nil)
		require.Equal(t, 200, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), "subject_source_ref")
	}
	group, _ := json.Marshal(scopes)
	query := url.Values{"scopes": {string(group)}, "ids": {strings.Join(chunkIDs, ",")}}
	response = sendFixture(t, router, "GET", "/api/v1/qa/chunks?"+query.Encode(), nil)
	require.Equal(t, 200, response.Code, response.Body.String())
	var chunks client.ChunksResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &chunks))
	require.Len(t, chunks.Chunks, 4)
	for _, chunk := range chunks.Chunks {
		require.NotNil(t, chunk.SourceRef)
		require.Equal(t, "embedding_text", chunk.ContentKind)
	}
	response = sendFixture(t, router, "POST", "/api/v1/search", map[string]interface{}{"query": "Entry", "mode": "keyword", "scopes": []interface{}{}})
	require.Equal(t, 400, response.Code)
	response = sendFixture(t, router, "POST", "/api/v1/search", map[string]interface{}{"query": "Entry", "mode": "keyword", "scopes": []source.ReadScope{sa}, "repo_ids": []string{sb.RepoID}})
	require.Equal(t, 400, response.Code)
	_, err := db.Exec(`INSERT INTO edges(edge_id,source_id,target_id,edge_type,source_file) VALUES($1,$2,$3,'call','main.go')`, uuid.NewString(), entryA, helperB)
	require.NoError(t, err)
	response = sendFixture(t, router, "GET", "/api/v1/symbols/"+entryA+"/callees?"+single.Encode(), nil)
	require.Equal(t, 409, response.Code, response.Body.String())
	require.NotContains(t, response.Body.String(), helperB)
	response = sendFixture(t, router, "GET", "/api/v1/symbols/"+entryA+"/callees?"+url.Values{"scopes": {string(group)}}.Encode(), nil)
	require.Equal(t, 200, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), helperA)
	require.Contains(t, response.Body.String(), helperB)
	_, err = db.Exec("ALTER TABLE edges RENAME TO edges_unavailable")
	require.NoError(t, err)
	response = sendFixture(t, router, "POST", "/api/v1/qa", map[string]interface{}{"query": "Entry", "mode": "keyword", "scopes": scopes})
	require.Equal(t, 500, response.Code, response.Body.String())
	_, err = db.Exec("ALTER TABLE edges_unavailable RENAME TO edges")
	require.NoError(t, err)
	next := gitIndexRequest(t, a.RepoID, a.RepoName, "main.go", "new generation")
	_ = indexFixture(t, router, next)
	for _, endpoint := range []string{"/api/v1/search", "/api/v1/qa"} {
		response = sendFixture(t, router, "POST", endpoint, map[string]interface{}{"query": "Entry", "mode": "keyword", "scopes": scopes})
		require.Equal(t, 409, response.Code, response.Body.String())
	}
	response = sendFixture(t, router, "GET", "/api/v1/symbols/"+entryA+"/callees?"+single.Encode(), nil)
	require.Equal(t, 409, response.Code)
	response = sendFixture(t, router, "GET", "/api/v1/qa/chunks?"+query.Encode(), nil)
	require.Equal(t, 409, response.Code)
	require.Zero(t, db.Stats().InUse)
}
