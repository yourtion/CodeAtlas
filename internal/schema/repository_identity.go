package schema

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/source"
)

const RepositoryIdentityV1 = "repo_v1"
const LegacyIdentity = "legacy"

// RepositoryPath accepts repository-relative POSIX paths only. Backslashes and
// drive prefixes are rejected rather than reinterpreted across platforms.
func RepositoryPath(value string) (string, error) {
	return source.RepositoryPath(value)
}

// ScopeRepository creates a separate upload value; the original parser output
// remains usable for another repository. ID references are remapped together.
func ScopeRepository(input *ParseOutput, repoID string) (*ParseOutput, error) {
	if input == nil {
		return nil, fmt.Errorf("parse output is required")
	}
	namespace, err := uuid.Parse(repoID)
	if err != nil {
		return nil, fmt.Errorf("repo_v1 requires a UUID repo_id: %w", err)
	}
	id := func(key string) string { return uuid.NewSHA1(namespace, []byte(key)).String() }
	fileIDs, symbolIDs, nodeIDs, paths := map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
	seenPaths := map[string]bool{}
	output := *input
	output.Files = make([]File, len(input.Files))
	for i, original := range input.Files {
		file := original
		file.Path, err = RepositoryPath(original.Path)
		if err != nil {
			return nil, err
		}
		if original.FileID == "" || original.FileID == ExternalFileID || fileIDs[original.FileID] != "" || seenPaths[file.Path] {
			return nil, fmt.Errorf("duplicate or reserved file identity/path: %s", original.Path)
		}
		seenPaths[file.Path] = true
		file.FileID = id("file:v1:" + file.Path + ":" + file.Checksum)
		fileIDs[original.FileID], paths[original.Path] = file.FileID, file.Path
		file.Symbols = append([]Symbol(nil), original.Symbols...)
		for j := range file.Symbols {
			s := &file.Symbols[j]
			if s.FileID != original.FileID || s.SymbolID == "" || symbolIDs[s.SymbolID] != "" {
				return nil, fmt.Errorf("invalid symbol identity in %s", original.Path)
			}
			newID := id(fmt.Sprintf("symbol:v1:%s:%s:%d:%d", file.FileID, s.Name, s.Span.StartLine, s.Span.StartByte))
			symbolIDs[s.SymbolID] = newID
			s.SymbolID, s.FileID = newID, file.FileID
		}
		file.Nodes = append([]ASTNode(nil), original.Nodes...)
		for j := range file.Nodes {
			n := &file.Nodes[j]
			if n.FileID != original.FileID || n.NodeID == "" || nodeIDs[n.NodeID] != "" {
				return nil, fmt.Errorf("invalid AST identity in %s", original.Path)
			}
			newID := id("node:v1:" + n.NodeID)
			nodeIDs[n.NodeID] = newID
			n.NodeID, n.FileID = newID, file.FileID
		}
		output.Files[i] = file
	}
	for i := range output.Files {
		for j := range output.Files[i].Nodes {
			n := &output.Files[i].Nodes[j]
			if n.ParentID != "" {
				mapped, ok := nodeIDs[n.ParentID]
				if !ok {
					return nil, fmt.Errorf("missing AST parent: %s", n.ParentID)
				}
				n.ParentID = mapped
			}
		}
	}
	output.Relationships = append([]DependencyEdge(nil), input.Relationships...)
	seenEdges := map[string]bool{}
	for i := range output.Relationships {
		e := &output.Relationships[i]
		if e.EdgeID == "" || seenEdges[e.EdgeID] {
			return nil, fmt.Errorf("duplicate or missing edge identity")
		}
		seenEdges[e.EdgeID] = true
		source, ok := symbolIDs[e.SourceID]
		if !ok {
			return nil, fmt.Errorf("edge source outside indexed manifest: %s", e.SourceID)
		}
		e.SourceID = source
		e.EdgeID = id("edge:v1:" + e.EdgeID)
		if e.TargetID != "" {
			target, ok := symbolIDs[e.TargetID]
			if !ok {
				return nil, fmt.Errorf("edge target outside indexed manifest: %s", e.TargetID)
			}
			e.TargetID = target
		}
		if e.SourceFile != "" {
			p, ok := paths[e.SourceFile]
			if !ok {
				return nil, fmt.Errorf("edge source path outside indexed manifest: %s", e.SourceFile)
			}
			e.SourceFile = p
		}
		if e.TargetFile != "" {
			p, err := RepositoryPath(e.TargetFile)
			if err != nil {
				return nil, err
			}
			e.TargetFile = p
		}
	}
	return &output, nil
}
