package parser

import (
	"testing"
)

func TestNewTreeSitterParser(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create TreeSitterParser: %v", err)
	}

	if parser == nil {
		t.Fatal("Parser is nil")
	}

	if parser.goParser == nil {
		t.Error("Go parser not initialized")
	}

	if parser.jsParser == nil {
		t.Error("JavaScript parser not initialized")
	}

	if parser.tsParser == nil {
		t.Error("TypeScript parser not initialized")
	}

	if parser.pythonParser == nil {
		t.Error("Python parser not initialized")
	}
}

func TestParse_Go(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	tests := []struct {
		name        string
		content     string
		expectError bool
	}{
		{
			name: "valid Go code",
			content: `package main

func main() {
	println("Hello, World!")
}`,
			expectError: false,
		},
		{
			name: "Go with struct and main",
			content: `package main

type Person struct {
	Name string
	Age  int
}

func main() {}`,
			expectError: false,
		},
		{
			name:        "invalid Go syntax",
			content:     `package main\nfunc {`,
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node, err := parser.Parse([]byte(tt.content), "go")

			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if node == nil {
					t.Error("Node is nil")
				}
			}
		})
	}
}

func TestParse_JavaScript(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	tests := []struct {
		name        string
		content     string
		language    string
		expectError bool
	}{
		{
			name: "valid JavaScript",
			content: `function greet(name) {
	console.log("Hello, " + name);
}`,
			language:    "javascript",
			expectError: false,
		},
		{
			name:        "arrow function",
			content:     `const add = (a, b) => a + b;`,
			language:    "js",
			expectError: false,
		},
		{
			name: "class definition",
			content: `class Person {
	constructor(name) {
		this.name = name;
	}
}`,
			language:    "jsx",
			expectError: false,
		},
		{
			name:        "invalid JavaScript syntax",
			content:     `function {`,
			language:    "javascript",
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node, err := parser.Parse([]byte(tt.content), tt.language)

			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if node == nil {
					t.Error("Node is nil")
				}
			}
		})
	}
}

func TestParse_TypeScript(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	tests := []struct {
		name        string
		content     string
		language    string
		expectError bool
	}{
		{
			name: "valid TypeScript",
			content: `function greet(name: string): void {
	console.log("Hello, " + name);
}`,
			language:    "typescript",
			expectError: false,
		},
		{
			name: "interface definition",
			content: `interface Person {
	name: string;
	age: number;
}`,
			language:    "ts",
			expectError: false,
		},
		{
			name: "generic function",
			content: `function identity<T>(arg: T): T {
	return arg;
}`,
			language:    "tsx",
			expectError: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node, err := parser.Parse([]byte(tt.content), tt.language)

			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if node == nil {
					t.Error("Node is nil")
				}
			}
		})
	}
}

func TestParse_Python(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	tests := []struct {
		name        string
		content     string
		language    string
		expectError bool
	}{
		{
			name: "valid Python",
			content: `def greet(name):
    print(f"Hello, {name}")`,
			language:    "python",
			expectError: false,
		},
		{
			name: "class definition",
			content: `class Person:
    def __init__(self, name):
        self.name = name`,
			language:    "py",
			expectError: false,
		},
		{
			name: "async function",
			content: `async def fetch_data():
    return await get_data()`,
			language:    "python",
			expectError: false,
		},
		{
			name:        "invalid Python syntax",
			content:     `def ():`,
			language:    "python",
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node, err := parser.Parse([]byte(tt.content), tt.language)

			if tt.expectError {
				if err == nil {
					t.Error("Expected error but got none")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
				if node == nil {
					t.Error("Node is nil")
				}
			}
		})
	}
}

func TestParse_UnsupportedLanguage(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	_, err = parser.Parse([]byte("some content"), "rust")
	if err == nil {
		t.Error("Expected error for unsupported language")
	}
}

func TestParse_EmptyContent(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	_, err = parser.Parse([]byte(""), "go")
	if err == nil {
		t.Error("Expected error for empty content")
	}
}

func TestQuery_Go(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	content := `package main

func add(a, b int) int {
	return a + b
}

func multiply(x, y int) int {
	return x * y
}`

	node, err := parser.Parse([]byte(content), "go")
	if err != nil {
		t.Fatalf("Failed to parse content: %v", err)
	}

	// Query for function declarations
	queryString := `(function_declaration name: (identifier) @func.name)`
	matches, err := parser.Query(node, queryString, "go", []byte(content))
	if err != nil {
		t.Fatalf("Failed to execute query: %v", err)
	}

	if len(matches) != 2 {
		t.Errorf("Expected 2 function matches, got %d", len(matches))
	}
}

func TestQuery_JavaScript(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	content := `function greet(name) {
	console.log("Hello, " + name);
}

const add = (a, b) => a + b;`

	node, err := parser.Parse([]byte(content), "javascript")
	if err != nil {
		t.Fatalf("Failed to parse content: %v", err)
	}

	// Query for function declarations
	queryString := `(function_declaration name: (identifier) @func.name)`
	matches, err := parser.Query(node, queryString, "javascript", []byte(content))
	if err != nil {
		t.Fatalf("Failed to execute query: %v", err)
	}

	if len(matches) != 1 {
		t.Errorf("Expected 1 function match, got %d", len(matches))
	}
}

func TestQuery_Python(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	content := `def greet(name):
    print(f"Hello, {name}")

def add(a, b):
    return a + b`

	node, err := parser.Parse([]byte(content), "python")
	if err != nil {
		t.Fatalf("Failed to parse content: %v", err)
	}

	// Query for function definitions
	queryString := `(function_definition name: (identifier) @func.name)`
	matches, err := parser.Query(node, queryString, "python", []byte(content))
	if err != nil {
		t.Fatalf("Failed to execute query: %v", err)
	}

	if len(matches) != 2 {
		t.Errorf("Expected 2 function matches, got %d", len(matches))
	}
}

func TestQuery_InvalidQuery(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	content := `package main

func main() {}`

	node, err := parser.Parse([]byte(content), "go")
	if err != nil {
		t.Fatalf("Failed to parse content: %v", err)
	}

	// Invalid query syntax
	_, err = parser.Query(node, "(invalid query", "go", []byte(content))
	if err == nil {
		t.Error("Expected error for invalid query")
	}
}

func TestQuery_NilNode(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	_, err = parser.Query(nil, "(function_declaration)", "go", nil)
	if err == nil {
		t.Error("Expected error for nil node")
	}
}

func TestQuery_EmptyQuery(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	content := `package main`
	node, err := parser.Parse([]byte(content), "go")
	if err != nil {
		t.Fatalf("Failed to parse content: %v", err)
	}

	_, err = parser.Query(node, "", "go", []byte(content))
	if err == nil {
		t.Error("Expected error for empty query")
	}
}

func TestQuery_UnsupportedLanguage(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	content := `package main`
	node, err := parser.Parse([]byte(content), "go")
	if err != nil {
		t.Fatalf("Failed to parse content: %v", err)
	}

	_, err = parser.Query(node, "(function_declaration)", "rust", []byte(content))
	if err == nil {
		t.Error("Expected error for unsupported language")
	}
}

// TestErrorByteRatio 验证错误占比阈值化判定的边界行为：
// HasError() 是全有/全无标志，errorByteRatio + 0.3 阈值把局部语法瑕疵
// （MISSING/小错误）与整文件无法解析区分开，避免多语言/新语法文件被整文件丢弃。
func TestErrorByteRatio(t *testing.T) {
	parser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create parser: %v", err)
	}

	// 合法大文件，用于稀释局部错误
	validBody := "function f() { return 1; }\n"
	bigValid := ""
	for i := 0; i < 60; i++ {
		bigValid += validBody
	}

	tests := []struct {
		name           string
		content        string
		expectParseErr bool
		ratioMin       float64
		ratioMax       float64
	}{
		{
			name:           "clean code has zero ratio",
			content:        "function f() { return 1; }",
			expectParseErr: false,
			ratioMin:       0, ratioMax: 0,
		},
		{
			// MISSING 表达式（let x = ;）触发 HasError 但占比远低于阈值：
			// 不应升级为整文件错误
			name:           "missing expression stays below threshold",
			content:        "let x = ;",
			expectParseErr: false,
			ratioMin:       0, ratioMax: errorRatioThreshold,
		},
		{
			// 大文件中的一处局部错误：占比极低，照常提取符号
			name:           "local error in large file stays below threshold",
			content:        bigValid + "let x = ;;\n",
			expectParseErr: false,
			ratioMin:       0, ratioMax: errorRatioThreshold,
		},
		{
			// 完全无法解析的内容：占比达到阈值，报错但仍返回 node 供诊断
			name:           "garbage exceeds threshold",
			content:        "((((( %%%$#@ !! ~~~ ((((( %%%$#@ !! ~~~ ",
			expectParseErr: true,
			ratioMin:       errorRatioThreshold, ratioMax: 1.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node, parseErr := parser.Parse([]byte(tt.content), "javascript")
			if (parseErr != nil) != tt.expectParseErr {
				t.Errorf("Parse error = %v, want error: %v", parseErr, tt.expectParseErr)
			}
			// 无论是否报错，节点都应返回（错误场景下供上层部分提取/诊断）
			if node == nil {
				t.Fatal("Parse returned nil node")
			}
			ratio := errorByteRatio(node, []byte(tt.content))
			if ratio < tt.ratioMin || ratio > tt.ratioMax {
				t.Errorf("errorByteRatio = %.4f, want [%v, %v]", ratio, tt.ratioMin, tt.ratioMax)
			}
		})
	}
}

// TestErrorByteRatio_EmptyContent 验证空内容防护：分母为 0 时返回 1.0
// （视为完全错误），避免除零 panic。
func TestErrorByteRatio_EmptyContent(t *testing.T) {
	if got := errorByteRatio(nil, nil); got != 1.0 {
		t.Errorf("errorByteRatio(nil, nil) = %v, want 1.0", got)
	}
}
