package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v2"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/pkg/client"
)

func TestIndexCLIIdentitySelection(t *testing.T) {
	for _, scenario := range []string{"path", "input", "explicit_legacy", "incremental"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc Entry() {}\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/scope\n\ngo 1.25\n"), 0600))
			received := make(chan client.IndexRequest, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					w.WriteHeader(http.StatusOK)
					return
				}
				var captured client.IndexRequest
				if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				received <- captured
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(client.IndexResponse{RepoID: "test", Status: "success", Duration: "1ms"})
			}))
			defer server.Close()
			args := []string{"codeatlas", "index", "--api-url", server.URL, "--workers", "1", "--skip-vectors"}
			if scenario == "input" {
				bundle := filepath.Join(dir, "parsed.json")
				require.NoError(t, os.WriteFile(bundle, []byte(`{"files":[],"relationships":[],"metadata":{}}`), 0600))
				args = append(args, "--input", bundle, "--name", "input")
			} else {
				args = append(args, "--path", dir)
			}
			if scenario == "explicit_legacy" {
				args = append(args, "--identity-scheme", "legacy")
			}
			if scenario == "incremental" {
				args = append(args, "--incremental")
			}
			app := &cli.App{Commands: []*cli.Command{createIndexCommand()}}
			require.NoError(t, app.Run(args))
			captured := <-received
			expected := schema.LegacyIdentity
			if scenario == "path" {
				expected = schema.RepositoryIdentityV1
			}
			require.Equal(t, expected, captured.Options.IdentityScheme)
			if scenario != "input" {
				require.Len(t, captured.ParseOutput.Files, 1)
				require.Equal(t, "main.go", captured.ParseOutput.Files[0].Path)
			}
		})
	}
}
