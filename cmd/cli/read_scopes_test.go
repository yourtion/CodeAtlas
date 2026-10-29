package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/client"
)

func TestScopeFileCanBeSavedAndReusedByCLI(t *testing.T) {
	scope := source.ReadScope{RepoID: uuid.NewString(), Revision: strings.Repeat("a", 40), Generation: uuid.NewString()}
	filename := filepath.Join(t.TempDir(), "scope.json")
	require.NoError(t, saveIndexScope(filename, &client.IndexResponse{RepoID: scope.RepoID, Summary: map[string]interface{}{"index_publication": map[string]interface{}{"generation": scope.Generation, "revision": scope.Revision}}}))
	scopes, err := loadReadScopes(filename)
	require.NoError(t, err)
	require.Equal(t, []source.ReadScope{scope}, scopes)
	received := make(chan []source.ReadScope, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(200)
			return
		}
		var body struct {
			Scopes []source.ReadScope `json:"scopes"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		received <- body.Scopes
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"prompt": "scoped", "scopes": body.Scopes, "results": []interface{}{}})
	}))
	defer server.Close()
	app := &cli.App{Commands: []*cli.Command{createAskCommand(), createSearchCommand()}}
	require.NoError(t, app.Run([]string{"codeatlas", "ask", "--question", "Entry", "--api-url", server.URL, "--scopes-file", filename, "--mode", "keyword", "--json"}))
	require.Equal(t, scopes, <-received)
	require.NoError(t, app.Run([]string{"codeatlas", "search", "--query", "Entry", "--api-url", server.URL, "--scopes-file", filename, "--mode", "keyword", "--json"}))
	require.Equal(t, scopes, <-received)
}

func TestReadScopeFileRejectsIncompleteAndOversizedInput(t *testing.T) {
	for _, value := range []string{"[]", "{}", "[{\"repo_id\":\"bad\"}]", strings.Repeat(" ", 16385)} {
		filename := filepath.Join(t.TempDir(), "bad.json")
		require.NoError(t, os.WriteFile(filename, []byte(value), 0600))
		_, err := loadReadScopes(filename)
		require.Error(t, err)
	}
	require.Error(t, saveIndexScope(filepath.Join(t.TempDir(), "invalid.json"), &client.IndexResponse{Summary: map[string]interface{}{}}))
}
