package source

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash"
	"sort"
	"strings"
)

const GitContentVerified = "git_content_verified"
const MaxManifestBytes = 64 << 20
const MaxBlobBytes = 1 << 20
const MaxManifestFiles = 10000

// GitManifest proves membership of the indexed byte set in a commit. It does
// not assert complete repository coverage, remote ownership or AST semantics.
// Objects are raw, uncompressed Git object bodies; JSON encodes bytes as base64.
type GitManifest struct {
	Version   int               `json:"version"`
	Algorithm string            `json:"algorithm"`
	Revision  string            `json:"revision"`
	Selection string            `json:"selection"`
	Commit    []byte            `json:"commit"`
	Trees     map[string][]byte `json:"trees"`
	Files     []ManifestFile    `json:"files"`
}

type ManifestFile struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
}
type FileClaim struct {
	Path     string
	Checksum string
	Size     int64
}
type ManifestReceipt struct {
	Digest    string `json:"digest"`
	Files     int    `json:"files"`
	Selection string `json:"selection"`
}

func GitObjectID(algorithm, kind string, body []byte) (string, error) {
	var h hash.Hash
	switch algorithm {
	case "sha1":
		h = sha1.New()
	case "sha256":
		h = sha256.New()
	default:
		return "", fmt.Errorf("unsupported Git object algorithm: %s", algorithm)
	}
	fmt.Fprintf(h, "%s %d\x00", kind, len(body))
	_, _ = h.Write(body)
	return hex.EncodeToString(h.Sum(nil)), nil
}

func CommitTree(commit []byte, oidLength int) (string, error) {
	line, _, ok := bytes.Cut(commit, []byte{'\n'})
	if !ok || !bytes.HasPrefix(line, []byte("tree ")) {
		return "", fmt.Errorf("commit has no root tree header")
	}
	root := string(line[5:])
	if len(root) != oidLength {
		return "", fmt.Errorf("invalid root tree identity")
	}
	if _, err := hex.DecodeString(root); err != nil {
		return "", fmt.Errorf("invalid root tree identity")
	}
	return root, nil
}

type treeMember struct{ mode, oid string }

func readTree(body []byte, oidBytes int) (map[string]treeMember, error) {
	entries := map[string]treeMember{}
	for len(body) > 0 {
		mode, remaining, ok := bytes.Cut(body, []byte{' '})
		if !ok {
			return nil, fmt.Errorf("malformed Git tree mode")
		}
		name, remaining, ok := bytes.Cut(remaining, []byte{0})
		if !ok || len(name) == 0 || bytes.Contains(name, []byte{'/'}) || len(remaining) < oidBytes {
			return nil, fmt.Errorf("malformed Git tree entry")
		}
		if _, ok := entries[string(name)]; ok {
			return nil, fmt.Errorf("duplicate Git tree entry")
		}
		entries[string(name)] = treeMember{mode: string(mode), oid: hex.EncodeToString(remaining[:oidBytes])}
		body = remaining[oidBytes:]
	}
	return entries, nil
}

func (m *GitManifest) Verify(ctx context.Context, revision string, claims []FileClaim) (*ManifestReceipt, error) {
	if m == nil || m.Version != 1 || m.Selection != "indexed_files" || len(claims) == 0 || len(claims) > MaxManifestFiles || len(m.Files) != len(claims) || len(m.Commit) > MaxManifestBytes {
		return nil, fmt.Errorf("invalid or incomplete indexed manifest")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	commitID, err := GitObjectID(m.Algorithm, "commit", m.Commit)
	if err != nil {
		return nil, err
	}
	if commitID != strings.ToLower(revision) || m.Revision != commitID {
		return nil, fmt.Errorf("manifest commit does not match revision")
	}
	root, err := CommitTree(m.Commit, len(commitID))
	if err != nil {
		return nil, err
	}
	if len(m.Trees) == 0 || len(m.Trees) > MaxManifestFiles*8 {
		return nil, fmt.Errorf("invalid manifest trees")
	}
	total := len(m.Commit)
	trees := map[string]map[string]treeMember{}
	for oid, body := range m.Trees {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		total += len(body)
		if total > MaxManifestBytes {
			return nil, fmt.Errorf("manifest exceeds byte limit")
		}
		actual, err := GitObjectID(m.Algorithm, "tree", body)
		if err != nil || actual != oid {
			return nil, fmt.Errorf("tree object identity mismatch")
		}
		entries, err := readTree(body, len(commitID)/2)
		if err != nil {
			return nil, err
		}
		trees[oid] = entries
	}
	claimMap := map[string]FileClaim{}
	for _, claim := range claims {
		p, err := RepositoryPath(claim.Path)
		if err != nil || p != claim.Path {
			return nil, fmt.Errorf("manifest claim path is not canonical")
		}
		if _, ok := claimMap[p]; ok {
			return nil, fmt.Errorf("duplicate manifest claim: %s", p)
		}
		claimMap[p] = claim
	}
	seen := map[string]bool{}
	for _, file := range m.Files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		claim, ok := claimMap[file.Path]
		if !ok || seen[file.Path] {
			return nil, fmt.Errorf("unexpected or duplicate manifest file: %s", file.Path)
		}
		seen[file.Path] = true
		total += len(file.Content)
		if total > MaxManifestBytes || len(file.Content) > MaxBlobBytes {
			return nil, fmt.Errorf("manifest exceeds byte limit")
		}
		sum := sha256.Sum256(file.Content)
		if claim.Checksum != hex.EncodeToString(sum[:]) || claim.Size != int64(len(file.Content)) {
			return nil, fmt.Errorf("parsed bytes do not match manifest: %s", file.Path)
		}
		treeID := root
		parts := strings.Split(file.Path, "/")
		for i, name := range parts {
			entries, ok := trees[treeID]
			if !ok {
				return nil, fmt.Errorf("missing Git tree proof for %s", file.Path)
			}
			entry, ok := entries[name]
			if !ok {
				return nil, fmt.Errorf("file is absent from commit: %s", file.Path)
			}
			if i < len(parts)-1 {
				if entry.mode != "40000" {
					return nil, fmt.Errorf("path traverses a non-tree: %s", file.Path)
				}
				treeID = entry.oid
				continue
			}
			if entry.mode != "100644" && entry.mode != "100755" {
				return nil, fmt.Errorf("source must be a regular Git blob: %s", file.Path)
			}
			oid, err := GitObjectID(m.Algorithm, "blob", file.Content)
			if err != nil || oid != entry.oid {
				return nil, fmt.Errorf("source bytes do not match commit: %s", file.Path)
			}
		}
	}
	canonical := *m
	canonical.Files = append([]ManifestFile(nil), m.Files...)
	sort.Slice(canonical.Files, func(i, j int) bool { return canonical.Files[i].Path < canonical.Files[j].Path })
	encoded, err := json.Marshal(&canonical)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	return &ManifestReceipt{Digest: hex.EncodeToString(digest[:]), Files: len(claims), Selection: m.Selection}, nil
}
