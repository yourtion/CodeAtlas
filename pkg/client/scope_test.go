package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/source"
)

func TestClientScopeRequestsAndSourceResponses(t *testing.T) {
	scope := source.ReadScope{RepoID: uuid.NewString(), Generation: uuid.NewString()}
	received := make(chan []source.ReadScope, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var scopes []source.ReadScope
		if r.Method == "GET" {
			_ = json.Unmarshal([]byte(r.URL.Query().Get("scopes")), &scopes)
		} else {
			var body struct {
				Scopes []source.ReadScope `json:"scopes"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			scopes = body.Scopes
		}
		received <- scopes
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"scopes": scopes, "results": []interface{}{map[string]interface{}{"symbol_id": "symbol", "source_ref": map[string]interface{}{"repo_id": scope.RepoID, "generation": scope.Generation, "revision_status": "version_unknown"}}}, "symbols": []interface{}{}, "blocks": []interface{}{}, "chunks": []interface{}{}})
	}))
	defer server.Close()
	api := NewAPIClient(server.URL, WithMaxRetries(0))
	response, err := api.Search(context.Background(), "Entry", nil, SearchFilters{Scopes: []source.ReadScope{scope}, Mode: "keyword"})
	require.NoError(t, err)
	require.Equal(t, []source.ReadScope{scope}, <-received)
	require.NotNil(t, response.Results[0].SourceRef)
	require.Equal(t, scope.Generation, response.Results[0].SourceRef.Generation)
	_, err = api.Ask(context.Background(), &QARequest{Query: "Entry", Scopes: []source.ReadScope{scope}})
	require.NoError(t, err)
	require.Equal(t, []source.ReadScope{scope}, <-received)
	_, err = api.GetTransitiveCallees(context.Background(), uuid.NewString(), 3, scope)
	require.NoError(t, err)
	require.Equal(t, []source.ReadScope{scope}, <-received)
	_, err = api.GetChunks(context.Background(), []string{uuid.NewString()}, scope)
	require.NoError(t, err)
	require.Equal(t, []source.ReadScope{scope}, <-received)
}
