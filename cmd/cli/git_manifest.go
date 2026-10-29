package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/yourtionguo/CodeAtlas/internal/parser"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/internal/utils"
)

func gitCommand(ctx context.Context, root string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_NO_REPLACE_OBJECTS=1", "GIT_OPTIONAL_LOCKS=0")
	return cmd
}

type gitObjectReader struct {
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Reader
	cache  map[string][]byte
	total  int
}

func newGitObjectReader(ctx context.Context, root string) (*gitObjectReader, error) {
	cmd := gitCommand(ctx, root, "cat-file", "--batch")
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		input.Close()
		return nil, err
	}
	return &gitObjectReader{cmd: cmd, input: input, output: bufio.NewReader(output), cache: map[string][]byte{}}, nil
}
func (r *gitObjectReader) close() { _ = r.input.Close(); _ = r.cmd.Process.Kill(); _ = r.cmd.Wait() }
func (r *gitObjectReader) read(oid, kind string) ([]byte, error) {
	key := kind + ":" + oid
	if body, ok := r.cache[key]; ok {
		return body, nil
	}
	if _, err := fmt.Fprintln(r.input, oid); err != nil {
		return nil, err
	}
	header, err := r.output.ReadString('\n')
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(header)
	if len(fields) != 3 || fields[0] != oid || fields[1] != kind {
		return nil, fmt.Errorf("Git object is missing or has unexpected type: %s", oid)
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil || size < 0 || size > source.MaxManifestBytes || r.total+size > source.MaxManifestBytes {
		return nil, fmt.Errorf("Git snapshot exceeds supported byte budget")
	}
	body := make([]byte, size+1)
	if _, err := io.ReadFull(r.output, body); err != nil {
		return nil, err
	}
	if body[size] != '\n' {
		return nil, fmt.Errorf("invalid Git batch delimiter")
	}
	r.total += size
	r.cache[key] = body[:size]
	return body[:size], nil
}

// parseCommittedRepository parses only immutable, raw Git blobs in a private
// snapshot. Worktree edits, checkout filters and export substitutions cannot
// change the bytes attributed to the supplied commit.
func parseCommittedRepository(ctx context.Context, repoPath, revision string, workers int, verbose bool, logger *utils.Logger) (schema.ParseOutput, error) {
	var empty schema.ParseOutput
	revision = strings.ToLower(revision)
	if len(revision) != 40 && len(revision) != 64 {
		return empty, fmt.Errorf("--commit requires a full commit hash")
	}
	if _, err := hex.DecodeString(revision); err != nil {
		return empty, fmt.Errorf("--commit requires a hexadecimal commit hash")
	}
	abs, err := filepath.Abs(repoPath)
	if err != nil {
		return empty, err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return empty, err
	}
	rootBytes, err := gitCommand(ctx, abs, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return empty, fmt.Errorf("--commit requires a local Git worktree: %w", err)
	}
	root := strings.TrimSuffix(string(rootBytes), "\n")
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return empty, err
	}
	if root != abs {
		return empty, fmt.Errorf("--commit requires the Git root as --path: %s", root)
	}
	algorithmBytes, err := gitCommand(ctx, root, "rev-parse", "--show-object-format").Output()
	if err != nil {
		return empty, err
	}
	algorithm := strings.TrimSpace(string(algorithmBytes))
	reader, err := newGitObjectReader(ctx, root)
	if err != nil {
		return empty, err
	}
	defer reader.close()
	commit, err := reader.read(revision, "commit")
	if err != nil {
		return empty, err
	}
	actual, err := source.GitObjectID(algorithm, "commit", commit)
	if err != nil || actual != revision {
		return empty, fmt.Errorf("Git commit identity mismatch")
	}
	rootTree, err := source.CommitTree(commit, len(revision))
	if err != nil {
		return empty, err
	}
	listing, err := gitCommand(ctx, root, "ls-tree", "-rlz", "--full-tree", revision).Output()
	if err != nil {
		return empty, err
	}
	if len(listing) > source.MaxManifestBytes {
		return empty, fmt.Errorf("Git file listing exceeds supported budget")
	}
	snapshot, err := os.MkdirTemp("", "codeatlas-commit-")
	if err != nil {
		return empty, err
	}
	defer os.RemoveAll(snapshot)
	writeFile := func(p string, body []byte) error {
		destination := filepath.Join(snapshot, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return err
		}
		return os.WriteFile(destination, body, 0600)
	}
	var ignorePaths []string
	for _, entry := range bytes.Split(listing, []byte{0}) {
		header, name, ok := bytes.Cut(entry, []byte{'\t'})
		if !ok || string(name) != ".gitignore" {
			continue
		}
		fields := strings.Fields(string(header))
		if len(fields) != 4 || fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
			continue
		}
		size, err := strconv.Atoi(fields[3])
		if err != nil || size > source.MaxBlobBytes {
			return empty, fmt.Errorf("invalid committed .gitignore")
		}
		body, err := reader.read(fields[2], "blob")
		if err != nil {
			return empty, err
		}
		if err := writeFile(".gitignore", body); err != nil {
			return empty, err
		}
		ignorePaths = append(ignorePaths, filepath.Join(snapshot, ".gitignore"))
	}
	filter, err := parser.NewIgnoreFilter(ignorePaths, nil)
	if err != nil {
		return empty, err
	}
	type blob struct {
		oid  string
		body []byte
	}
	blobs := map[string]blob{}
	for _, entry := range bytes.Split(listing, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		header, name, ok := bytes.Cut(entry, []byte{'\t'})
		if !ok {
			return empty, fmt.Errorf("malformed Git file listing")
		}
		fields := strings.Fields(string(header))
		if len(fields) != 4 {
			return empty, fmt.Errorf("malformed Git file metadata")
		}
		if fields[1] != "blob" || (fields[0] != "100644" && fields[0] != "100755") {
			continue
		}
		p := string(name)
		if !parser.IsSupportedLanguage(parser.DetermineLanguage(p)) && path.Base(p) != "go.mod" && path.Base(p) != ".gitignore" {
			continue
		}
		p, err = source.RepositoryPath(p)
		if err != nil {
			return empty, err
		}
		ignored := filter.ShouldIgnore(p, false)
		for parent := path.Dir(p); parent != "." && !ignored; parent = path.Dir(parent) {
			ignored = filter.ShouldIgnore(parent, true)
		}
		if ignored {
			continue
		}
		size, err := strconv.Atoi(fields[3])
		if err != nil {
			return empty, err
		}
		if size > source.MaxBlobBytes {
			continue
		}
		if len(blobs) >= source.MaxManifestFiles {
			return empty, fmt.Errorf("Git snapshot exceeds file budget")
		}
		body, err := reader.read(fields[2], "blob")
		if err != nil {
			return empty, err
		}
		if err := writeFile(p, body); err != nil {
			return empty, err
		}
		blobs[p] = blob{oid: fields[2], body: body}
	}
	output, err := parseRepository(snapshot, workers, verbose, logger)
	if err != nil {
		return empty, err
	}
	if output.Metadata.FailureCount > 0 || len(output.Metadata.Errors) > 0 {
		return empty, fmt.Errorf("committed snapshot has parsing errors; refusing a versioned partial index")
	}
	manifest := &source.GitManifest{Version: 1, Algorithm: algorithm, Revision: revision, Selection: "indexed_files", Commit: commit, Trees: map[string][]byte{}}
	claims := make([]source.FileClaim, 0, len(output.Files))
	for _, file := range output.Files {
		blob, ok := blobs[file.Path]
		if !ok {
			return empty, fmt.Errorf("parsed file is outside Git snapshot: %s", file.Path)
		}
		manifest.Files = append(manifest.Files, source.ManifestFile{Path: file.Path, Content: blob.body})
		claims = append(claims, source.FileClaim{Path: file.Path, Checksum: file.Checksum, Size: file.Size})
		treeID := rootTree
		parts := strings.Split(file.Path, "/")
		for i, part := range parts {
			body, err := reader.read(treeID, "tree")
			if err != nil {
				return empty, err
			}
			manifest.Trees[treeID] = body
			if i == len(parts)-1 {
				break
			}
			// Find the parent-tree member without interpreting names as shell text.
			next, err := gitTreeChild(body, part, len(revision)/2)
			if err != nil {
				return empty, err
			}
			treeID = next
		}
	}
	sort.Slice(manifest.Files, func(i, j int) bool { return manifest.Files[i].Path < manifest.Files[j].Path })
	if _, err := manifest.Verify(ctx, revision, claims); err != nil {
		return empty, err
	}
	output.SourceManifest = manifest
	return output, nil
}

func gitTreeChild(body []byte, name string, oidBytes int) (string, error) {
	for len(body) > 0 {
		mode, rest, ok := bytes.Cut(body, []byte{' '})
		if !ok {
			return "", fmt.Errorf("malformed Git tree")
		}
		entry, rest, ok := bytes.Cut(rest, []byte{0})
		if !ok || len(rest) < oidBytes {
			return "", fmt.Errorf("malformed Git tree")
		}
		if string(entry) == name {
			if string(mode) != "40000" {
				return "", fmt.Errorf("Git path is not a tree")
			}
			return hex.EncodeToString(rest[:oidBytes]), nil
		}
		body = rest[oidBytes:]
	}
	return "", fmt.Errorf("missing Git tree member: %s", name)
}
