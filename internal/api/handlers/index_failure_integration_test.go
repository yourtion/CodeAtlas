package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func TestIndexFailureReceipts(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	for _, scenario := range []struct {
		name, repoID, stage string
		status              int
	}{
		{"database", "invalid-uuid", "repository", 500},
		{"validation", uuid.NewString(), "validation", 400},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			input := schema.ParseOutput{Metadata: schema.ParseMetadata{Version: "test"}, Files: []schema.File{{FileID: uuid.NewString(), Path: "main.go", Checksum: "checksum", Language: "go"}}}
			if scenario.stage == "validation" {
				input.Files[0].Nodes = []schema.ASTNode{{NodeID: uuid.NewString(), FileID: input.Files[0].FileID, Type: "identifier", ParentID: uuid.NewString(), Span: schema.Span{StartLine: 1, EndLine: 1, EndByte: 1}}}
			}
			payload, err := json.Marshal(IndexRequest{RepoID: scenario.repoID, RepoName: scenario.name, ParseOutput: input, Options: IndexOptions{SkipVectors: true}})
			if err != nil {
				t.Fatal(err)
			}
			router := gin.New()
			router.POST("/api/v1/index", NewIndexHandler(db.DB, nil).Index)
			request := httptest.NewRequest("POST", "/api/v1/index", bytes.NewReader(payload))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			var result IndexResponse
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if response.Code != scenario.status || result.Status != "failed" || result.RunID == "" || result.Summary["failed_stage"] != scenario.stage || result.NodesCreated != 0 || len(result.Errors) == 0 || result.Error == "" || len(result.Details) == 0 {
				t.Fatalf("incorrect failure receipt: HTTP %d %+v", response.Code, result)
			}
		})
	}
}
