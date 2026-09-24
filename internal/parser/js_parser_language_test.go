package parser

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestJSParser_RealLanguageFlow_FromScanner 复现 Bug 1：
// scanner.DetermineLanguage 对 .ts 文件返回 "TypeScript"（首字母大写），
// 但 js_parser.detectLanguage / treesitter.GetLanguage 只匹配小写 "typescript"，
// 导致 .ts 文件被错误地用 JavaScript grammar 解析，TypeScript 类型层（interface/
// type alias/enum）全部丢失。本测试模拟真实数据流（经 DetermineLanguage 产生语言），
// 而非硬编码小写 "typescript"，从而覆盖现有测试遗漏的路径。
func TestJSParser_RealLanguageFlow_FromScanner(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}
	jsParser := NewJSParser(tsParser)

	// 含 TS 类型层结构的代码：interface + type alias + enum + 带类型标注的函数
	code := `interface User {
	name: string;
	age: number;
}

type Status = "active" | "inactive";

enum Color {
	Red,
	Green,
	Blue,
}

function greet(user: User): string {
	return "Hello, " + user.name;
}
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "user.ts")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	// 关键：模拟真实数据流——语言标记来自 scanner.DetermineLanguage，而非硬编码。
	// 修复前 DetermineLanguage("user.ts") 返回 "TypeScript"（大写），会触发 bug。
	lang := DetermineLanguage(tmpFile)
	t.Logf("DetermineLanguage(%q) = %q", tmpFile, lang)

	scannedFile := ScannedFile{
		Path:     "user.ts",
		AbsPath:  tmpFile,
		Language: lang,
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// 断言 1：ParsedFile.Language 必须是 typescript（小写），不能退化成 javascript
	if parsedFile.Language != "typescript" {
		t.Errorf("language mismatch: got %q, want %q (TypeScript 文件不应退化为 javascript)",
			parsedFile.Language, "typescript")
	}

	// 断言 2：符号里应该能提取到 interface（TS 类型层的核心）
	// 修复前用 JS grammar 解析，interface_declaration 节点不存在，会漏掉。
	kinds := make(map[string]int)
	for _, sym := range parsedFile.Symbols {
		kinds[sym.Kind]++
	}
	if kinds["interface"] == 0 {
		t.Errorf("未提取到 interface 符号（TS 类型层丢失）。提取到的 kind: %v", kinds)
	}

	// 断言 3：不应该出现裸关键字作为符号名（JS grammar 误解析 TS 的典型症状）
	badNames := map[string]bool{"readonly": true, "export": true, "public": true, "private": true}
	for _, sym := range parsedFile.Symbols {
		if badNames[sym.Name] {
			t.Errorf("出现裸关键字作为符号名 %q（说明用了错误的 grammar）", sym.Name)
		}
	}
}

// TestTreeSitterParser_GetLanguage_CaseInsensitive 覆盖 treesitter.go 的大小写问题：
// scanner 返回 "TypeScript"/"Python"/"Go" 等首字母大写形式，GetLanguage 必须能识别。
func TestTreeSitterParser_GetLanguage_CaseInsensitive(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}
	// scanner 产生的语言标记（首字母大写）和常见小写/缩写形式都应能解析
	cases := []struct {
		lang     string
		wantFail bool
	}{
		{"TypeScript", false}, // scanner 对 .ts 的真实输出
		{"JavaScript", false}, // scanner 对 .js 的真实输出
		{"Python", false},
		{"Go", false},
		{"typescript", false}, // 小写也兼容
		{"javascript", false},
		{"Markdown", true},  // 无 grammar，应报错
		{"JSON", true},      // 无 grammar，应报错
		{"unknown", true},
	}

	var langs []string
	for _, c := range cases {
		langs = append(langs, c.lang)
	}
	// 确保非失败用例先测，便于观察
	sort.Slice(cases, func(i, j int) bool {
		if cases[i].wantFail != cases[j].wantFail {
			return !cases[i].wantFail
		}
		return cases[i].lang < cases[j].lang
	})

	for _, c := range cases {
		t.Run(c.lang, func(t *testing.T) {
			_, err := tsParser.Parse([]byte("var x = 1;"), c.lang)
			if c.wantFail && err == nil {
				t.Errorf("lang=%q: 期望报错但解析成功", c.lang)
			}
			if !c.wantFail && err != nil {
				t.Errorf("lang=%q: 期望成功但报错: %v", c.lang, err)
			}
		})
	}
}
