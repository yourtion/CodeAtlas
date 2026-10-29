package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func manifestFixture(t *testing.T, algorithm string) (*GitManifest, []FileClaim) {
	t.Helper()
	content := []byte("package test\r\n// 中文\r\nfunc Entry() {}\r\n")
	blob, err := GitObjectID(algorithm, "blob", content)
	require.NoError(t, err)
	raw, err := hex.DecodeString(blob)
	require.NoError(t, err)
	subtree := append([]byte("100644 main.go\x00"), raw...)
	subID, err := GitObjectID(algorithm, "tree", subtree)
	require.NoError(t, err)
	subRaw, err := hex.DecodeString(subID)
	require.NoError(t, err)
	root := append([]byte("40000 src\x00"), subRaw...)
	rootID, err := GitObjectID(algorithm, "tree", root)
	require.NoError(t, err)
	commit := []byte("tree " + rootID + "\nauthor Test <test@example.invalid> 0 +0000\ncommitter Test <test@example.invalid> 0 +0000\n\nfixture\n")
	revision, err := GitObjectID(algorithm, "commit", commit)
	require.NoError(t, err)
	checksum := sha256.Sum256(content)
	return &GitManifest{Version: 1, Algorithm: algorithm, Revision: revision, Selection: "indexed_files", Commit: commit, Trees: map[string][]byte{rootID: root, subID: subtree}, Files: []ManifestFile{{Path: "src/main.go", Content: content}}}, []FileClaim{{Path: "src/main.go", Size: int64(len(content)), Checksum: hex.EncodeToString(checksum[:])}}
}

func TestGitManifestVerifiesRawCommitMembership(t *testing.T) {
	for _, algorithm := range []string{"sha1", "sha256"} {
		t.Run(algorithm, func(t *testing.T) {
			m, claims := manifestFixture(t, algorithm)
			receipt, err := m.Verify(context.Background(), m.Revision, claims)
			require.NoError(t, err)
			require.Len(t, receipt.Digest, 64)
			require.Equal(t, 1, receipt.Files)
			require.Equal(t, "indexed_files", receipt.Selection)
			_, err = NewRef(ReadScope{RepoID: "11111111-1111-1111-1111-111111111111", Generation: "22222222-2222-2222-2222-222222222222", Revision: m.Revision}, claims[0].Path, claims[0].Checksum, GitContentVerified, 0, claims[0].Size, claims[0].Size)
			require.NoError(t, err)
		})
	}
}

func TestGitManifestRejectsForgedProofs(t *testing.T) {
	for _, scenario := range []string{"commit", "tree", "missing_tree", "bytes", "matching_fake_checksum", "claim_checksum", "size", "path", "duplicate", "missing_file", "selection", "algorithm", "symlink", "truncated_tree", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			m, claims := manifestFixture(t, "sha1")
			ctx := context.Background()
			switch scenario {
			case "commit":
				m.Commit = append(m.Commit, 'x')
			case "tree":
				for id := range m.Trees {
					m.Trees[id] = []byte("tampered")
					break
				}
			case "missing_tree":
				m.Trees = map[string][]byte{}
			case "bytes":
				m.Files[0].Content = []byte("modified worktree")
			case "matching_fake_checksum":
				m.Files[0].Content = []byte("modified worktree")
				sum := sha256.Sum256(m.Files[0].Content)
				claims[0].Checksum = hex.EncodeToString(sum[:])
				claims[0].Size = int64(len(m.Files[0].Content))
			case "claim_checksum":
				claims[0].Checksum = strings.Repeat("f", 64)
			case "size":
				claims[0].Size++
			case "path":
				claims[0].Path = "../main.go"
			case "duplicate":
				m.Files = append(m.Files, m.Files[0])
				claims = append(claims, claims[0])
			case "missing_file":
				m.Files = nil
			case "selection":
				m.Selection = "whole_repository"
			case "algorithm":
				m.Algorithm = "md5"
			case "symlink":
				// Rebuild an internally consistent commit whose leaf is a symlink.
				blob, _ := GitObjectID("sha1", "blob", m.Files[0].Content)
				raw, _ := hex.DecodeString(blob)
				tree := append([]byte("120000 main.go\x00"), raw...)
				treeID, _ := GitObjectID("sha1", "tree", tree)
				m.Commit = []byte("tree " + treeID + "\n\nsymlink\n")
				m.Revision, _ = GitObjectID("sha1", "commit", m.Commit)
				m.Trees = map[string][]byte{treeID: tree}
				m.Files[0].Path = "main.go"
				claims[0].Path = "main.go"
			case "truncated_tree":
				tree := []byte("100644 main.go\x00short")
				id, _ := GitObjectID("sha1", "tree", tree)
				m.Trees = map[string][]byte{id: tree}
			case "cancel":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			_, err := m.Verify(ctx, m.Revision, claims)
			require.Error(t, err)
		})
	}
}

func TestGitManifestRoundTripAndLimits(t *testing.T) {
	m, claims := manifestFixture(t, "sha1")
	encoded, err := json.Marshal(m)
	require.NoError(t, err)
	var copy GitManifest
	require.NoError(t, json.Unmarshal(encoded, &copy))
	first, err := m.Verify(context.Background(), m.Revision, claims)
	require.NoError(t, err)
	second, err := copy.Verify(context.Background(), m.Revision, claims)
	require.NoError(t, err)
	require.Equal(t, first, second)
	m.Files[0].Content = make([]byte, MaxBlobBytes+1)
	_, err = m.Verify(context.Background(), m.Revision, claims)
	require.Error(t, err)
}
