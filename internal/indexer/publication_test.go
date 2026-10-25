package indexer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func TestPublicationValidation(t *testing.T) {
	for _, tc := range []struct {
		name, revision                               string
		incremental, noTx, empty, parseFailed, valid bool
	}{
		{name: "legacy", valid: true},
		{name: "sha1", revision: strings.Repeat("A", 40), valid: true},
		{name: "sha256", revision: strings.Repeat("b", 64), valid: true},
		{name: "short", revision: "abc123"},
		{name: "nonhex", revision: strings.Repeat("z", 40)},
		{name: "incremental", revision: strings.Repeat("a", 40), incremental: true},
		{name: "no_transaction", revision: strings.Repeat("a", 40), noTx: true},
		{name: "empty", revision: strings.Repeat("a", 40), empty: true},
		{name: "parse_failed", revision: strings.Repeat("a", 40), parseFailed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := DefaultIndexerConfig()
			cfg.CommitHash, cfg.Incremental, cfg.UseTransactions = tc.revision, tc.incremental, !tc.noTx
			input := observationInput()
			if tc.empty {
				input.Files = nil
			}
			if tc.parseFailed {
				input.Metadata.FailureCount = 1
			}
			err := NewIndexer(nil, cfg).validatePublication(input)
			require.Equal(t, tc.valid, err == nil, "%v", err)
			if tc.valid {
				require.Equal(t, strings.ToLower(tc.revision), cfg.CommitHash)
			}
		})
	}
}

func publicationConfig() *IndexerConfig {
	cfg := DefaultIndexerConfig()
	cfg.RepoID, cfg.RepoName, cfg.CommitHash = uuid.NewString(), "publication", strings.Repeat("a", 40)
	cfg.SkipVectors, cfg.WorkerCount = true, 1
	return cfg
}

func readPublication(t *testing.T, db *models.DB, repoID string) *models.IndexPublication {
	t.Helper()
	repo, err := models.NewRepositoryRepository(db).GetByID(context.Background(), repoID)
	require.NoError(t, err)
	require.NotNil(t, repo)
	data, err := json.Marshal(repo.Metadata["index_publication"])
	require.NoError(t, err)
	var p models.IndexPublication
	require.NoError(t, json.Unmarshal(data, &p))
	require.Equal(t, repo.CommitHash, p.Revision)
	return &p
}

func TestPublicationReplacesManifestAndPreservesFailures(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(1)
	cfg := publicationConfig()
	input := createTestParseOutputWithMultipleFiles(2)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	index := func(ctx context.Context, input *schema.ParseOutput) (*IndexResult, error) {
		return NewIndexer(db.DB, cfg).Index(ctx, input)
	}
	first, err := index(ctx, input)
	require.NoError(t, err)
	p1 := readPublication(t, db.DB, cfg.RepoID)
	require.Equal(t, p1, first.Summary["index_publication"])
	require.Equal(t, "reported", p1.RevisionStatus)
	_, err = db.ExecContext(ctx, `UPDATE repositories SET metadata=metadata || '{"user_note":"keep"}' WHERE repo_id=$1`, cfg.RepoID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO vectors(vector_id,entity_id,entity_type,content,model) VALUES($1,$2,'symbol','old','test')`, uuid.NewString(), input.Files[0].Symbols[0].SymbolID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO summaries(entity_id,entity_type,summary_type,content) VALUES($1,'symbol','test','old')`, input.Files[0].Symbols[0].SymbolID)
	require.NoError(t, err)

	bad := createTestParseOutput()
	bad.Files[0].Nodes[0].Type = strings.Repeat("x", 101)
	cfg.CommitHash = strings.Repeat("b", 40)
	_, err = index(ctx, bad)
	require.Error(t, err)
	require.Equal(t, p1, readPublication(t, db.DB, cfg.RepoID))

	canceled, stop := context.WithCancel(ctx)
	_, err = index(WithStageObserver(canceled, func(e StageEvent) {
		if e.Stage == "commit" && e.Status == "started" {
			stop()
		}
	}), createTestParseOutput())
	stop()
	require.Error(t, err)
	require.Equal(t, p1, readPublication(t, db.DB, cfg.RepoID))

	renamed := createTestParseOutput()
	renamed.Files[0].Path = "renamed.go"
	second, err := index(ctx, renamed)
	require.NoError(t, err)
	p2 := readPublication(t, db.DB, cfg.RepoID)
	require.NotEqual(t, p1.Generation, p2.Generation)
	require.Equal(t, cfg.CommitHash, p2.Revision)
	require.Equal(t, "structure_ready", p2.StructureStatus)
	require.Equal(t, "disabled", second.Summary["embedding_status"])
	var paths []string
	rows, err := db.QueryContext(ctx, `SELECT path FROM files WHERE repo_id=$1 AND file_id<>$2 ORDER BY path`, cfg.RepoID, schema.ExternalFileID)
	require.NoError(t, err)
	for rows.Next() {
		var path string
		require.NoError(t, rows.Scan(&path))
		paths = append(paths, path)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, []string{"renamed.go"}, paths)
	var vectors int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM vectors").Scan(&vectors))
	require.Zero(t, vectors)
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM summaries").Scan(&vectors))
	require.Zero(t, vectors)
	repo, err := models.NewRepositoryRepository(db.DB).GetByID(ctx, cfg.RepoID)
	require.NoError(t, err)
	require.Equal(t, "keep", repo.Metadata["user_note"])

	_, err = index(ctx, renamed)
	require.NoError(t, err)
	require.NotEqual(t, p2.Generation, readPublication(t, db.DB, cfg.RepoID).Generation)
	cfg.CommitHash = "" // old clients cannot leave a stale revision on changed data
	_, err = index(ctx, renamed)
	require.NoError(t, err)
	unknown := readPublication(t, db.DB, cfg.RepoID)
	require.Empty(t, unknown.Revision)
	require.Equal(t, "version_unknown", unknown.RevisionStatus)
	cfg.UseTransactions = false
	_, err = index(ctx, renamed)
	require.ErrorContains(t, err, "nontransactional")
	require.Equal(t, unknown, readPublication(t, db.DB, cfg.RepoID))
	require.Zero(t, db.Stats().InUse)
}

func TestPublicationRepositoryIdentityIsolation(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	ctx := context.Background()
	cfg := publicationConfig()
	a := createTestParseOutput()
	_, err := NewIndexer(db.DB, cfg).Index(ctx, a)
	require.NoError(t, err)
	first := readPublication(t, db.DB, cfg.RepoID)
	other := publicationConfig()
	other.RepoName = "other"
	_, err = NewIndexer(db.DB, other).Index(ctx, a)
	require.ErrorContains(t, err, "another repository")
	unpublished, err := models.NewRepositoryRepository(db.DB).GetByID(ctx, other.RepoID)
	require.NoError(t, err)
	require.Empty(t, unpublished.CommitHash)
	require.Nil(t, unpublished.Metadata["index_publication"])
	require.Equal(t, first, readPublication(t, db.DB, cfg.RepoID))
	otherInput := createTestParseOutput() // same path, distinct file/symbol IDs
	_, err = NewIndexer(db.DB, other).Index(ctx, otherInput)
	require.NoError(t, err)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM files WHERE path='test.go'").Scan(&count))
	require.Equal(t, 2, count)
	for _, conflict := range []string{"node", "edge"} {
		t.Run(conflict, func(t *testing.T) {
			bad := createTestParseOutput()
			if conflict == "node" {
				bad.Files[0].Nodes[0].NodeID = a.Files[0].Nodes[0].NodeID
			} else {
				id := uuid.NewString()
				_, err = db.Exec(`INSERT INTO edges(edge_id,source_id,edge_type,source_file) VALUES($1,$2,'call','test.go')`, id, a.Files[0].Symbols[0].SymbolID)
				require.NoError(t, err)
				bad.Relationships = []schema.DependencyEdge{{EdgeID: id, SourceID: bad.Files[0].Symbols[0].SymbolID, SourceFile: "test.go", EdgeType: schema.EdgeCall}}
			}
			_, err := NewIndexer(db.DB, other).Index(ctx, bad)
			require.ErrorContains(t, err, "identity belongs")
			require.Equal(t, first, readPublication(t, db.DB, cfg.RepoID))
		})
	}
}

type publicationBarrierEmbedder struct {
	db               *models.DB
	entered, release chan struct{}
	failure          error
}

func (e *publicationBarrierEmbedder) GenerateEmbedding(context.Context, string) ([]float32, error) {
	return nil, nil
}
func (e *publicationBarrierEmbedder) BatchEmbed(context.Context, []string) ([][]float32, error) {
	return nil, nil
}
func (e *publicationBarrierEmbedder) EmbedSymbols(ctx context.Context, symbols []schema.Symbol) (*EmbedResult, error) {
	close(e.entered)
	select {
	case <-e.release:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if e.failure != nil {
		return nil, e.failure
	}
	values := make([]float32, 1024)
	values[0] = 1
	err := models.NewVectorRepository(e.db).Create(ctx, &models.Vector{VectorID: uuid.NewString(), EntityID: symbols[0].SymbolID, EntityType: "symbol", Embedding: values, Content: "first generation", Model: "test"})
	if err != nil {
		return nil, err
	}
	return &EmbedResult{VectorsCreated: 1}, nil
}

func TestPublicationSerializesDerivedWritesAndCancellation(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(3)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cfg := publicationConfig()
	cfg.SkipVectors = false
	barrier := &publicationBarrierEmbedder{db: db.DB, entered: make(chan struct{}), release: make(chan struct{})}
	firstDone := make(chan error, 1)
	go func() {
		_, err := NewIndexerWithEmbedder(db.DB, cfg, barrier).Index(ctx, createTestParseOutput())
		firstDone <- err
	}()
	select {
	case <-barrier.entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	first := readPublication(t, db.DB, cfg.RepoID)
	other := *cfg
	other.CommitHash = strings.Repeat("b", 40)
	other.SkipVectors = true
	waiting, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	_, err := NewIndexer(db.DB, &other).Index(waiting, createTestParseOutput())
	stop()
	require.Error(t, err)
	require.Equal(t, first, readPublication(t, db.DB, cfg.RepoID))
	secondDone := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		_, err := NewIndexer(db.DB, &other).Index(WithStageObserver(ctx, func(e StageEvent) {
			if e.Stage == "publication_lock" && e.Status == "started" {
				close(started)
			}
		}), createTestParseOutput())
		secondDone <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.Eventually(t, func() bool {
		var blocked bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pg_locks
			WHERE locktype='advisory' AND NOT granted
			AND database=(SELECT oid FROM pg_database WHERE datname=current_database()))`).Scan(&blocked)
		return err == nil && blocked
	}, 2*time.Second, 10*time.Millisecond, "second publisher never waited for the database lock")
	select {
	case err := <-secondDone:
		t.Fatalf("second publication passed the first's derived writes: %v", err)
	default:
	}
	close(barrier.release)
	require.NoError(t, <-firstDone)
	require.NoError(t, <-secondDone)
	require.Equal(t, other.CommitHash, readPublication(t, db.DB, cfg.RepoID).Revision)
	var stale int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM vectors v LEFT JOIN symbols s ON s.symbol_id=v.entity_id WHERE s.symbol_id IS NULL`).Scan(&stale))
	require.Zero(t, stale)
	require.Zero(t, db.Stats().InUse, fmt.Sprint(db.Stats()))
}

func TestPublicationDerivedFailureKeepsCommittedGeneration(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	for _, scenario := range []string{"model_failure", "cancel_after_commit"} {
		t.Run(scenario, func(t *testing.T) {
			db := models.SetupTestDB(t)
			defer db.TeardownTestDB(t)
			db.SetMaxOpenConns(1)
			cfg := publicationConfig()
			cfg.SkipVectors = false
			barrier := &publicationBarrierEmbedder{db: db.DB, entered: make(chan struct{}), release: make(chan struct{})}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if scenario == "model_failure" {
				barrier.failure = errors.New("injected model failure")
				close(barrier.release)
			}
			type outcome struct {
				result *IndexResult
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				result, err := NewIndexerWithEmbedder(db.DB, cfg, barrier).Index(ctx, createTestParseOutput())
				done <- outcome{result, err}
			}()
			select {
			case <-barrier.entered:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if scenario == "cancel_after_commit" {
				cancel()
			}
			got := <-done
			if scenario == "cancel_after_commit" {
				require.Error(t, got.err)
				require.Equal(t, "failed", got.result.Status)
			} else {
				require.NoError(t, got.err)
				require.Equal(t, "success_with_warnings", got.result.Status)
			}
			require.Equal(t, "failed", got.result.Summary["embedding_status"])
			require.Equal(t, readPublication(t, db.DB, cfg.RepoID), got.result.Summary["index_publication"])
			require.Positive(t, got.result.FilesProcessed)
			require.Zero(t, db.Stats().InUse)
			next := *cfg
			next.SkipVectors = true
			next.CommitHash = strings.Repeat("b", 40)
			nextCtx, stop := context.WithTimeout(context.Background(), time.Second)
			defer stop()
			_, err := NewIndexer(db.DB, &next).Index(nextCtx, createTestParseOutput())
			require.NoError(t, err, "failed run did not release the session lock")
		})
	}
}
