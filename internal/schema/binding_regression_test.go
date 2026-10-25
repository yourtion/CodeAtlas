package schema

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/parser"
)

func TestImplicitBindingRuntimeFamilies(t *testing.T) {
	for _, tc := range []struct {
		source, target string
		resolves       bool
	}{
		{"kotlin", "objcpp", false}, {"swift", "cpp", false},
		{"kotlin", "java", true}, {"objc", "c", true}, {"cpp", "c", true},
		{"swift", "objc", true}, {"typescript", "javascript", true},
	} {
		t.Run(tc.source+"_"+tc.target, func(t *testing.T) {
			mapper := NewSchemaMapper()
			_, err := mapper.CollectSymbols(makeParsedFile("source."+tc.source, tc.source,
				[]parser.ParsedSymbol{{Name: "caller", Kind: "function", Span: spanOf(1, 0)}},
				[]parser.ParsedDependency{{Type: "call", Source: "caller", Target: "client.add"}}))
			require.NoError(t, err)
			_, err = mapper.CollectSymbols(makeParsedFile("target."+tc.target, tc.target,
				[]parser.ParsedSymbol{{Name: "add", Kind: "function", Span: spanOf(1, 0)}}, nil))
			require.NoError(t, err)
			edges, err := mapper.ResolveEdges()
			require.NoError(t, err)
			edge, found := findEdge(edges, EdgeCall)
			require.True(t, found)
			require.Equal(t, tc.resolves, edge.TargetID != "")
		})
	}
}

func TestImportCannotChooseArbitraryHeaderFunction(t *testing.T) {
	mapper := NewSchemaMapper()
	_, err := mapper.CollectSymbols(makeParsedFile("main.cpp", "cpp", []parser.ParsedSymbol{{Name: "main", Kind: "function", Span: spanOf(1, 0)}},
		[]parser.ParsedDependency{{Type: "import", Source: "main", Target: "lib.h", TargetModule: "lib.h"}}))
	require.NoError(t, err)
	_, err = mapper.CollectSymbols(makeParsedFile("lib.h", "c", []parser.ParsedSymbol{{Name: "a", Kind: "function", Span: spanOf(1, 0)}, {Name: "b", Kind: "function", Span: spanOf(2, 10)}}, nil))
	require.NoError(t, err)
	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)
	edge, found := findEdge(edges, EdgeImport)
	require.True(t, found)
	require.Empty(t, edge.TargetID)
	require.Equal(t, "lib.h", edge.TargetModule)
}

func TestImportPreservesLanguageAndTargetFile(t *testing.T) {
	mapper := NewSchemaMapper()
	_, err := mapper.CollectSymbols(makeParsedFile("main.kt", "kotlin", []parser.ParsedSymbol{{Name: "caller", Kind: "function", Span: spanOf(1, 0)}},
		[]parser.ParsedDependency{{Type: "import", Source: "caller", Target: "com.example.User", TargetModule: "com.example.User"}}))
	require.NoError(t, err)
	var kotlinID string
	for _, lang := range []string{"java", "kotlin"} {
		file, err := mapper.CollectSymbols(makeParsedFile("User."+lang, lang, []parser.ParsedSymbol{{Name: "com.example.User", Kind: "class", Span: spanOf(1, 0)}}, nil))
		require.NoError(t, err)
		if lang == "kotlin" {
			kotlinID = file.Symbols[0].SymbolID
		}
	}
	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)
	edge, found := findEdge(edges, EdgeImport)
	require.True(t, found)
	require.Equal(t, kotlinID, edge.TargetID)
	require.Equal(t, "User.kotlin", edge.TargetFile)
}
