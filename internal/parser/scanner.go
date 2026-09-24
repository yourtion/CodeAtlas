package parser

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// FileInfo represents information about a file
type FileInfo struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	Language string `json:"language"`
	Size     int64  `json:"size"`
}

// ScannedFile represents a discovered file with metadata
type ScannedFile struct {
	Path     string // Relative path from root
	AbsPath  string // Absolute path
	Language string // Detected language
	Size     int64  // File size in bytes
}

// FileScanner scans directories for source files with ignore filter support
type FileScanner struct {
	rootPath  string
	filter    *IgnoreFilter
	maxSize   int64    // Maximum file size in bytes (0 = no limit)
	languages []string // Language filter (empty = all languages)
}

// NewFileScanner creates a new FileScanner
func NewFileScanner(rootPath string, filter *IgnoreFilter) *FileScanner {
	return &FileScanner{
		rootPath: rootPath,
		filter:   filter,
		maxSize:  1024 * 1024, // Default 1MB
	}
}

// SetMaxSize sets the maximum file size to scan
func (s *FileScanner) SetMaxSize(size int64) {
	s.maxSize = size
}

// SetLanguageFilter sets the language filter
func (s *FileScanner) SetLanguageFilter(languages []string) {
	s.languages = languages
}

// Scan walks the directory tree and returns all matching files
func (s *FileScanner) Scan() ([]ScannedFile, error) {
	var files []ScannedFile

	// Ensure root path exists
	if _, err := os.Stat(s.rootPath); err != nil {
		return nil, fmt.Errorf("root path does not exist: %w", err)
	}

	err := filepath.WalkDir(s.rootPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// Log but continue with other files
			fmt.Fprintf(os.Stderr, "Warning: error accessing %s: %v\n", path, err)
			return nil
		}

		// Get relative path for ignore filter
		relPath, err := filepath.Rel(s.rootPath, path)
		if err != nil {
			// Log but continue
			fmt.Fprintf(os.Stderr, "Warning: failed to get relative path for %s: %v\n", path, err)
			return nil
		}

		// Apply ignore filter at directory level for efficiency
		if d.IsDir() {
			if s.filter != nil && s.filter.ShouldIgnore(relPath, true) {
				return filepath.SkipDir
			}
			return nil
		}

		// Apply ignore filter for files
		if s.filter != nil && s.filter.ShouldIgnore(relPath, false) {
			return nil
		}

		// Skip binary files
		if isBinaryFile(path) {
			return nil
		}

		// Get file info for size check
		info, err := d.Info()
		if err != nil {
			return nil // Skip files we can't stat
		}

		// Skip files exceeding size limit
		if s.maxSize > 0 && info.Size() > s.maxSize {
			return nil
		}

		// Detect language
		language := determineLanguage(path)

		// Apply language filter if specified
		if len(s.languages) > 0 {
			matched := false
			for _, lang := range s.languages {
				if strings.EqualFold(language, lang) {
					matched = true
					break
				}
			}
			if !matched {
				return nil
			}
		}

		// Skip languages without a tree-sitter grammar (e.g. Markdown/JSON/YAML/CSS)。
		// 这些文件 scanner 能识别出语言名，但没有 grammar 无法解析，扫描阶段直接跳过，
		// 避免它们走到 worker 的 default 分支产生 "unsupported language" 噪音错误。
		// 当用户显式指定 --language 过滤时，仍尊重用户意图（即便该语言无 grammar）。
		if !IsSupportedLanguage(language) && len(s.languages) == 0 {
			return nil
		}

		// Create scanned file entry
		absPath, err := filepath.Abs(path)
		if err != nil {
			absPath = path
		}

		scannedFile := ScannedFile{
			Path:     relPath,
			AbsPath:  absPath,
			Language: language,
			Size:     info.Size(),
		}

		files = append(files, scannedFile)
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to scan directory: %w", err)
	}

	return files, nil
}

// ScanRepository scans a repository and returns file information
func ScanRepository(repoPath string) ([]FileInfo, error) {
	var files []FileInfo

	err := filepath.WalkDir(repoPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		// Skip directories
		if d.IsDir() {
			// Skip hidden directories and common build directories
			if strings.HasPrefix(d.Name(), ".") ||
				d.Name() == "node_modules" ||
				d.Name() == "vendor" ||
				d.Name() == "target" {
				return filepath.SkipDir
			}
			return nil
		}

		// Skip hidden files
		if strings.HasPrefix(d.Name(), ".") {
			return nil
		}

		// Skip binary files and large files
		if isBinaryFile(path) || isLargeFile(path) {
			return nil
		}

		// Read file content
		content, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("failed to read file %s: %w", path, err)
		}

		// Get relative path from repository root
		relPath, err := filepath.Rel(repoPath, path)
		if err != nil {
			return fmt.Errorf("failed to get relative path for %s: %w", path, err)
		}

		// Determine language based on file extension
		language := determineLanguage(path)

		// Create file info
		fileInfo := FileInfo{
			Path:     relPath,
			Content:  string(content),
			Language: language,
			Size:     int64(len(content)),
		}

		files = append(files, fileInfo)
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("failed to scan repository: %w", err)
	}

	return files, nil
}

// isBinaryFile checks if a file is binary
func isBinaryFile(path string) bool {
	// Common binary file extensions
	binaryExtensions := map[string]bool{
		".exe": true, ".dll": true, ".so": true, ".dylib": true,
		".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
		".pdf": true, ".zip": true, ".tar": true, ".gz": true,
		".mp3": true, ".mp4": true, ".avi": true, ".mov": true,
		".db": true, ".sqlite": true, ".ico": true, ".ttf": true,
		".woff": true, ".woff2": true, ".eot": true, ".otf": true,
	}

	ext := strings.ToLower(filepath.Ext(path))
	return binaryExtensions[ext]
}

// isLargeFile checks if a file is too large to process
func isLargeFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return true
	}

	// Skip files larger than 1MB
	return info.Size() > 1024*1024
}

// DetermineLanguage determines the programming language based on file extension (exported)
func DetermineLanguage(path string) string {
	return determineLanguage(path)
}

// determineLanguage determines the programming language based on file extension
func determineLanguage(path string) string {
	ext := strings.ToLower(filepath.Ext(path))

	languageMap := map[string]string{
		// Existing languages
		".go":  "Go",
		".js":  "JavaScript",
		".mjs": "JavaScript", // ES Module
		".cjs": "JavaScript", // CommonJS
		".ts":  "TypeScript",
		".mts": "TypeScript", // TS ES Module
		".cts": "TypeScript", // TS CommonJS
		".jsx": "JavaScript",
		".tsx": "TypeScript",
		".py":  "Python",

		// Mobile languages - Kotlin
		".kt":  "Kotlin",
		".kts": "Kotlin",

		// Mobile languages - Java
		".java": "Java",

		// Mobile languages - Swift
		".swift": "Swift",

		// Mobile languages - Objective-C
		".m": "Objective-C",

		// Mobile languages - C
		".c": "C",

		// Mobile languages - C++
		".cpp": "C++",
		".cc":  "C++",
		".cxx": "C++",
		".hpp": "C++",
		".hh":  "C++",
		".hxx": "C++",

		// Objective-C++
		".mm": "Objective-C++",

		// HarmonyOS ArkTS (.ets) - TypeScript superset
		".ets": "TypeScript",

		// Other languages
		".rs":   "Rust",
		".php":  "PHP",
		".rb":   "Ruby",
		".sql":  "SQL",
		".html": "HTML",
		".css":  "CSS",
		".scss": "SCSS",
		".sass": "Sass",
		".md":   "Markdown",
		".txt":  "Text",
		".json": "JSON",
		".xml":  "XML",
		".yaml": "YAML",
		".yml":  "YAML",
	}

	if lang, exists := languageMap[ext]; exists {
		// Special handling for .h extension - requires content analysis
		if ext == ".h" {
			return detectHeaderLanguage(path)
		}
		return lang
	}

	// Ambiguous .h extension requires content analysis
	if ext == ".h" {
		return detectHeaderLanguage(path)
	}

	return "Unknown"
}

// supportedLanguages 是 CodeAtlas 实际装配了 tree-sitter grammar 的语言集合。
// 必须与 parser_pool.go worker 的 switch、treesitter.go 的 Parse/Query switch 保持一致。
// scanner.DetermineLanguage 会为 .md/.json/.yaml/.css 等返回具体语言名（非 Unknown），
// 但这些语言没有 grammar，最终会在 worker 的 default 分支报 "unsupported language"。
// IsSupportedLanguage 提供统一的判定，让扫描阶段就能跳过这些文件，避免噪音错误。
var supportedLanguages = map[string]bool{
	"Go":             true,
	"JavaScript":     true,
	"TypeScript":     true,
	"Python":         true,
	"Kotlin":         true,
	"Java":           true,
	"Swift":          true,
	"Objective-C":    true,
	"Objective-C++":  true,
	"C":              true,
	"C++":            true,
}

// IsSupportedLanguage 判断某语言是否有对应的 tree-sitter grammar（即能否被解析）。
// 大小写不敏感：scanner 返回首字母大写形式（"TypeScript"），但容忍小写输入。
func IsSupportedLanguage(lang string) bool {
	return supportedLanguages[lang]
}

// detectHeaderLanguage distinguishes between C, C++, and Objective-C for .h files
func detectHeaderLanguage(path string) string {
	// Read a generous prefix for analysis. 4KB misses late-appearing language
	// markers in larger headers; 16KB covers virtually all real-world headers.
	content, err := readFileHeader(path, 16*1024)
	if err != nil {
		// Default to C on error
		return "C"
	}

	// Check for Objective-C indicators first (most specific)
	if containsObjCIndicators(content) {
		return "Objective-C"
	}

	// Check for C++ indicators
	if containsCppIndicators(content) {
		return "C++"
	}

	// Default to C
	return "C"
}

// readFileHeader reads the first n bytes of a file for content-based detection
func readFileHeader(path string, maxBytes int) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	// Read up to maxBytes
	buffer := make([]byte, maxBytes)
	n, err := file.Read(buffer)
	if err != nil && err.Error() != "EOF" {
		return "", err
	}

	return string(buffer[:n]), nil
}

// containsObjCIndicators checks for Objective-C specific syntax.
// 只保留强信号：@ 编译指令和框架 #import。裸类型名（NSString/NSArray/NSObject）
// 在 C++ 跨平台 SDK 的注释和字符串里极常见，会误判，故不作为头文件分类依据。
func containsObjCIndicators(content string) bool {
	// Objective-C specific keywords and patterns
	objcPatterns := []string{
		"@interface",
		"@implementation",
		"@protocol",
		"@property",
		"@synthesize",
		"@dynamic",
		"@class",
		"@selector",
		"@end",
		"#import <Foundation/",
		"#import <UIKit/",
		"#import <Cocoa/",
		"NS_ASSUME_NONNULL_BEGIN",
		"NS_ASSUME_NONNULL_END",
	}

	for _, pattern := range objcPatterns {
		if strings.Contains(content, pattern) {
			return true
		}
	}

	return false
}

// containsCppIndicators checks for C++ specific syntax.
// 收紧到 C++ 强信号：namespace/template/std::/access specifier 等。
// 移除了 "class "（C 注释里也常见）、"override"（普通英文词）、"virtual "（C++ 不唯一）等
// 弱/歧义指标，降低纯 C 头文件被误判为 C++ 的概率。
func containsCppIndicators(content string) bool {
	// C++ specific keywords and patterns
	cppPatterns := []string{
		"namespace ",
		"template<",
		"template <",
		"std::",
		"public:",
		"private:",
		"protected:",
		"nullptr",
		"constexpr",
		"#include <iostream>",
		"#include <string>",
		"#include <vector>",
		"#include <map>",
		"using namespace",
		"::operator",
		"operator<<",
		"operator>>",
	}

	for _, pattern := range cppPatterns {
		if strings.Contains(content, pattern) {
			return true
		}
	}

	return false
}
