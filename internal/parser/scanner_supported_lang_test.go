package parser

import (
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestIsSupportedLanguage 验证 IsSupportedLanguage 与实际装配的 grammar 集合一致。
// 有 grammar 的语言应返回 true；无 grammar 的标记/数据/样式语言及 Unknown 应返回 false。
func TestIsSupportedLanguage(t *testing.T) {
	cases := []struct {
		lang string
		want bool
	}{
		// 有 grammar 的语言（与 worker switch 一致）
		{"Go", true},
		{"JavaScript", true},
		{"TypeScript", true},
		{"Python", true},
		{"Kotlin", true},
		{"Java", true},
		{"Swift", true},
		{"Objective-C", true},
		{"Objective-C++", true},
		{"C", true},
		{"C++", true},

		// scanner 能识别但无 grammar 的语言（会走 default 分支报错）
		{"Markdown", false},
		{"JSON", false},
		{"YAML", false},
		{"CSS", false},
		{"HTML", false},
		{"SCSS", false},
		{"Text", false},
		{"XML", false},
		{"Rust", false},
		{"Ruby", false},

		// Unknown 及空串
		{"Unknown", false},
		{"", false},
	}

	for _, c := range cases {
		t.Run(c.lang, func(t *testing.T) {
			got := IsSupportedLanguage(c.lang)
			if got != c.want {
				t.Errorf("IsSupportedLanguage(%q) = %v, want %v", c.lang, got, c.want)
			}
		})
	}
}

// TestScan_SkipsUnsupportedLanguages 验证扫描目录时无 grammar 的文件被跳过。
// 在临时目录放一个 .ts（支持）+ 一个 .md（不支持）+ 一个 .json（不支持），
// 断言扫描结果只含 .ts。
func TestScan_SkipsUnsupportedLanguages(t *testing.T) {
	tmpDir := t.TempDir()

	files := map[string]string{
		"app.ts":     "function f() {}",
		"README.md":  "# readme",
		"conf.json":  `{"k":1}`,
		"style.css":  "body {}",
		"go.mod":     "", // .mod 不在 languageMap → Unknown，本就应跳过
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(tmpDir, name), []byte(content), 0644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	filter, err := NewIgnoreFilter(nil, nil)
	if err != nil {
		t.Fatalf("NewIgnoreFilter: %v", err)
	}
	scanner := NewFileScanner(tmpDir, filter)
	scanned, err := scanner.Scan()
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}

	var paths []string
	for _, f := range scanned {
		paths = append(paths, f.Path)
	}
	sort.Strings(paths)

	// 只有 app.ts 应被扫描到
	if len(paths) != 1 || paths[0] != "app.ts" {
		t.Errorf("扫描结果应只含 app.ts，实际: %v", paths)
	}
}

// TestDetermineLanguage_ModernJSVariants 验证现代 JS/TS 扩展名不被误判为 Unknown：
// .mjs/.cjs（ESM/CommonJS 变体）与 .mts/.cts（TS 变体）此前不在 languageMap，
// 会被 IsSupportedLanguage 过滤而静默跳过不索引。
func TestDetermineLanguage_ModernJSVariants(t *testing.T) {
	cases := []struct {
		ext  string
		want string
	}{
		{".mjs", "JavaScript"},
		{".cjs", "JavaScript"},
		{".mts", "TypeScript"},
		{".cts", "TypeScript"},
		{".js", "JavaScript"},
		{".ts", "TypeScript"},
		{".tsx", "TypeScript"},
		{".jsx", "JavaScript"},
	}
	for _, c := range cases {
		t.Run(c.ext, func(t *testing.T) {
			got := DetermineLanguage("src/file" + c.ext)
			if got != c.want {
				t.Errorf("DetermineLanguage(*%s) = %q, want %q", c.ext, got, c.want)
			}
			if !IsSupportedLanguage(got) {
				t.Errorf("DetermineLanguage(*%s) = %q 应为受支持语言", c.ext, got)
			}
		})
	}
}
