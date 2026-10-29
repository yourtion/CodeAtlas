package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/internal/utils"
)

func testGit(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.name=CodeAtlas Test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "-c", "core.autocrlf=false", "-c", "core.attributesFile=/dev/null"}, args...)...)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, string(output))
	return strings.TrimSpace(string(output))
}

func TestCommittedParseIgnoresDirtyWorktreeAndFilters(t *testing.T) {
	for _, algorithm := range []string{"sha1", "sha256"} {
		t.Run(algorithm, func(t *testing.T) {
			root := t.TempDir()
			testGit(t, root, "init", "--object-format="+algorithm)
			require.NoError(t, os.MkdirAll(filepath.Join(root, "src"), 0700))
			original := []byte("package sample\r\n// 中文\r\nfunc Committed() {}\r\n")
			require.NoError(t, os.WriteFile(filepath.Join(root, "src/main.go"), original, 0600))
			require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.invalid/proof\ngo 1.25\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(root, ".gitignore"), []byte("ignored.go\n"), 0600))
			require.NoError(t, os.WriteFile(filepath.Join(root, "ignored.go"), []byte("invalid syntax"), 0600))
			testGit(t, root, "add", "-f", ".")
			testGit(t, root, "commit", "-m", "A")
			revision := testGit(t, root, "rev-parse", "HEAD")
			require.NoError(t, os.WriteFile(filepath.Join(root, "src/main.go"), []byte("package sample\nfunc Dirty() {}\n"), 0600))
			output, err := parseCommittedRepository(context.Background(), root, revision, 1, false, utils.NewLogger(false))
			require.NoError(t, err)
			require.Len(t, output.Files, 1)
			require.Equal(t, "src/main.go", output.Files[0].Path)
			require.NotNil(t, output.SourceManifest)
			require.Equal(t, original, output.SourceManifest.Files[0].Content)
			var names []string
			for _, s := range output.Files[0].Symbols {
				names = append(names, s.Name)
			}
			require.Contains(t, names, "Committed")
			require.NotContains(t, names, "Dirty")
			bundle := filepath.Join(t.TempDir(), "bundle.json")
			require.NoError(t, (&ParseCommand{Path: root, CommitHash: revision, Output: bundle, Workers: 1}).Execute())
			decoded, err := loadParseOutput(bundle)
			require.NoError(t, err)
			require.NotNil(t, decoded.SourceManifest)
			claims := []source.FileClaim{{Path: decoded.Files[0].Path, Size: decoded.Files[0].Size, Checksum: decoded.Files[0].Checksum}}
			_, err = decoded.SourceManifest.Verify(context.Background(), revision, claims)
			require.NoError(t, err)
			_, err = parseCommittedRepository(context.Background(), filepath.Join(root, "src"), revision, 1, false, utils.NewLogger(false))
			require.Error(t, err)
			data, err := json.Marshal(decoded)
			require.NoError(t, err)
			var roundTrip schema.ParseOutput
			require.NoError(t, json.Unmarshal(data, &roundTrip))
			require.Equal(t, revision, roundTrip.SourceManifest.Revision)
		})
	}
}

func TestCommittedParseRejectsBadRevisionAndCanceledContext(t *testing.T) {
	root := t.TempDir()
	testGit(t, root, "init")
	require.NoError(t, os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0600))
	testGit(t, root, "add", ".")
	testGit(t, root, "commit", "-m", "init")
	for _, revision := range []string{"HEAD", "abc", strings.Repeat("f", 40)} {
		_, err := parseCommittedRepository(context.Background(), root, revision, 1, false, utils.NewLogger(false))
		require.Error(t, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := parseCommittedRepository(ctx, root, testGit(t, root, "rev-parse", "HEAD"), 1, false, utils.NewLogger(false))
	require.Error(t, err)
	require.Error(t, (&ParseCommand{Path: root, CommitHash: strings.Repeat("a", 40), Semantic: true}).Execute())
}
