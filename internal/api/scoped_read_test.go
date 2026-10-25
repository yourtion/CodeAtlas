package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/client"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func TestScopedFileHTTPContract(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(1)
	router := NewServer(db.DB, nil).SetupRouter()
	request := func(method, path string, body interface{}) *httptest.ResponseRecorder {
		var encoded []byte
		if body != nil {
			var err error
			encoded, err = json.Marshal(body)
			require.NoError(t, err)
		}
		req := httptest.NewRequest(method, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	fid, sid := uuid.NewString(), uuid.NewString()
	index := client.IndexRequest{RepoID: uuid.NewString(), RepoName: "scoped-http", CommitHash: strings.Repeat("a", 40), Options: client.IndexOptions{SkipVectors: true, IdentityScheme: schema.RepositoryIdentityV1},
		ParseOutput: schema.ParseOutput{Metadata: schema.ParseMetadata{Version: "test"}, Files: []schema.File{{FileID: fid, Path: "src/main.go", Language: "go", Size: 50, Checksum: fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Repeat("x", 50)))), Symbols: []schema.Symbol{{SymbolID: sid, FileID: fid, Name: "entry", Kind: schema.SymbolFunction, Span: schema.Span{StartLine: 1, EndLine: 1, EndByte: 10}}}}}}}
	indexed := request(http.MethodPost, "/api/v1/index", index)
	require.Equal(t, http.StatusOK, indexed.Code, indexed.Body.String())
	var receipt struct {
		Summary struct {
			Publication models.IndexPublication `json:"index_publication"`
		} `json:"summary"`
	}
	require.NoError(t, json.Unmarshal(indexed.Body.Bytes(), &receipt))
	scope := source.ReadScope{RepoID: index.RepoID, Revision: index.CommitHash, Generation: receipt.Summary.Publication.Generation}
	query := url.Values{"generation": {scope.Generation}, "revision": {scope.Revision}}
	filesURL := "/api/v1/repositories/" + index.RepoID + "/files?" + query.Encode()
	filesResponse := request(http.MethodGet, filesURL, nil)
	require.Equal(t, http.StatusOK, filesResponse.Code, filesResponse.Body.String())
	var files models.ScopedFiles
	require.NoError(t, json.Unmarshal(filesResponse.Body.Bytes(), &files))
	require.Len(t, files.Files, 1)
	require.Equal(t, scope, files.Scope)
	require.Equal(t, "src/main.go", files.Files[0].SourceRef.Path)
	require.Equal(t, "reported", files.Files[0].SourceRef.RevisionStatus)
	query.Set("repo_id", index.RepoID)
	symbolsURL := "/api/v1/files/" + files.Files[0].FileID + "/symbols?" + query.Encode()
	symbolsResponse := request(http.MethodGet, symbolsURL, nil)
	require.Equal(t, http.StatusOK, symbolsResponse.Code, symbolsResponse.Body.String())
	var symbols models.ScopedSymbols
	require.NoError(t, json.Unmarshal(symbolsResponse.Body.Bytes(), &symbols))
	require.Len(t, symbols.Symbols, 1)
	require.Equal(t, scope, symbols.Symbols[0].SourceRef.ReadScope)
	require.NotEqual(t, sid, symbols.Symbols[0].SymbolID)
	partial := request(http.MethodGet, "/api/v1/files/"+files.Files[0].FileID+"/symbols?generation=", nil)
	require.Equal(t, http.StatusBadRequest, partial.Code, partial.Body.String())
	legacy := request(http.MethodGet, "/api/v1/files/"+files.Files[0].FileID+"/symbols", nil)
	require.Equal(t, http.StatusOK, legacy.Code)
	write := request(http.MethodPost, "/api/v1/files", map[string]interface{}{"repository_id": index.RepoID, "path": "bypass.go", "content": "package bypass"})
	require.Equal(t, http.StatusConflict, write.Code, write.Body.String())
	index.CommitHash = strings.Repeat("b", 40)
	indexed = request(http.MethodPost, "/api/v1/index", index)
	require.Equal(t, http.StatusOK, indexed.Code, indexed.Body.String())
	for _, path := range []string{filesURL, symbolsURL} {
		response := request(http.MethodGet, path, nil)
		require.Equal(t, http.StatusConflict, response.Code)
		require.Contains(t, response.Body.String(), "scope_unavailable")
	}
	// Legacy storage with an absolute path cannot silently emit a canonical ref.
	index.RepoID = uuid.NewString()
	index.RepoName = "old-absolute"
	index.Options.IdentityScheme = schema.LegacyIdentity
	index.ParseOutput.Files[0].Path = "/tmp/main.go"
	indexed = request(http.MethodPost, "/api/v1/index", index)
	require.Equal(t, http.StatusOK, indexed.Code, indexed.Body.String())
	require.NoError(t, json.Unmarshal(indexed.Body.Bytes(), &receipt))
	query = url.Values{"generation": {receipt.Summary.Publication.Generation}, "revision": {index.CommitHash}}
	unavailable := request(http.MethodGet, "/api/v1/repositories/"+index.RepoID+"/files?"+query.Encode(), nil)
	require.Equal(t, http.StatusConflict, unavailable.Code, unavailable.Body.String())
	require.Contains(t, unavailable.Body.String(), "source_identity_unavailable")
	unpublished := request(http.MethodPost, "/api/v1/repositories", map[string]string{"name": "legacy-upload"})
	require.Equal(t, http.StatusCreated, unpublished.Code)
	var uploadRepo models.Repository
	require.NoError(t, json.Unmarshal(unpublished.Body.Bytes(), &uploadRepo))
	uploaded := request(http.MethodPost, "/api/v1/files", map[string]string{"repository_id": uploadRepo.RepoID, "path": "upload.go", "content": "package upload"})
	require.Equal(t, http.StatusCreated, uploaded.Code, uploaded.Body.String())
	require.Zero(t, db.Stats().InUse)
}
