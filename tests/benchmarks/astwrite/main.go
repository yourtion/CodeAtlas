// Command astwrite measures the production AST writer in a disposable database.
// All fixture rows are rolled back. The optional state sequence truncates only
// an initially empty, explicitly dedicated probe database.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	input := flag.String("input", "", "Frozen parse JSON")
	fileSuffix := flag.String("file", "server/public/model/client4.go", "File path suffix")
	count := flag.Int("nodes", 8000, "Parent-closed node prefix")
	timeout := flag.Duration("timeout", 45*time.Second, "Write deadline")
	explain := flag.Bool("auto-explain", false, "Sample nested PostgreSQL plans (diagnostic only)")
	sampleRate := flag.Float64("plan-sample-rate", 0.002, "Nested plan sampling rate (diagnostic only)")
	indexPlan := flag.Bool("force-index-plan", false, "SET LOCAL enable_seqscan=off (diagnostic control, never a product fix)")
	stateSequence := flag.Bool("state-sequence", false, "Reuse one connection: fresh, rollback, TRUNCATE (dedicated initially empty database only)")
	flag.Parse()
	if *sampleRate < 0 || *sampleRate > 1 {
		return fmt.Errorf("plan sample rate must be between zero and one")
	}
	if !strings.HasPrefix(os.Getenv("DB_NAME"), "codeatlas_wp1_") {
		return fmt.Errorf("DB_NAME must start with codeatlas_wp1_ (dedicated disposable database)")
	}
	data, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	var parsed schema.ParseOutput
	if err := json.Unmarshal(data, &parsed); err != nil {
		return err
	}
	var file *schema.File
	for i := range parsed.Files {
		if strings.HasSuffix(parsed.Files[i].Path, *fileSuffix) {
			file = &parsed.Files[i]
			break
		}
	}
	if file == nil || *count < 1 || *count > len(file.Nodes) {
		return fmt.Errorf("missing file or invalid prefix length")
	}
	nodes := make([]*models.ASTNode, 0, *count)
	seen := make(map[string]bool, *count)
	for _, n := range file.Nodes[:*count] {
		var parent *string
		if n.ParentID != "" {
			if !seen[n.ParentID] {
				return fmt.Errorf("prefix is not parent-closed at %s", n.NodeID)
			}
			id := n.ParentID
			parent = &id
		}
		seen[n.NodeID] = true
		nodes = append(nodes, &models.ASTNode{NodeID: n.NodeID, FileID: file.FileID,
			Type: n.Type, ParentID: parent, StartLine: n.Span.StartLine, EndLine: n.Span.EndLine,
			StartByte: n.Span.StartByte, EndByte: n.Span.EndByte, Text: n.Text, Attributes: n.Attributes})
	}
	db, err := models.NewDB()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := models.NewSchemaManager(db).InitializeSchema(context.Background()); err != nil {
		return err
	}
	if !*stateSequence {
		return measureAST(db, file, nodes, *timeout, *indexPlan, *explain, *sampleRate, "single")
	}
	var rows int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM repositories)+(SELECT count(*) FROM ast_nodes)").Scan(&rows); err != nil {
		return err
	}
	if rows != 0 {
		return fmt.Errorf("state sequence requires an initially empty dedicated database")
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	var firstErr error
	for _, state := range []string{"fresh", "after_rollback", "after_truncate"} {
		if state == "after_truncate" {
			if _, err := db.Exec("TRUNCATE ast_nodes,files,repositories CASCADE"); err != nil {
				return err
			}
		}
		if err := measureAST(db, file, nodes, *timeout, *indexPlan, *explain, *sampleRate, state); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func measureAST(db *models.DB, file *schema.File, nodes []*models.ASTNode, timeout time.Duration, indexPlan, explain bool, sampleRate float64, state string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if indexPlan {
		if _, err := tx.ExecContext(ctx, "SET LOCAL enable_seqscan=off"); err != nil {
			return err
		}
	}
	if explain {
		for _, query := range []string{"LOAD 'auto_explain'", "SET LOCAL auto_explain.log_min_duration = 0",
			"SET LOCAL auto_explain.log_parameter_max_length = 0",
			"SET LOCAL auto_explain.log_nested_statements = on", "SET LOCAL auto_explain.log_analyze = on",
			"SET LOCAL auto_explain.log_buffers = on", "SET LOCAL auto_explain.log_timing = off",
			fmt.Sprintf("SET LOCAL auto_explain.sample_rate = %g", sampleRate)} {
			if _, err := tx.ExecContext(ctx, query); err != nil {
				return err
			}
		}
	}
	repoID := uuid.NewString()
	if _, err := tx.ExecContext(ctx, "INSERT INTO repositories(repo_id,name) VALUES($1,$2)", repoID, repoID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO files(file_id,repo_id,path,language,size,checksum) VALUES($1,$2,$3,$4,$5,$6)",
		file.FileID, repoID, file.Path, file.Language, file.Size, file.Checksum); err != nil {
		return err
	}
	var backendPID int
	var pages int
	var tuples float64
	var relationBytes int64
	if err := tx.QueryRowContext(ctx, `SELECT pg_backend_pid(),relpages,reltuples,pg_relation_size(oid) FROM pg_class WHERE oid='ast_nodes'::regclass`).Scan(&backendPID, &pages, &tuples, &relationBytes); err != nil {
		return err
	}
	start := time.Now()
	err = models.NewASTNodeRepository(db).BatchCreateTx(ctx, tx, nodes)
	result := map[string]interface{}{"nodes": len(nodes), "file": file.Path,
		"elapsed_ms": time.Since(start).Milliseconds(), "committed": 0, "status": "success", "state": state, "backend_pid": backendPID, "initial_relpages": pages, "initial_reltuples": tuples, "initial_relation_bytes": relationBytes, "diagnostic_force_index_plan": indexPlan}
	if err != nil {
		result["status"] = "failed"
		result["error"] = err.Error()
	}
	if encodeErr := json.NewEncoder(os.Stdout).Encode(result); encodeErr != nil {
		return encodeErr
	}
	return err
}
