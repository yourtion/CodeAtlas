package indexer

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func TestPublicationRetainsSharedExternalIdentity(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	ctx := context.Background()
	a := publicationConfig()
	_, err := NewIndexer(db.DB, a).Index(ctx, createTestParseOutput())
	require.NoError(t, err)
	b := publicationConfig()
	b.RepoName = "external-consumer"
	input := createTestParseOutput()
	_, err = NewIndexer(db.DB, b).Index(ctx, input)
	require.NoError(t, err)
	externalID, edgeID := uuid.NewString(), uuid.NewString()
	_, err = db.ExecContext(ctx, `INSERT INTO symbols(symbol_id,file_id,name,kind,start_line,end_line,start_byte,end_byte)
		VALUES($1,$2,'library','external_module',0,0,0,0)`, externalID, schema.ExternalFileID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO edges(edge_id,source_id,target_id,edge_type,source_file) VALUES($1,$2,$3,'import','test.go')`, edgeID, input.Files[0].Symbols[0].SymbolID, externalID)
	require.NoError(t, err)
	_, err = NewIndexer(db.DB, a).Index(ctx, createTestParseOutput())
	require.NoError(t, err)
	file, err := models.NewFileRepository(db.DB).GetByID(ctx, schema.ExternalFileID)
	require.NoError(t, err)
	require.NotNil(t, file)
	require.Equal(t, schema.ExternalFilePath, file.Path)
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM edges WHERE edge_id=$1", edgeID).Scan(&count))
	require.Equal(t, 1, count, "replacing the placeholder owner's manifest deleted another repository's dependency")
}
