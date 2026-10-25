package models

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func astBatchFixture(t *testing.T, db *DB) string {
	t.Helper()
	repoID, fileID := uuid.NewString(), uuid.NewString()
	if _, err := db.Exec("INSERT INTO repositories(repo_id,name) VALUES($1,$2)", repoID, repoID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO files(file_id,repo_id,path,language,size,checksum) VALUES($1,$2,'tree.go','go',1,'checksum')", fileID, repoID); err != nil {
		t.Fatal(err)
	}
	return fileID
}

// A cold table is essential: the former per-row implementation cached its
// parent-FK sequential scan before the tree grew, causing superlinear writes.
func TestASTBatchColdTable(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := SetupTestDB(t)
	defer db.TeardownTestDB(t)
	fileID := astBatchFixture(t, db.DB)
	nodes := make([]*ASTNode, 50000)
	for i := range nodes {
		nodes[i] = &ASTNode{NodeID: uuid.NewString(), FileID: fileID, Type: "identifier", StartLine: 1, EndLine: 1, EndByte: 1}
		if i > 0 {
			nodes[i].ParentID = &nodes[i-1].NodeID
		}
	}
	// A regression guard with ample margin for the batched path, not an SLO.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	start := time.Now()
	if err := NewASTNodeRepository(db.DB).BatchCreateTx(ctx, tx, nodes); err != nil {
		t.Fatalf("cold-table tree exceeded write budget: %v", err)
	}
	var count int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM ast_nodes").Scan(&count); err != nil || count != len(nodes) {
		t.Fatalf("lost AST nodes: %d, %v", count, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Logf("committed %d nodes in %s", count, time.Since(start))
}

func TestASTBatchUpsertAndConstraints(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	for _, transactional := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "transaction"}[transactional], func(t *testing.T) {
			db := SetupTestDB(t)
			defer db.TeardownTestDB(t)
			fileID := astBatchFixture(t, db.DB)
			repo := NewASTNodeRepository(db.DB)
			ctx := context.Background()
			rootID, childID := uuid.NewString(), uuid.NewString()
			nodes := []*ASTNode{
				{NodeID: rootID, FileID: fileID, Type: "root", StartLine: 1, EndLine: 1, EndByte: 1},
				{NodeID: childID, FileID: fileID, Type: "old", ParentID: &rootID, StartLine: 1, EndLine: 1, EndByte: 1},
				{NodeID: childID, FileID: fileID, Type: "updated", ParentID: &rootID, StartLine: 1, EndLine: 2, EndByte: 2, Text: "text", Attributes: map[string]string{"name": "child"}},
			}
			write := func(nodes []*ASTNode) error {
				if !transactional {
					return repo.BatchCreate(ctx, nodes)
				}
				tx, err := db.BeginTx(ctx, nil)
				if err != nil {
					return err
				}
				defer tx.Rollback()
				if err := repo.BatchCreateTx(ctx, tx, nodes); err != nil {
					return err
				}
				return tx.Commit()
			}
			if err := write(nodes); err != nil {
				t.Fatal(err)
			}
			child, err := repo.GetByID(ctx, childID)
			if err != nil || child.Type != "updated" || child.EndLine != 2 || child.Text != "text" || child.Attributes["name"] != "child" || child.ParentID == nil || *child.ParentID != rootID {
				t.Fatalf("upsert lost fields: %+v, %v", child, err)
			}
			missing := uuid.NewString()
			bad := &ASTNode{NodeID: uuid.NewString(), FileID: fileID, Type: "orphan", ParentID: &missing, StartLine: 1, EndLine: 1, EndByte: 1}
			if err := write([]*ASTNode{bad}); err == nil {
				t.Fatal("missing-parent foreign key was bypassed")
			}
			bad.ParentID = nil
			bad.Type = strings.Repeat("x", 101)
			if err := write([]*ASTNode{bad}); err == nil {
				t.Fatal("type constraint was bypassed")
			}
			var count int
			if err := db.QueryRow("SELECT count(*) FROM ast_nodes").Scan(&count); err != nil || count != 2 {
				t.Fatalf("failed writes left nodes: %d, %v", count, err)
			}
		})
	}
}
