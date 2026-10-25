package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func TestIndexHandlerPublicationRevision(t *testing.T) {
	if testing.Short() {
		t.Skip("requires PostgreSQL")
	}
	db := models.SetupTestDB(t)
	defer db.TeardownTestDB(t)
	db.SetMaxOpenConns(1)
	router := gin.New()
	router.POST("/api/v1/index", NewIndexHandler(db.DB, nil).Index)
	req := IndexRequest{
		RepoID: uuid.NewString(), RepoName: "http-publication", CommitHash: strings.Repeat("A", 40),
		ParseOutput: schema.ParseOutput{Metadata: schema.ParseMetadata{Version: "test"}, Files: []schema.File{
			{FileID: uuid.NewString(), Path: "main.go", Language: "go", Checksum: "test", Size: 1},
		}},
		Options: IndexOptions{SkipVectors: true},
	}
	post := func(req IndexRequest) *httptest.ResponseRecorder {
		body, err := json.Marshal(req)
		require.NoError(t, err)
		request := httptest.NewRequest(http.MethodPost, "/api/v1/index", bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	response := post(req)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var receipt struct {
		Summary struct {
			Publication models.IndexPublication `json:"index_publication"`
		} `json:"summary"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &receipt))
	require.Equal(t, strings.ToLower(req.CommitHash), receipt.Summary.Publication.Revision)
	require.Equal(t, "reported", receipt.Summary.Publication.RevisionStatus)
	repo, err := models.NewRepositoryRepository(db.DB).GetByID(context.Background(), req.RepoID)
	require.NoError(t, err)
	require.Equal(t, receipt.Summary.Publication.Revision, repo.CommitHash)
	for _, revision := range []string{"short", strings.Repeat("z", 40)} {
		req.CommitHash = revision
		response = post(req)
		require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	}
	req.CommitHash = strings.Repeat("b", 40)
	req.Options.Incremental = true
	response = post(req)
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	current, err := models.NewRepositoryRepository(db.DB).GetByID(context.Background(), req.RepoID)
	require.NoError(t, err)
	require.Equal(t, repo.CommitHash, current.CommitHash)
	require.Equal(t, repo.Metadata["index_publication"], current.Metadata["index_publication"])
}
