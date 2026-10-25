package indexer

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func observationTree(count int) *schema.ParseOutput {
	input := observationInput()
	f := &input.Files[0]
	f.Size = 1
	for i := 0; i < count; i++ {
		n := schema.ASTNode{NodeID: uuid.NewString(), FileID: f.FileID, Type: "identifier",
			Span: schema.Span{StartLine: 1, EndLine: 1, EndByte: 1}}
		if i > 0 {
			n.ParentID = f.Nodes[i-1].NodeID
		}
		f.Nodes = append(f.Nodes, n)
	}
	return input
}

func TestIndexObservationRollback(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	for _, scenario := range []string{"cancel", "progress_cancel", "deadline", "write_error", "reindex_write_error"} {
		t.Run(scenario, func(t *testing.T) {
			db := models.SetupTestDB(t)
			defer db.TeardownTestDB(t)
			config := DefaultIndexerConfig()
			config.RepoID, config.RepoName, config.SkipVectors = uuid.NewString(), "rollback", true
			idx := NewIndexer(db.DB, config)
			input := observationTree(1200)
			previousRows := 0
			if scenario == "reindex_write_error" {
				previous := *input
				previous.Files = append([]schema.File(nil), input.Files...)
				previous.Files[0].Nodes = previous.Files[0].Nodes[:1]
				if _, err := idx.Index(context.Background(), &previous); err != nil {
					t.Fatal(err)
				}
				previousRows = 1
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if scenario == "write_error" || scenario == "reindex_write_error" {
				input.Files[0].Nodes[1100].Type = strings.Repeat("x", 101) // exceeds the real varchar(100)
			}
			var events []StageEvent
			ctx = WithStageObserver(ctx, func(e StageEvent) {
				events = append(events, e)
				if e.Stage == "ast_write" && e.Status == "progress" {
					if scenario == "cancel" || scenario == "progress_cancel" {
						cancel()
					}
					if scenario == "deadline" {
						<-ctx.Done()
					}
				}
			})
			var result *IndexResult
			var err error
			if scenario == "progress_cancel" {
				result, err = idx.IndexWithProgress(ctx, input, make(chan IndexProgress, 20))
			} else {
				result, err = idx.Index(ctx, input)
			}
			if err == nil || result.Status != "failed" || result.NodesCreated != 0 || result.FilesProcessed != 0 {
				t.Fatalf("expected rollback with zero committed counts: %+v, %v", result, err)
			}
			if result.Summary["failed_stage"] != "ast_write" || result.Summary["embedding_status"] != "not_started" {
				t.Fatalf("wrong failure stage: %+v", result.Summary)
			}
			for _, table := range []string{"ast_nodes", "symbols"} {
				expected := 0
				if table == "ast_nodes" {
					expected = previousRows
				}
				var count int
				if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil || count != expected {
					t.Fatalf("%s contains partial transaction: count=%d, %v", table, count, err)
				}
			}
			var count int
			if err := db.QueryRow("SELECT count(*) FROM files WHERE file_id=$1", input.Files[0].FileID).Scan(&count); err != nil || count != previousRows {
				t.Fatalf("file survived rollback: %d, %v", count, err)
			}
			for _, e := range events {
				if e.Stage == "ast_write" && e.Committed != 0 {
					t.Fatalf("AST incorrectly committed: %+v", e)
				}
			}
			if db.Stats().InUse != 0 {
				t.Fatalf("connection leaked: %+v", db.Stats())
			}
		})
	}
}

func TestCleanupFailureReleasesTransaction(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(1)
	config := DefaultIndexerConfig()
	config.RepoID, config.RepoName, config.SkipVectors = uuid.NewString(), "cleanup-failure", true
	idx := NewIndexer(db.DB, config)
	input := observationTree(1)
	if _, err := idx.Index(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	_, err := db.Exec(`CREATE FUNCTION reject_cleanup() RETURNS trigger LANGUAGE plpgsql AS $$
	BEGIN RAISE EXCEPTION 'injected cleanup failure'; END $$;
	CREATE TRIGGER reject_cleanup BEFORE DELETE ON files FOR EACH ROW EXECUTE FUNCTION reject_cleanup()`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := idx.Index(context.Background(), input)
	if err == nil || result.Status != "failed" || result.Summary["failed_stage"] != "old_data" {
		t.Fatalf("expected cleanup failure: %+v, %v", result, err)
	}
	if db.Stats().InUse != 0 {
		t.Fatalf("cleanup failure leaked a transaction: %+v", db.Stats())
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM ast_nodes").Scan(&count); err != nil || count != 1 {
		t.Fatalf("old index lost: %d, %v", count, err)
	}
}
