package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/yourtionguo/CodeAtlas/internal/parser"
)

// makeParsedFile 构造测试用的 ParsedFile。
func makeParsedFile(path, language string, symbols []parser.ParsedSymbol, deps []parser.ParsedDependency) *parser.ParsedFile {
	return &parser.ParsedFile{
		Path:         path,
		Language:     language,
		Content:      []byte("test content for " + path),
		Symbols:      symbols,
		Dependencies: deps,
	}
}

// spanOf 是构造 ParsedSpan 的便捷函数，避免每个用例重复写字段名。
func spanOf(startLine, startByte int) parser.ParsedSpan {
	return parser.ParsedSpan{
		StartLine: startLine,
		EndLine:   startLine,
		StartByte: startByte,
		EndByte:   startByte + 1,
	}
}

// findEdge 按 EdgeType 在边列表中查找首条匹配的边。
func findEdge(edges []DependencyEdge, et EdgeType) (DependencyEdge, bool) {
	for _, e := range edges {
		if e.EdgeType == et {
			return e, true
		}
	}
	return DependencyEdge{}, false
}

// TestResolveEdges_CrossFileCall 验证文件 A 的 caller 调用文件 B 的 callee 时，
// target_id 正确消解到 B 的符号。
func TestResolveEdges_CrossFileCall(t *testing.T) {
	mapper := NewSchemaMapper()

	fileA := makeParsedFile("a.go", "go",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "call", Source: "caller", Target: "callee"},
		},
	)
	fileB := makeParsedFile("b.go", "go",
		[]parser.ParsedSymbol{
			{Name: "callee", Kind: "function", Span: spanOf(1, 0)},
		},
		nil,
	)

	fileAOut, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)
	fileBOut, err := mapper.CollectSymbols(fileB)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	callEdge, ok := findEdge(edges, EdgeCall)
	require.True(t, ok, "应存在 call 边")
	assert.Equal(t, fileAOut.Symbols[0].SymbolID, callEdge.SourceID, "SourceID 应为 A 的 caller")
	assert.Equal(t, fileBOut.Symbols[0].SymbolID, callEdge.TargetID, "TargetID 应消解到 B 的 callee")
	assert.NotEmpty(t, callEdge.TargetID, "跨文件调用 target_id 不应为空")
}

// TestResolveEdges_SameNameDisambiguation_SameFile 验证同文件同名符号优先于
// 另一文件的同名符号：caller 与 helper 同在 a.go，b.go 也有 helper，
// 消歧应选中 a.go 的 helper。
func TestResolveEdges_SameNameDisambiguation_SameFile(t *testing.T) {
	mapper := NewSchemaMapper()

	fileA := makeParsedFile("a.go", "go",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
			{Name: "helper", Kind: "function", Span: spanOf(2, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "call", Source: "caller", Target: "helper"},
		},
	)
	fileB := makeParsedFile("b.go", "go",
		[]parser.ParsedSymbol{
			{Name: "helper", Kind: "function", Span: spanOf(1, 0)},
		},
		nil,
	)

	fileAOut, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)
	_, err = mapper.CollectSymbols(fileB)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	callEdge, ok := findEdge(edges, EdgeCall)
	require.True(t, ok, "应存在 call 边")

	aHelper := fileAOut.Symbols[1] // a.go 的 helper
	assert.Equal(t, aHelper.SymbolID, callEdge.TargetID, "同文件 helper 应优先")
	assert.NotEqual(t, "", callEdge.TargetID, "target_id 不应为空")
}

// TestResolveEdges_SameNameDisambiguation_ImportFile 验证当源文件无同名符号时，
// import 路径匹配的文件优先：a.go import b.go，b.go 与 c.go 都有 helper，
// 消歧应选中 b.go 的 helper。
func TestResolveEdges_SameNameDisambiguation_ImportFile(t *testing.T) {
	mapper := NewSchemaMapper()

	// a.go 通过 import 依赖 b.go（TargetModule 取 base 后与 b.go 文件名匹配）
	fileA := makeParsedFile("a.go", "go",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "import", Source: "caller", Target: "b", TargetModule: "pkg/b.go"},
			{Type: "call", Source: "caller", Target: "helper"},
		},
	)
	fileB := makeParsedFile("b.go", "go",
		[]parser.ParsedSymbol{
			{Name: "helper", Kind: "function", Span: spanOf(1, 0)},
		},
		nil,
	)
	fileC := makeParsedFile("c.go", "go",
		[]parser.ParsedSymbol{
			{Name: "helper", Kind: "function", Span: spanOf(1, 0)},
		},
		nil,
	)

	_, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)
	fileBOut, err := mapper.CollectSymbols(fileB)
	require.NoError(t, err)
	_, err = mapper.CollectSymbols(fileC)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	callEdge, ok := findEdge(edges, EdgeCall)
	require.True(t, ok, "应存在 call 边")
	assert.Equal(t, fileBOut.Symbols[0].SymbolID, callEdge.TargetID,
		"import 匹配的 b.go helper 应优先于 c.go")
	assert.NotEmpty(t, callEdge.TargetID, "target_id 不应为空")
}

// TestResolveEdges_SameNameDisambiguation_SameLanguage 验证当源文件无同名符号、
// 也无 import 关系时，同语言候选优先于跨语言候选。
// 这是 KMP 项目的典型场景：Kotlin 与 Swift 各有同名符号（如 Page），
// Kotlin 调用不应误关联到 Swift 的同名实现。
func TestResolveEdges_SameNameDisambiguation_SameLanguage(t *testing.T) {
	mapper := NewSchemaMapper()

	// Kotlin 文件 caller 调用 Page，既无同文件 Page，也无 import 关系
	fileKt := makeParsedFile("KtCaller.kt", "kotlin",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "call", Source: "caller", Target: "Page"},
		},
	)
	// Kotlin 侧的 Page 符号
	fileKtPage := makeParsedFile("KtPage.kt", "kotlin",
		[]parser.ParsedSymbol{
			{Name: "Page", Kind: "class", Span: spanOf(1, 0)},
		},
		nil,
	)
	// Swift 侧的同名 Page 符号（SymbolID 不同）
	fileSwiftPage := makeParsedFile("SwiftPage.swift", "swift",
		[]parser.ParsedSymbol{
			{Name: "Page", Kind: "class", Span: spanOf(1, 0)},
		},
		nil,
	)

	_, err := mapper.CollectSymbols(fileKt)
	require.NoError(t, err)
	ktPageOut, err := mapper.CollectSymbols(fileKtPage)
	require.NoError(t, err)
	swiftPageOut, err := mapper.CollectSymbols(fileSwiftPage)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	callEdge, ok := findEdge(edges, EdgeCall)
	require.True(t, ok, "应存在 call 边")
	assert.Equal(t, ktPageOut.Symbols[0].SymbolID, callEdge.TargetID,
		"同语言（kotlin）的 Page 应优先于跨语言（swift）的 Page")
	assert.NotEqual(t, swiftPageOut.Symbols[0].SymbolID, callEdge.TargetID,
		"不应误关联到 Swift 的同名符号")
}

// TestResolveEdges_ImportFQNResolution 验证 Kotlin/Java 的 FQN import 能正确消解。
// P0 修复前，resolveImportTarget 只按文件路径匹配，Kotlin 类符号的 FQN name 与
// import target_module 虽对齐却查不到，导致项目内部 import 全部悬空。
func TestResolveEdges_ImportFQNResolution(t *testing.T) {
	mapper := NewSchemaMapper()

	// Kotlin 文件 import 了 com.yourtion.X（FQN），且项目内有对应的 FQN 类符号
	fileA := makeParsedFile("a.kt", "kotlin",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "import", Source: "caller", Target: "com.yourtion.helper.Helper", TargetModule: "com.yourtion.helper.Helper"},
		},
	)
	// Helper 类符号的 Name 是 FQN
	fileB := makeParsedFile("Helper.kt", "kotlin",
		[]parser.ParsedSymbol{
			{Name: "com.yourtion.helper.Helper", Kind: "class", Span: spanOf(1, 0)},
		},
		nil,
	)

	_, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)
	fileBOut, err := mapper.CollectSymbols(fileB)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	importEdge, ok := findEdge(edges, EdgeImport)
	require.True(t, ok, "应存在 import 边")
	assert.Equal(t, fileBOut.Symbols[0].SymbolID, importEdge.TargetID,
		"FQN import 应消解到 FQN 同名的类符号")
	assert.NotEmpty(t, importEdge.TargetID, "import target_id 不应为空")
}

// TestResolveEdges_ImportFQNFunctionResolution 验证函数/属性 import（target 是 FQN
// 但符号是短名）的消解。P0 策略 2：取 FQN 末段查短名符号。
func TestResolveEdges_ImportFQNFunctionResolution(t *testing.T) {
	mapper := NewSchemaMapper()

	fileA := makeParsedFile("a.kt", "kotlin",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
		},
		[]parser.ParsedDependency{
			// import 一个顶层函数：FQN 是 com.yourtion.utils.doWork
			{Type: "import", Source: "caller", Target: "com.yourtion.utils.doWork", TargetModule: "com.yourtion.utils.doWork"},
		},
	)
	// 函数符号 Name 是短名，位于 utils/ 目录下（包路径一致）
	fileB := makeParsedFile("utils/doWork.kt", "kotlin",
		[]parser.ParsedSymbol{
			{Name: "doWork", Kind: "function", Span: spanOf(1, 0)},
		},
		nil,
	)

	_, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)
	fileBOut, err := mapper.CollectSymbols(fileB)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	importEdge, ok := findEdge(edges, EdgeImport)
	require.True(t, ok, "应存在 import 边")
	assert.Equal(t, fileBOut.Symbols[0].SymbolID, importEdge.TargetID,
		"函数 FQN import 应通过末段+包路径校验消解到短名函数符号")
}

// TestResolveEdges_ReceiverCallResolution 验证带 receiver 的 call target
// （如 "view.renderPage"）能消解到方法短名符号。P1：parser 保留 receiver，
// mapper resolveCandidate* 取最后一段查候选。
func TestResolveEdges_ReceiverCallResolution(t *testing.T) {
	mapper := NewSchemaMapper()

	// caller 调用 view.renderPage（带 receiver 的限定名）
	fileA := makeParsedFile("a.kt", "kotlin",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "call", Source: "caller", Target: "view.renderPage"},
		},
	)
	// renderPage 方法定义（短名符号）
	fileB := makeParsedFile("b.kt", "kotlin",
		[]parser.ParsedSymbol{
			{Name: "renderPage", Kind: "function", Span: spanOf(1, 0)},
		},
		nil,
	)

	_, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)
	fileBOut, err := mapper.CollectSymbols(fileB)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	callEdge, ok := findEdge(edges, EdgeCall)
	require.True(t, ok, "应存在 call 边")
	assert.Equal(t, fileBOut.Symbols[0].SymbolID, callEdge.TargetID,
		"带 receiver 的 call target 应消解到最后一段（renderPage）对应的符号")
	assert.NotEmpty(t, callEdge.TargetID, "target_id 不应为空")
}

// TestResolveEdges_DanglingEdge 验证调用不存在的符号时保留悬空边：
// target_id 为空但边仍然生成。
func TestResolveEdges_DanglingEdge(t *testing.T) {
	mapper := NewSchemaMapper()

	fileA := makeParsedFile("a.go", "go",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "call", Source: "caller", Target: "nonexistent"},
		},
	)

	fileAOut, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	callEdge, ok := findEdge(edges, EdgeCall)
	require.True(t, ok, "悬空 call 边应保留")
	assert.Equal(t, fileAOut.Symbols[0].SymbolID, callEdge.SourceID, "SourceID 应为 caller")
	assert.Empty(t, callEdge.TargetID, "不存在的 target 应为空（悬空边）")
}

// TestResolveEdges_ImportEdge 验证 import 边保留 TargetModule 字段。
func TestResolveEdges_ImportEdge(t *testing.T) {
	mapper := NewSchemaMapper()

	fileA := makeParsedFile("a.go", "go",
		[]parser.ParsedSymbol{
			{Name: "caller", Kind: "function", Span: spanOf(1, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "import", Source: "caller", Target: "fmt", TargetModule: "fmt", IsExternal: true},
		},
	)

	_, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	importEdge, ok := findEdge(edges, EdgeImport)
	require.True(t, ok, "应存在 import 边")
	assert.Equal(t, EdgeImport, importEdge.EdgeType)
	assert.Equal(t, "fmt", importEdge.TargetModule, "import 边应保留 TargetModule")
}

// TestResolveEdges_MapEdgeType_ImplementsDeclaration 验证 implements_declaration
// 类型被正确映射为 EdgeImplementsDeclaration。
func TestResolveEdges_MapEdgeType_ImplementsDeclaration(t *testing.T) {
	mapper := NewSchemaMapper()

	fileA := makeParsedFile("a.go", "go",
		[]parser.ParsedSymbol{
			{Name: "impl", Kind: "function", Span: spanOf(1, 0)},
			{Name: "decl", Kind: "function", Span: spanOf(2, 0)},
		},
		[]parser.ParsedDependency{
			{Type: "implements_declaration", Source: "impl", Target: "decl"},
		},
	)

	fileAOut, err := mapper.CollectSymbols(fileA)
	require.NoError(t, err)

	edges, err := mapper.ResolveEdges()
	require.NoError(t, err)

	edge, ok := findEdge(edges, EdgeImplementsDeclaration)
	require.True(t, ok, "应存在 implements_declaration 边")
	assert.Equal(t, EdgeImplementsDeclaration, edge.EdgeType)
	assert.Equal(t, fileAOut.Symbols[0].SymbolID, edge.SourceID, "SourceID 应为 impl")
	assert.Equal(t, fileAOut.Symbols[1].SymbolID, edge.TargetID, "TargetID 应为 decl")
	assert.NotEmpty(t, edge.TargetID, "target_id 不应为空")
}
