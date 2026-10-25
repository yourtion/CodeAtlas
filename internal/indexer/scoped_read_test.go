package indexer

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func scopedFixture() *schema.ParseOutput {
	input := createTestParseOutput()
	input.Files[0].Checksum = fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Repeat("x", 1024))))
	other := input.Files[0].Symbols[0]
	other.SymbolID = uuid.NewString()
	other.Name = "callee"
	other.Span.StartByte = 300
	other.Span.EndByte = 400
	input.Files[0].Symbols = append(input.Files[0].Symbols, other)
	input.Relationships = []schema.DependencyEdge{{EdgeID: uuid.NewString(), SourceID: input.Files[0].Symbols[0].SymbolID, TargetID: other.SymbolID, EdgeType: schema.EdgeCall, SourceFile: input.Files[0].Path}}
	return input
}

func currentScope(t *testing.T, db *models.DB, cfg *IndexerConfig) source.ReadScope {
	t.Helper()
	p := readPublication(t, db, cfg.RepoID)
	return source.ReadScope{RepoID: cfg.RepoID, Generation: p.Generation, Revision: p.Revision}
}

func TestRepositoryScopedPublicationAndReads(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	a := publicationConfig()
	input := scopedFixture()
	_, err := NewIndexer(db.DB, a).Index(ctx, input)
	require.NoError(t, err)
	legacy := currentScope(t, db.DB, a)
	a.IdentityScheme = schema.RepositoryIdentityV1
	_, err = NewIndexer(db.DB, a).Index(ctx, input)
	require.NoError(t, err)
	repo := models.NewRepositoryRepository(db.DB)
	scopeA := currentScope(t, db.DB, a)
	_, err = repo.ReadFiles(ctx, legacy)
	require.ErrorIs(t, err, models.ErrScopeUnavailable)
	filesA, err := repo.ReadFiles(ctx, scopeA)
	require.NoError(t, err)
	require.Len(t, filesA.Files, 1)
	require.NotEqual(t, input.Files[0].FileID, filesA.Files[0].FileID)
	require.Equal(t, "reported", filesA.Files[0].SourceRef.RevisionStatus)
	require.Equal(t, input.Files[0].Checksum, filesA.Files[0].SourceRef.ContentHash)
	symbols, err := repo.ReadFileSymbols(ctx, scopeA, filesA.Files[0].FileID)
	require.NoError(t, err)
	require.Len(t, symbols.Symbols, 2)
	require.Equal(t, int64(100), symbols.Symbols[0].SourceRef.ByteRange.Start)
	var stale int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM files WHERE file_id=$1", input.Files[0].FileID).Scan(&stale))
	require.Zero(t, stale)
	b := publicationConfig()
	b.RepoName = "same-source-other-repo"
	b.IdentityScheme = schema.RepositoryIdentityV1
	_, err = NewIndexer(db.DB, b).Index(ctx, input)
	require.NoError(t, err)
	scopeB := currentScope(t, db.DB, b)
	filesB, err := repo.ReadFiles(ctx, scopeB)
	require.NoError(t, err)
	require.NotEqual(t, filesA.Files[0].FileID, filesB.Files[0].FileID)
	_, err = repo.ReadFileSymbols(ctx, scopeA, filesB.Files[0].FileID)
	require.ErrorIs(t, err, models.ErrFileOutsideScope)
	wrong := scopeA
	wrong.Revision = strings.Repeat("b", 40)
	_, err = repo.ReadFiles(ctx, wrong)
	require.ErrorIs(t, err, models.ErrScopeUnavailable)
	missing := scopeA
	missing.Generation = ""
	_, err = repo.ReadFiles(ctx, missing)
	require.ErrorIs(t, err, models.ErrInvalidScope)
	_, err = repo.ReadFileSymbols(ctx, scopeA, source.ExternalFileID)
	require.ErrorIs(t, err, models.ErrFileOutsideScope)
	a.Incremental = true
	_, err = NewIndexer(db.DB, a).Index(ctx, input)
	require.Error(t, err)
	require.Equal(t, scopeA, currentScope(t, db.DB, a))
	a.Incremental = false
	a.CommitHash = ""
	_, err = NewIndexer(db.DB, a).Index(ctx, input)
	require.NoError(t, err)
	_, err = repo.ReadFiles(ctx, scopeA)
	require.ErrorIs(t, err, models.ErrScopeUnavailable)
	unknown, err := repo.ReadFiles(ctx, currentScope(t, db.DB, a))
	require.NoError(t, err)
	require.Equal(t, "version_unknown", unknown.Files[0].SourceRef.RevisionStatus)
	require.Zero(t, db.Stats().InUse)
}

func TestReadScopeKeepsSnapshotDuringPublication(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(3)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cfg := publicationConfig()
	cfg.IdentityScheme = schema.RepositoryIdentityV1
	_, err := NewIndexer(db.DB, cfg).Index(ctx, scopedFixture())
	require.NoError(t, err)
	scope := currentScope(t, db.DB, cfg)
	err = db.WithReadScope(ctx, scope, func(readCtx context.Context, pub *models.IndexPublication) error {
		require.Equal(t, scope.Generation, pub.Generation)
		before, err := models.NewFileRepository(db.DB).GetByPath(readCtx, cfg.RepoID, "test.go")
		require.NoError(t, err)
		require.NotNil(t, before)
		cfg.CommitHash = strings.Repeat("b", 40)
		next := scopedFixture()
		next.Files[0].Path = "renamed.go"
		next.Relationships[0].SourceFile = "renamed.go"
		_, err = NewIndexer(db.DB, cfg).Index(ctx, next)
		require.NoError(t, err)
		after, err := models.NewFileRepository(db.DB).GetByPath(readCtx, cfg.RepoID, "test.go")
		require.NoError(t, err)
		require.Equal(t, before, after)
		oldRepo, err := models.NewRepositoryRepository(db.DB).GetByID(readCtx, cfg.RepoID)
		require.NoError(t, err)
		require.Equal(t, scope.Revision, oldRepo.CommitHash)
		statement, err := db.PrepareContext(readCtx, "SELECT commit_hash FROM repositories WHERE repo_id=$1")
		require.NoError(t, err)
		defer statement.Close()
		var preparedRevision string
		require.NoError(t, statement.QueryRowContext(readCtx, cfg.RepoID).Scan(&preparedRevision))
		require.Equal(t, scope.Revision, preparedRevision)
		latest := currentScope(t, db.DB, cfg)
		require.NotEqual(t, scope.Generation, latest.Generation)
		return nil
	})
	require.NoError(t, err)
	_, err = models.NewRepositoryRepository(db.DB).ReadFiles(ctx, scope)
	require.ErrorIs(t, err, models.ErrScopeUnavailable)
	db.SetMaxOpenConns(1)
	current := currentScope(t, db.DB, cfg)
	err = db.WithReadScope(ctx, current, func(readCtx context.Context, _ *models.IndexPublication) error {
		require.ErrorIs(t, db.WithReadScope(readCtx, current, func(context.Context, *models.IndexPublication) error { return nil }), models.ErrInvalidScope)
		_, release, err := db.LockIndex(readCtx, cfg.RepoID)
		require.Error(t, err)
		require.Nil(t, release)
		nested, err := db.BeginTx(readCtx, nil)
		require.Error(t, err)
		require.Nil(t, nested)
		_, err = db.ExecContext(readCtx, "DELETE FROM repositories WHERE repo_id=$1", cfg.RepoID)
		return err
	})
	require.Error(t, err)
	require.Equal(t, current, currentScope(t, db.DB, cfg))
	require.Zero(t, db.Stats().InUse)
}

func TestScopedEvidenceRejectsMalformedAndOversizedData(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cfg := publicationConfig()
	cfg.IdentityScheme = schema.RepositoryIdentityV1
	input := scopedFixture()
	_, err := NewIndexer(db.DB, cfg).Index(ctx, input)
	require.NoError(t, err)
	scope := currentScope(t, db.DB, cfg)
	repo := models.NewRepositoryRepository(db.DB)
	files, err := repo.ReadFiles(ctx, scope)
	require.NoError(t, err)
	fid := files.Files[0].FileID
	_, err = db.ExecContext(ctx, "UPDATE files SET checksum='old-checksum' WHERE file_id=$1", fid)
	require.NoError(t, err)
	_, err = repo.ReadFiles(ctx, scope)
	require.ErrorIs(t, err, models.ErrSourceUnavailable)
	_, err = db.ExecContext(ctx, "UPDATE files SET checksum=$2 WHERE file_id=$1", fid, input.Files[0].Checksum)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "UPDATE symbols SET end_byte=2000 WHERE file_id=$1", fid)
	require.NoError(t, err)
	_, err = repo.ReadFileSymbols(ctx, scope, fid)
	require.ErrorIs(t, err, models.ErrSourceUnavailable)
	_, err = db.ExecContext(ctx, "UPDATE symbols SET end_byte=400 WHERE file_id=$1", fid)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO files(file_id,repo_id,path,language,size,checksum)
		SELECT gen_random_uuid(),$1,'extra/'||n||'.go','go',1,$2 FROM generate_series(1,1001) AS n`, cfg.RepoID, input.Files[0].Checksum)
	require.NoError(t, err)
	_, err = repo.ReadFiles(ctx, scope)
	require.ErrorIs(t, err, models.ErrEvidenceTooLarge)
	_, err = db.ExecContext(ctx, `INSERT INTO symbols(symbol_id,file_id,name,kind,start_line,end_line,start_byte,end_byte)
		SELECT gen_random_uuid(),$1,'extra'||n,'function',1,1,0,1 FROM generate_series(1,1001) AS n`, fid)
	require.NoError(t, err)
	_, err = repo.ReadFileSymbols(ctx, scope, fid)
	require.ErrorIs(t, err, models.ErrEvidenceTooLarge)
	stopped, stop := context.WithCancel(ctx)
	stop()
	_, err = repo.ReadFiles(stopped, scope)
	require.Error(t, err)
	require.Zero(t, db.Stats().InUse)
}
