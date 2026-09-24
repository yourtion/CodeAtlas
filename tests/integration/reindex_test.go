package integration

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/indexer"
	"github.com/yourtionguo/CodeAtlas/internal/parser"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

// TestReindexAfterContentChange 验证文件内容修改后的二次索引：
// 真实管线中 checksum 变化会派生出新 fileID（mapper: file:%s:%s），
// 修复前新 fileID 的 symbols 插入违反 files 外键，整个事务回滚、二次索引失败；
// 修复后（delete-then-insert）应成功写入且旧数据（file 行及其级联的
// symbols/ast_nodes/edges）被清理。
func TestReindexAfterContentChange(t *testing.T) {
	if testing.Short() {
		t.Skip("Skipping integration test in short mode")
	}

	testDB := SetupTestDB(t)
	defer testDB.TeardownTestDB(t)

	ctx := context.Background()

	contentV1 := `package main

func Alpha() int {
	return 1
}

func main() {
	_ = Alpha()
}
`
	contentV2 := `package main

func Beta() int { // renamed: Alpha -> Beta
	return 2
}

func main() {
	_ = Beta()
}
`

	buildOutput := func(content string) *schema.ParseOutput {
		t.Helper()
		tmpDir := t.TempDir()
		tmpFile := filepath.Join(tmpDir, "main.go")
		if err := os.WriteFile(tmpFile, []byte(content), 0644); err != nil {
			t.Fatalf("write tmp file: %v", err)
		}
		scanned := parser.ScannedFile{
			Path:     "src/main.go",
			AbsPath:  tmpFile,
			Language: "go",
			Size:     int64(len(content)),
		}
		tsParser, err := parser.NewTreeSitterParser()
		if err != nil {
			t.Fatalf("create tree-sitter parser: %v", err)
		}
		goParser := parser.NewGoParser(tsParser)
		parsed, err := goParser.Parse(scanned)
		if err != nil {
			t.Fatalf("parse: %v", err)
		}
		mapper := schema.NewSchemaMapper()
		file, err := mapper.CollectSymbols(parsed)
		if err != nil {
			t.Fatalf("collect symbols: %v", err)
		}
		edges, err := mapper.ResolveEdges()
		if err != nil {
			t.Fatalf("resolve edges: %v", err)
		}
		return &schema.ParseOutput{
			Files:         []schema.File{*file},
			Relationships: edges,
			Metadata: schema.ParseMetadata{
				Version:      "1.0.0",
				TotalFiles:   1,
				SuccessCount: 1,
			},
		}
	}

	config := &indexer.IndexerConfig{
		RepoID:          uuid.New().String(),
		RepoName:        "reindex-test-repo",
		BatchSize:       10,
		WorkerCount:     2,
		SkipVectors:     true,
		UseTransactions: true,
	}

	// 第一次索引
	output1 := buildOutput(contentV1)
	idx := indexer.NewIndexer(testDB.DB, config)
	if _, err := idx.Index(ctx, output1); err != nil {
		t.Fatalf("initial index failed: %v", err)
	}

	// 第二次索引：同一 path、内容已修改（checksum 与 fileID 均变化）
	output2 := buildOutput(contentV2)
	idx = indexer.NewIndexer(testDB.DB, config)
	result2, err := idx.Index(ctx, output2)
	if err != nil {
		t.Fatalf("re-index after content change failed (FK violation regression?): %v", err)
	}
	if result2.Status != "success" {
		t.Errorf("expected success status, got %s (errors: %+v)", result2.Status, result2.Errors)
	}

	file2 := output2.Files[0]
	if file2.FileID == output1.Files[0].FileID {
		t.Fatal("test setup error: fileID should change when content changes")
	}

	// 新 file 行存在且 checksum 正确
	fileRepo := models.NewFileRepository(testDB.DB)
	dbFile, err := fileRepo.GetByID(ctx, file2.FileID)
	if err != nil {
		t.Fatalf("get re-indexed file: %v", err)
	}
	if dbFile == nil {
		t.Fatal("re-indexed file not found in database")
	}
	if dbFile.Checksum != file2.Checksum {
		t.Errorf("checksum mismatch: db=%s expected=%s", dbFile.Checksum, file2.Checksum)
	}

	// 旧 file 行应被删除（delete-then-insert），同 (repo, path) 仅剩一行
	oldFile, err := fileRepo.GetByID(ctx, output1.Files[0].FileID)
	if err != nil {
		t.Fatalf("get old file: %v", err)
	}
	if oldFile != nil {
		t.Error("stale file row should have been deleted before re-insert")
	}

	// 新符号（Beta）存在，旧符号（Alpha）已清理
	symbolRepo := models.NewSymbolRepository(testDB.DB)
	newSymbols, err := symbolRepo.GetByFileID(ctx, file2.FileID)
	if err != nil {
		t.Fatalf("get symbols by new file id: %v", err)
	}
	names := map[string]bool{}
	for _, s := range newSymbols {
		names[s.Name] = true
	}
	if !names["Beta"] {
		t.Errorf("symbol Beta not found after re-index, got: %v", names)
	}
	if names["Alpha"] {
		t.Error("stale symbol Alpha should not belong to the re-indexed file")
	}

	// AST 节点不因重索引翻倍累积：新 file 下的节点数应与本次解析一致
	astNodeRepo := models.NewASTNodeRepository(testDB.DB)
	newNodes, err := astNodeRepo.GetByFileID(ctx, file2.FileID)
	if err != nil {
		t.Fatalf("get ast nodes by new file id: %v", err)
	}
	if len(newNodes) != len(file2.Nodes) {
		t.Errorf("ast node count mismatch: db=%d expected=%d (stale nodes accumulated?)",
			len(newNodes), len(file2.Nodes))
	}

	// 旧 file 下的节点应随级联删除消失
	oldNodes, err := astNodeRepo.GetByFileID(ctx, output1.Files[0].FileID)
	if err != nil {
		t.Fatalf("get ast nodes by old file id: %v", err)
	}
	if len(oldNodes) != 0 {
		t.Errorf("stale ast nodes should be cascade-deleted, got %d", len(oldNodes))
	}

	if err := VerifyReferentialIntegrity(ctx, testDB.DB); err != nil {
		t.Errorf("referential integrity check failed: %v", err)
	}
}
