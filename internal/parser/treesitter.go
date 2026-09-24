package parser

import (
	"context"
	"fmt"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/c"
	"github.com/smacker/go-tree-sitter/cpp"
	"github.com/smacker/go-tree-sitter/golang"
	"github.com/smacker/go-tree-sitter/java"
	"github.com/smacker/go-tree-sitter/javascript"
	"github.com/smacker/go-tree-sitter/kotlin"
	"github.com/smacker/go-tree-sitter/python"
	"github.com/smacker/go-tree-sitter/swift"
	"github.com/smacker/go-tree-sitter/typescript/tsx"
	"github.com/smacker/go-tree-sitter/typescript/typescript"
	tree_sitter_objc "github.com/tree-sitter-grammars/tree-sitter-objc/bindings/go"
)

// TreeSitterParser wraps Tree-sitter parsers for multiple languages
type TreeSitterParser struct {
	// Existing parsers
	goParser     *sitter.Parser
	jsParser     *sitter.Parser
	tsParser     *sitter.Parser
	tsxParser    *sitter.Parser
	pythonParser *sitter.Parser

	// Mobile language parsers
	kotlinParser *sitter.Parser
	javaParser   *sitter.Parser
	swiftParser  *sitter.Parser
	objcParser   *sitter.Parser
	cParser      *sitter.Parser
	cppParser    *sitter.Parser

	// Existing languages
	goLang  *sitter.Language
	jsLang  *sitter.Language
	tsLang  *sitter.Language
	tsxLang *sitter.Language
	pyLang  *sitter.Language

	// Mobile languages
	kotlinLang *sitter.Language
	javaLang   *sitter.Language
	swiftLang  *sitter.Language
	objcLang   *sitter.Language
	cLang      *sitter.Language
	cppLang    *sitter.Language
}

// NewTreeSitterParser initializes Tree-sitter parsers for all supported languages
func NewTreeSitterParser() (*TreeSitterParser, error) {
	tsp := &TreeSitterParser{}

	// Initialize Go parser
	tsp.goLang = golang.GetLanguage()
	tsp.goParser = sitter.NewParser()
	tsp.goParser.SetLanguage(tsp.goLang)

	// Initialize JavaScript parser
	tsp.jsLang = javascript.GetLanguage()
	tsp.jsParser = sitter.NewParser()
	tsp.jsParser.SetLanguage(tsp.jsLang)

	// Initialize TypeScript parser
	tsp.tsLang = typescript.GetLanguage()
	tsp.tsParser = sitter.NewParser()
	tsp.tsParser.SetLanguage(tsp.tsLang)

	// Initialize TSX parser：JSX 语法仅 tsx grammar 支持，
	// 用 typescript grammar 解析 .tsx 会产生大量 ERROR 节点
	tsp.tsxLang = tsx.GetLanguage()
	tsp.tsxParser = sitter.NewParser()
	tsp.tsxParser.SetLanguage(tsp.tsxLang)

	// Initialize Python parser
	tsp.pyLang = python.GetLanguage()
	tsp.pythonParser = sitter.NewParser()
	tsp.pythonParser.SetLanguage(tsp.pyLang)

	// Initialize Kotlin parser (smacker/go-tree-sitter)
	tsp.kotlinLang = kotlin.GetLanguage()
	tsp.kotlinParser = sitter.NewParser()
	tsp.kotlinParser.SetLanguage(tsp.kotlinLang)

	// Initialize Java parser (smacker/go-tree-sitter)
	tsp.javaLang = java.GetLanguage()
	tsp.javaParser = sitter.NewParser()
	tsp.javaParser.SetLanguage(tsp.javaLang)

	// Initialize Swift parser (smacker/go-tree-sitter)
	tsp.swiftLang = swift.GetLanguage()
	tsp.swiftParser = sitter.NewParser()
	tsp.swiftParser.SetLanguage(tsp.swiftLang)

	// Initialize C parser (smacker/go-tree-sitter)
	tsp.cLang = c.GetLanguage()
	tsp.cParser = sitter.NewParser()
	tsp.cParser.SetLanguage(tsp.cLang)

	// Initialize C++ parser (smacker/go-tree-sitter)
	tsp.cppLang = cpp.GetLanguage()
	tsp.cppParser = sitter.NewParser()
	tsp.cppParser.SetLanguage(tsp.cppLang)

	// Initialize Objective-C parser (tree-sitter-grammars)
	tsp.objcLang = sitter.NewLanguage(tree_sitter_objc.Language())
	tsp.objcParser = sitter.NewParser()
	tsp.objcParser.SetLanguage(tsp.objcLang)

	return tsp, nil
}

// Parse parses content with the specified language and returns the root node
func (p *TreeSitterParser) Parse(content []byte, language string) (*sitter.Node, error) {
	if len(content) == 0 {
		return nil, fmt.Errorf("empty content provided")
	}

	var parser *sitter.Parser
	// scanner.DetermineLanguage 返回首字母大写形式（如 "TypeScript"/"Go"），
	// 统一小写化以匹配，避免大写语言标记落入 default 被当成不支持。
	switch strings.ToLower(language) {
	case "go":
		parser = p.goParser
	case "javascript", "js", "jsx":
		parser = p.jsParser
	case "typescript", "ts":
		parser = p.tsParser
	case "tsx":
		parser = p.tsxParser
	case "python", "py":
		parser = p.pythonParser
	case "kotlin", "kt":
		parser = p.kotlinParser
	case "java":
		parser = p.javaParser
	case "swift":
		parser = p.swiftParser
	case "objc", "objective-c":
		parser = p.objcParser
	case "c":
		parser = p.cParser
	case "cpp", "c++", "cc", "cxx":
		parser = p.cppParser
	default:
		return nil, fmt.Errorf("unsupported language: %s", language)
	}

	if parser == nil {
		return nil, fmt.Errorf("parser for language %s is nil", language)
	}

	tree, err := parser.ParseCtx(context.Background(), nil, content)
	if err != nil {
		return nil, fmt.Errorf("failed to parse content: %w", err)
	}

	if tree == nil {
		return nil, fmt.Errorf("parser returned nil tree")
	}

	rootNode := tree.RootNode()
	if rootNode == nil {
		return nil, fmt.Errorf("tree has no root node")
	}

	// Check for parse errors in the tree.
	// tree-sitter 的 HasError() 是全有/全无标志：只要解析树任何位置出现 ERROR/MISSING
	// 节点就返回 true。对多语言项目（如 ArkTS、含装饰器的新语法）这会导致整文件被
	// 标记为错误而丢弃——即使 99% 内容已正确解析。
	// 这里改为按错误节点字节数占比阈值化：只有当错误占比超过 threshold 时才报错，
	// 否则返回 rootNode + nil，让上层解析器照常提取（部分）符号。
	if rootNode.HasError() {
		ratio := errorByteRatio(rootNode, content)
		if ratio >= errorRatioThreshold {
			return rootNode, fmt.Errorf("parse tree contains errors")
		}
		// 错误占比低：视为可接受的局部瑕疵，返回 node 不报错
	}

	return rootNode, nil
}

// errorRatioThreshold 是 HasError() 升级为错误的最小错误字节占比。
// 单个不支持的语法构造（如 ArkTS 的 @Entry 装饰器）通常只占文件很小比例，
// 而 grammar 完全无法解析的文件错误占比会接近 1.0。0.3 兼顾两端。
const errorRatioThreshold = 0.3

// errorByteRatio 计算 tree-sitter 解析树中 ERROR 节点覆盖的字节占比。
// 递归遍历整棵树统计 ERROR 节点的字节跨度。MISSING 节点是 tree-sitter 为语法恢复
// 插入的占位符（如缺失的 `}`），字节跨度为 0，不计入占比——它们通常意味着语法
// 恢复成功（结构仍可提取），不应升级为整文件错误。
// 递归时遇到 ERROR 节点即累计其字节并跳过其子树（ERROR 的内容整体算错误，避免
// 重复计入嵌套的 ERROR）。
func errorByteRatio(root *sitter.Node, content []byte) float64 {
	total := len(content)
	if total == 0 {
		return 1.0
	}

	errorBytes := 0
	var walk func(n *sitter.Node)
	walk = func(n *sitter.Node) {
		if n == nil {
			return
		}
		if n.Type() == "ERROR" {
			end := int(n.EndByte())
			start := int(n.StartByte())
			if end > start {
				errorBytes += end - start
			}
			return // ERROR 的子树整体算错误，不重复计入
		}
		for i := 0; i < int(n.NamedChildCount()); i++ {
			walk(n.NamedChild(i))
		}
	}
	walk(root)

	return float64(errorBytes) / float64(total)
}

// Query executes a Tree-sitter query on the given node and returns matches.
// content 为节点所属的源文件内容，用于评估 query 谓词（如 #eq?）：
// tree-sitter 的谓词由调用方过滤，不过滤的话带谓词的 query 会返回
// 本应被谓词排除的 match（例如 require 检测会误匹配任意 foo("str") 调用）。
func (p *TreeSitterParser) Query(node *sitter.Node, queryString string, language string, content []byte) ([]*sitter.QueryMatch, error) {
	if node == nil {
		return nil, fmt.Errorf("node is nil")
	}

	if queryString == "" {
		return nil, fmt.Errorf("query string is empty")
	}

	var lang *sitter.Language
	// 与 Parse 一致，统一小写化以兼容 scanner 返回的大写语言标记。
	switch strings.ToLower(language) {
	case "go":
		lang = p.goLang
	case "javascript", "js", "jsx":
		lang = p.jsLang
	case "typescript", "ts":
		lang = p.tsLang
	case "tsx":
		lang = p.tsxLang
	case "python", "py":
		lang = p.pyLang
	case "kotlin", "kt":
		lang = p.kotlinLang
	case "java":
		lang = p.javaLang
	case "swift":
		lang = p.swiftLang
	case "objc", "objective-c":
		lang = p.objcLang
	case "c":
		lang = p.cLang
	case "cpp", "c++", "cc", "cxx":
		lang = p.cppLang
	default:
		return nil, fmt.Errorf("unsupported language: %s", language)
	}

	query, err := sitter.NewQuery([]byte(queryString), lang)
	if err != nil {
		return nil, fmt.Errorf("failed to create query: %w", err)
	}
	defer query.Close()

	cursor := sitter.NewQueryCursor()
	defer cursor.Close()

	cursor.Exec(query, node)

	var matches []*sitter.QueryMatch
	for {
		match, ok := cursor.NextMatch()
		if !ok {
			break
		}
		// 丢弃不满足谓词的 match：FilterPredicates 原地过滤 captures，
		// 全部被过滤掉的 match 没有剩余 capture，应跳过
		match = cursor.FilterPredicates(match, content)
		if len(match.Captures) == 0 {
			continue
		}
		matches = append(matches, match)
	}

	return matches, nil
}
