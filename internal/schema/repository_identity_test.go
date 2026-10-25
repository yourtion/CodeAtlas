package schema

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func identityFixture() *ParseOutput {
	fid, sid, tid, parent, child := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	return &ParseOutput{Files: []File{{FileID: fid, Path: "src/./main.go", Language: "go", Checksum: strings.Repeat("a", 64), Size: 50,
		Symbols: []Symbol{{SymbolID: sid, FileID: fid, Name: "caller"}, {SymbolID: tid, FileID: fid, Name: "callee"}},
		Nodes:   []ASTNode{{NodeID: parent, FileID: fid}, {NodeID: child, FileID: fid, ParentID: parent}},
	}}, Relationships: []DependencyEdge{{EdgeID: uuid.NewString(), SourceID: sid, TargetID: tid, SourceFile: "src/./main.go", TargetFile: "src/./main.go", EdgeType: EdgeCall}}}
}

func TestRepositoryIdentityRemapsWithoutMutatingInput(t *testing.T) {
	input := identityFixture()
	original, err := json.Marshal(input)
	require.NoError(t, err)
	a, err := ScopeRepository(input, uuid.NewString())
	require.NoError(t, err)
	b, err := ScopeRepository(input, uuid.NewString())
	require.NoError(t, err)
	require.NotEqual(t, a.Files[0].FileID, b.Files[0].FileID)
	require.NotEqual(t, a.Files[0].Symbols[0].SymbolID, b.Files[0].Symbols[0].SymbolID)
	require.NotEqual(t, a.Files[0].Nodes[0].NodeID, b.Files[0].Nodes[0].NodeID)
	require.NotEqual(t, a.Relationships[0].EdgeID, b.Relationships[0].EdgeID)
	require.Equal(t, "src/main.go", a.Files[0].Path)
	require.Equal(t, a.Files[0].FileID, a.Files[0].Symbols[0].FileID)
	require.Equal(t, a.Files[0].FileID, a.Files[0].Nodes[0].FileID)
	require.Equal(t, a.Files[0].Nodes[0].NodeID, a.Files[0].Nodes[1].ParentID)
	require.Equal(t, a.Files[0].Symbols[0].SymbolID, a.Relationships[0].SourceID)
	require.Equal(t, a.Files[0].Symbols[1].SymbolID, a.Relationships[0].TargetID)
	require.Equal(t, a.Files[0].Path, a.Relationships[0].SourceFile)
	current, err := json.Marshal(input)
	require.NoError(t, err)
	require.Equal(t, original, current)
	repo := uuid.NewString()
	one, err := ScopeRepository(input, repo)
	require.NoError(t, err)
	two, err := ScopeRepository(input, repo)
	require.NoError(t, err)
	require.Equal(t, one, two)
}

func TestRepositoryIdentityRejectsInvalidManifest(t *testing.T) {
	for _, scenario := range []string{"absolute", "escape", "windows", "virtual", "duplicate_path", "foreign_symbol", "missing_parent", "foreign_target", "foreign_source_path", "duplicate_edge"} {
		t.Run(scenario, func(t *testing.T) {
			input := identityFixture()
			switch scenario {
			case "absolute":
				input.Files[0].Path = "/tmp/main.go"
			case "escape":
				input.Files[0].Path = "../main.go"
			case "windows":
				input.Files[0].Path = `C:\main.go`
			case "virtual":
				input.Files[0].Path = ExternalFilePath
			case "duplicate_path":
				f := input.Files[0]
				f.FileID = uuid.NewString()
				f.Path = "src/main.go"
				input.Files = append(input.Files, f)
			case "foreign_symbol":
				input.Files[0].Symbols[0].FileID = uuid.NewString()
			case "missing_parent":
				input.Files[0].Nodes[0].ParentID = uuid.NewString()
			case "foreign_target":
				input.Relationships[0].TargetID = uuid.NewString()
			case "foreign_source_path":
				input.Relationships[0].SourceFile = "other.go"
			case "duplicate_edge":
				input.Relationships = append(input.Relationships, input.Relationships[0])
			}
			_, err := ScopeRepository(input, uuid.NewString())
			require.Error(t, err)
		})
	}
	_, err := ScopeRepository(nil, uuid.NewString())
	require.Error(t, err)
	_, err = ScopeRepository(identityFixture(), "invalid")
	require.Error(t, err)
}
