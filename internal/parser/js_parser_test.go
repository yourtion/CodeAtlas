package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestJSParser_Parse(t *testing.T) {
	// Initialize Tree-sitter parser
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	tests := []struct {
		name          string
		code          string
		language      string
		wantSymbols   int
		wantFunctions int
		wantClasses   int
		wantError     bool
	}{
		{
			name: "simple function",
			code: `function hello() {
	return "hello";
}`,
			language:      "javascript",
			wantSymbols:   2, // module + function
			wantFunctions: 1,
			wantClasses:   0,
			wantError:     false,
		},
		{
			name: "arrow function",
			code: `const add = (a, b) => {
	return a + b;
};`,
			language:      "javascript",
			wantSymbols:   2, // module + arrow function
			wantFunctions: 1,
			wantClasses:   0,
			wantError:     false,
		},
		{
			name: "class definition",
			code: `class Person {
	constructor(name) {
		this.name = name;
	}
	
	getName() {
		return this.name;
	}
}`,
			language:      "javascript",
			wantSymbols:   2, // module + class
			wantFunctions: 0,
			wantClasses:   1,
			wantError:     false,
		},
		{
			name: "async function",
			code: `async function fetchData() {
	const response = await fetch('/api/data');
	return response.json();
}`,
			language:      "javascript",
			wantSymbols:   2, // module + async function
			wantFunctions: 1,
			wantClasses:   0,
			wantError:     false,
		},
		{
			name: "syntax error",
			code: `function broken( {
	return
}`,
			language:    "javascript",
			wantSymbols: 1, // Still extracts module even with syntax errors
			wantError:   true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create temporary file
			tmpDir := t.TempDir()
			ext := ".js"
			if tt.language == "typescript" {
				ext = ".ts"
			}
			tmpFile := filepath.Join(tmpDir, "test"+ext)
			if err := os.WriteFile(tmpFile, []byte(tt.code), 0644); err != nil {
				t.Fatalf("Failed to write test file: %v", err)
			}

			scannedFile := ScannedFile{
				Path:     "test" + ext,
				AbsPath:  tmpFile,
				Language: tt.language,
				Size:     int64(len(tt.code)),
			}

			parsedFile, err := jsParser.Parse(scannedFile)

			if tt.wantError {
				if err == nil {
					t.Errorf("Expected error but got none")
				}
				// Even with errors, we should get partial results
				if parsedFile == nil {
					t.Errorf("Expected partial results even with error")
				}
			} else {
				if err != nil {
					t.Errorf("Unexpected error: %v", err)
				}
			}

			if parsedFile == nil {
				return
			}

			if len(parsedFile.Symbols) != tt.wantSymbols {
				t.Errorf("Expected %d symbols, got %d", tt.wantSymbols, len(parsedFile.Symbols))
				for i, sym := range parsedFile.Symbols {
					t.Logf("Symbol %d: name=%s, kind=%s", i, sym.Name, sym.Kind)
				}
			}

			// Count specific symbol types
			funcCount := 0
			classCount := 0
			for _, sym := range parsedFile.Symbols {
				if sym.Kind == "function" || sym.Kind == "async_function" || sym.Kind == "arrow_function" || sym.Kind == "async_arrow_function" {
					funcCount++
				}
				if sym.Kind == "class" {
					classCount++
				}
			}

			if funcCount != tt.wantFunctions {
				t.Errorf("Expected %d functions, got %d", tt.wantFunctions, funcCount)
			}

			if classCount != tt.wantClasses {
				t.Errorf("Expected %d classes, got %d", tt.wantClasses, classCount)
			}
		})
	}
}

func TestJSParser_ExtractFunctions(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `/**
 * Returns a greeting message
 */
function hello(name) {
	return "Hello, " + name;
}

/**
 * Adds two numbers
 */
function add(a, b) {
	return a + b;
}

// Function expression
const multiply = function(a, b) {
	return a * b;
};
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Should have 3 functions
	funcCount := 0
	var helloFunc, addFunc, multiplyFunc *ParsedSymbol

	for i := range parsedFile.Symbols {
		sym := &parsedFile.Symbols[i]
		if sym.Kind == "function" {
			funcCount++
			if sym.Name == "hello" {
				helloFunc = sym
			} else if sym.Name == "add" {
				addFunc = sym
			} else if sym.Name == "multiply" {
				multiplyFunc = sym
			}
		}
	}

	if funcCount != 3 {
		t.Errorf("Expected 3 functions, got %d", funcCount)
	}

	// Check hello function
	if helloFunc == nil {
		t.Fatal("hello function not found")
	}
	if helloFunc.Name != "hello" {
		t.Errorf("Expected function name 'hello', got '%s'", helloFunc.Name)
	}
	if helloFunc.Docstring == "" {
		t.Errorf("Expected docstring for hello function")
	}

	// Check add function
	if addFunc == nil {
		t.Fatal("add function not found")
	}
	if addFunc.Name != "add" {
		t.Errorf("Expected function name 'add', got '%s'", addFunc.Name)
	}

	// Check multiply function
	if multiplyFunc == nil {
		t.Fatal("multiply function not found")
	}
	if multiplyFunc.Name != "multiply" {
		t.Errorf("Expected function name 'multiply', got '%s'", multiplyFunc.Name)
	}
}

func TestJSParser_ExtractArrowFunctions(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `/**
 * Arrow function with block body
 */
const add = (a, b) => {
	return a + b;
};

// Arrow function with expression body
const multiply = (a, b) => a * b;

// Async arrow function
const fetchData = async () => {
	const response = await fetch('/api/data');
	return response.json();
};
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Count arrow functions
	arrowCount := 0
	asyncArrowCount := 0
	var addFunc, multiplyFunc, fetchDataFunc *ParsedSymbol

	for i := range parsedFile.Symbols {
		sym := &parsedFile.Symbols[i]
		if sym.Kind == "arrow_function" {
			arrowCount++
			if sym.Name == "add" {
				addFunc = sym
			} else if sym.Name == "multiply" {
				multiplyFunc = sym
			}
		} else if sym.Kind == "async_arrow_function" {
			asyncArrowCount++
			if sym.Name == "fetchData" {
				fetchDataFunc = sym
			}
		}
	}

	if arrowCount != 2 {
		t.Errorf("Expected 2 arrow functions, got %d", arrowCount)
	}

	if asyncArrowCount != 1 {
		t.Errorf("Expected 1 async arrow function, got %d", asyncArrowCount)
	}

	// Check add function
	if addFunc == nil {
		t.Fatal("add arrow function not found")
	}
	if addFunc.Docstring == "" {
		t.Errorf("Expected docstring for add function")
	}

	// Check multiply function
	if multiplyFunc == nil {
		t.Fatal("multiply arrow function not found")
	}

	// Check fetchData function
	if fetchDataFunc == nil {
		t.Fatal("fetchData async arrow function not found")
	}
}

func TestJSParser_ExtractClasses(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `/**
 * Represents a person
 */
class Person {
	constructor(name, age) {
		this.name = name;
		this.age = age;
	}

	/**
	 * Gets the person's name
	 */
	getName() {
		return this.name;
	}

	/**
	 * Sets the person's name
	 */
	setName(name) {
		this.name = name;
	}

	static create(name, age) {
		return new Person(name, age);
	}
}
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Find the class
	var personClass *ParsedSymbol
	for i := range parsedFile.Symbols {
		sym := &parsedFile.Symbols[i]
		if sym.Kind == "class" && sym.Name == "Person" {
			personClass = sym
			break
		}
	}

	if personClass == nil {
		t.Fatal("Person class not found")
	}

	if personClass.Name != "Person" {
		t.Errorf("Expected class name 'Person', got '%s'", personClass.Name)
	}

	if personClass.Docstring == "" {
		t.Errorf("Expected docstring for Person class")
	}

	// Check methods (constructor, getName, setName, create)
	if len(personClass.Children) < 3 {
		t.Errorf("Expected at least 3 methods, got %d", len(personClass.Children))
	}

	// Count method types
	methodCount := 0
	staticMethodCount := 0
	for _, child := range personClass.Children {
		if child.Kind == "method" {
			methodCount++
		} else if child.Kind == "static_method" {
			staticMethodCount++
		}
	}

	if methodCount < 2 {
		t.Errorf("Expected at least 2 regular methods, got %d", methodCount)
	}

	if staticMethodCount != 1 {
		t.Errorf("Expected 1 static method, got %d", staticMethodCount)
	}
}

func TestJSParser_ExtractES6Imports(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `import React from 'react';
import { useState, useEffect } from 'react';
import * as utils from './utils';
import './styles.css';

function App() {
	return <div>Hello</div>;
}
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Check imports
	if len(parsedFile.Dependencies) != 4 {
		t.Errorf("Expected 4 imports, got %d", len(parsedFile.Dependencies))
	}

	expectedImports := map[string]bool{
		"react":        false,
		"./utils":      false,
		"./styles.css": false,
	}

	for _, dep := range parsedFile.Dependencies {
		if dep.Type != "import" {
			t.Errorf("Expected dependency type 'import', got '%s'", dep.Type)
		}
		if _, exists := expectedImports[dep.Target]; exists {
			expectedImports[dep.Target] = true
		}
	}

	for importPath, found := range expectedImports {
		if !found {
			t.Errorf("Import '%s' not found", importPath)
		}
	}
}

func TestJSParser_ExtractCommonJSRequire(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `const express = require('express');
const path = require('path');
const { readFile } = require('fs');

const app = express();
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Check requires
	if len(parsedFile.Dependencies) != 3 {
		t.Errorf("Expected 3 requires, got %d", len(parsedFile.Dependencies))
	}

	expectedRequires := map[string]bool{
		"express": false,
		"path":    false,
		"fs":      false,
	}

	for _, dep := range parsedFile.Dependencies {
		if dep.Type != "import" {
			t.Errorf("Expected dependency type 'import', got '%s'", dep.Type)
		}
		if _, exists := expectedRequires[dep.Target]; exists {
			expectedRequires[dep.Target] = true
		}
	}

	for requirePath, found := range expectedRequires {
		if !found {
			t.Errorf("Require '%s' not found", requirePath)
		}
	}
}

func TestJSParser_TypeScriptAnnotations(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `interface User {
	name: string;
	age: number;
}

function greet(user: User): string {
	return "Hello, " + user.name;
}

const add = (a: number, b: number): number => {
	return a + b;
};

class Person {
	private name: string;
	
	constructor(name: string) {
		this.name = name;
	}
	
	getName(): string {
		return this.name;
	}
}
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.ts")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.ts",
		AbsPath:  tmpFile,
		Language: "typescript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Should have function, arrow function, and class
	funcCount := 0
	arrowCount := 0
	classCount := 0

	for _, sym := range parsedFile.Symbols {
		if sym.Kind == "function" {
			funcCount++
		} else if sym.Kind == "arrow_function" {
			arrowCount++
		} else if sym.Kind == "class" {
			classCount++
		}
	}

	if funcCount != 1 {
		t.Errorf("Expected 1 function, got %d", funcCount)
	}

	if arrowCount != 1 {
		t.Errorf("Expected 1 arrow function, got %d", arrowCount)
	}

	if classCount != 1 {
		t.Errorf("Expected 1 class, got %d", classCount)
	}
}

func TestJSParser_AsyncFunctions(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `async function fetchUser(id) {
	const response = await fetch('/api/users/' + id);
	return response.json();
}

const getData = async () => {
	const data = await fetchUser(1);
	return data;
};

class API {
	async getUsers() {
		const response = await fetch('/api/users');
		return response.json();
	}
}
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Count async functions
	asyncFuncCount := 0
	asyncArrowCount := 0
	asyncMethodCount := 0

	for _, sym := range parsedFile.Symbols {
		if sym.Kind == "async_function" {
			asyncFuncCount++
		} else if sym.Kind == "async_arrow_function" {
			asyncArrowCount++
		} else if sym.Kind == "class" {
			for _, child := range sym.Children {
				if child.Kind == "async_method" {
					asyncMethodCount++
				}
			}
		}
	}

	if asyncFuncCount != 1 {
		t.Errorf("Expected 1 async function, got %d", asyncFuncCount)
	}

	if asyncArrowCount != 1 {
		t.Errorf("Expected 1 async arrow function, got %d", asyncArrowCount)
	}

	if asyncMethodCount != 1 {
		t.Errorf("Expected 1 async method, got %d", asyncMethodCount)
	}
}

func TestJSParser_ClassInheritance(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `class Animal {
	constructor(name) {
		this.name = name;
	}
	
	speak() {
		console.log(this.name + ' makes a sound');
	}
}

class Dog extends Animal {
	constructor(name, breed) {
		super(name);
		this.breed = breed;
	}
	
	speak() {
		console.log(this.name + ' barks');
	}
}
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Should have 2 classes
	classCount := 0
	var dogClass *ParsedSymbol

	for i := range parsedFile.Symbols {
		sym := &parsedFile.Symbols[i]
		if sym.Kind == "class" {
			classCount++
			if sym.Name == "Dog" {
				dogClass = sym
			}
		}
	}

	if classCount != 2 {
		t.Errorf("Expected 2 classes, got %d", classCount)
	}

	// Check Dog class extends Animal
	if dogClass == nil {
		t.Fatal("Dog class not found")
	}

	// Check for extends dependency
	extendsFound := false
	for _, dep := range parsedFile.Dependencies {
		if dep.Type == "extends" && dep.Source == "Dog" && dep.Target == "Animal" {
			extendsFound = true
			break
		}
	}

	if !extendsFound {
		t.Errorf("Expected extends dependency from Dog to Animal")
	}
}

func TestJSParser_ErrorHandling(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	tests := []struct {
		name    string
		code    string
		wantErr bool
	}{
		{
			// 缺右括号：tree-sitter 恢复成功，ERROR 占比低，阈值化后不报 error。
			name: "missing closing brace",
			code: `function broken() {
	return "test"
`,
			wantErr: false,
		},
		{
			name: "invalid syntax",
			code: `function ( {
}`,
			wantErr: true,
		},
		{
			name: "incomplete class",
			code: `class Person {
	constructor(name) {
		this.name = name
`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tmpDir := t.TempDir()
			tmpFile := filepath.Join(tmpDir, "test.js")
			if err := os.WriteFile(tmpFile, []byte(tt.code), 0644); err != nil {
				t.Fatalf("Failed to write test file: %v", err)
			}

			scannedFile := ScannedFile{
				Path:     "test.js",
				AbsPath:  tmpFile,
				Language: "javascript",
				Size:     int64(len(tt.code)),
			}

			parsedFile, err := jsParser.Parse(scannedFile)

			if tt.wantErr && err == nil {
				t.Errorf("Expected error but got none")
			}

			// Even with errors, we should get partial results
			if parsedFile == nil {
				t.Errorf("Expected partial results even with error")
			}
		})
	}
}

func TestJSParser_ExtractCallRelationships(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `function helper() {
	return "helper";
}

function caller() {
	const result = helper();
	console.log(result);
}

class Service {
	process() {
		this.validate();
		helper();
	}
	
	validate() {
		return true;
	}
}

const arrowCaller = () => {
	helper();
	console.log("done");
};
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Check for call dependencies
	callDeps := []ParsedDependency{}
	for _, dep := range parsedFile.Dependencies {
		if dep.Type == "call" {
			callDeps = append(callDeps, dep)
		}
	}

	if len(callDeps) == 0 {
		t.Error("Expected call dependencies but found none")
	}

	// Check for specific call relationships
	foundCalls := make(map[string]map[string]bool)
	for _, dep := range callDeps {
		if dep.Type == "call" {
			if foundCalls[dep.Source] == nil {
				foundCalls[dep.Source] = make(map[string]bool)
			}
			foundCalls[dep.Source][dep.Target] = true
		}
	}

	// Verify some expected calls exist
	expectedCallers := []string{"caller", "process", "arrowCaller"}
	for _, caller := range expectedCallers {
		if foundCalls[caller] == nil {
			t.Errorf("No calls found from %s", caller)
		}
	}
}

// TestJSParser_ExtractNewExpressionCalls 验证 new 表达式（构造调用）被提取为 call 边。
// 历史上 extractCallRelationships 的 query 只匹配 call_expression，完全漏掉 new Foo()，
// 导致项目内类构造调用（如 new ServiceError()）无法建立到 class 符号的关联。
func TestJSParser_ExtractNewExpressionCalls(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `class ServiceError extends Error {
		constructor(msg) {
			super(msg);
		}
	}

	class Factory {
		create() {
			return new ServiceError("boom");
		}
	}

	function build() {
		const f = new Factory();
		return f.create();
	}
	`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.ts")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.ts",
		AbsPath:  tmpFile,
		Language: "TypeScript", // 模拟真实数据流（scanner 返回首字母大写）
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// 收集所有 call 依赖的 target
	targets := make(map[string]bool)
	for _, dep := range parsedFile.Dependencies {
		if dep.Type == "call" {
			targets[dep.Target] = true
		}
	}

	// new ServiceError() → target "ServiceError"
	// new Factory() → target "Factory"
	// super(msg) → target "super"（构造器内的 super 调用）
	for _, want := range []string{"ServiceError", "Factory"} {
		if !targets[want] {
			t.Errorf("期望 new 表达式产生 call target %q，未找到。所有 target: %v", want, targets)
		}
	}
}

// TestJSParser_ExtractNewExpressionMemberCall 验证 new obj.Foo() 这种带 receiver 的
// 构造调用也被提取（target 为 "obj.Foo"，消解时取末段 Foo）。
func TestJSParser_ExtractNewExpressionMemberCall(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `const mod = { Impl: class {} };
function make() {
	return new mod.Impl();
}
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.ts")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.ts",
		AbsPath:  tmpFile,
		Language: "TypeScript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	found := false
	for _, dep := range parsedFile.Dependencies {
		if dep.Type == "call" && strings.Contains(dep.Target, "Impl") {
			found = true
			break
		}
	}
	if !found {
		t.Error("期望 new mod.Impl() 产生含 'Impl' 的 call target，未找到")
	}
}

func TestJSParser_ComplexExample(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `import React, { useState } from 'react';
import './App.css';

/**
 * Main application component
 */
class App extends React.Component {
	constructor(props) {
		super(props);
		this.state = { count: 0 };
	}

	/**
	 * Increments the counter
	 */
	increment() {
		this.setState({ count: this.state.count + 1 });
	}

	render() {
		return <div>{this.state.count}</div>;
	}
}

/**
 * Counter hook component
 */
const Counter = () => {
	const [count, setCount] = useState(0);
	
	const increment = () => {
		setCount(count + 1);
	};
	
	return <button onClick={increment}>{count}</button>;
};

/**
 * Fetches user data
 */
async function fetchUser(id) {
	const response = await fetch('/api/users/' + id);
	return response.json();
}

export { App, Counter, fetchUser };
`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "test.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "test.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	// Count symbol types
	counts := make(map[string]int)
	for _, sym := range parsedFile.Symbols {
		counts[sym.Kind]++
	}

	// Expected: 1 class, arrow functions (Counter and increment inside), 1 async function (fetchUser), 1 export
	if counts["class"] != 1 {
		t.Errorf("Expected 1 class, got %d", counts["class"])
	}

	// We extract both Counter and the nested increment arrow function
	if counts["arrow_function"] < 1 {
		t.Errorf("Expected at least 1 arrow function, got %d", counts["arrow_function"])
	}

	if counts["async_function"] != 1 {
		t.Errorf("Expected 1 async function, got %d", counts["async_function"])
	}

	// Check imports
	if len(parsedFile.Dependencies) < 2 {
		t.Errorf("Expected at least 2 imports, got %d", len(parsedFile.Dependencies))
	}

	// Verify class has methods
	var appClass *ParsedSymbol
	for i := range parsedFile.Symbols {
		sym := &parsedFile.Symbols[i]
		if sym.Kind == "class" && sym.Name == "App" {
			appClass = sym
			break
		}
	}

	if appClass == nil {
		t.Fatal("App class not found")
	}

	if len(appClass.Children) < 2 {
		t.Errorf("Expected at least 2 methods in App class, got %d", len(appClass.Children))
	}

	// Check for extends dependency (App extends React.Component)
	extendsFound := false
	for _, dep := range parsedFile.Dependencies {
		if dep.Type == "extends" && dep.Source == "App" && strings.Contains(dep.Target, "React") {
			extendsFound = true
			break
		}
	}

	if !extendsFound {
		t.Errorf("Expected extends dependency from App to React.Component")
	}
}

// TestJSParser_RequirePredicateFiltersNonRequireCalls 验证 CommonJS require 检测的
// #eq? 谓词真正生效：带字符串参数的普通调用（如 emit("click")）不得被误判为 require 依赖。
// 回归背景：Query 未调用 FilterPredicates 时，任何 ident("string") 调用都会被当成
// require，把字符串参数当作 import 写入依赖图。
func TestJSParser_RequirePredicateFiltersNonRequireCalls(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `const path = require('path');

function setup(bus) {
	bus.emit("click");
	translate("greeting.key");
	resolve("./local");
}`
	// 注意：resolve("./local") 是普通调用而非 require，其参数不应出现在依赖里。

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "predicate.js")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	scannedFile := ScannedFile{
		Path:     "predicate.js",
		AbsPath:  tmpFile,
		Language: "javascript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	var imports []ParsedDependency
	for _, dep := range parsedFile.Dependencies {
		if dep.Type == "import" {
			imports = append(imports, dep)
		}
	}

	if len(imports) != 1 {
		t.Errorf("Expected exactly 1 import dependency (require('path')), got %d: %+v",
			len(imports), imports)
		return
	}

	if imports[0].Target != "path" {
		t.Errorf("Expected import target 'path', got '%s'", imports[0].Target)
	}
}

// TestJSParser_TSXFileUsesTSXGrammar 验证 .tsx 文件路由到 TSX grammar：
// JSX 语法（<div>...</div>）仅 tsx grammar 支持，用 typescript grammar 解析会
// 产生大量 ERROR 节点导致解析失败或符号提取质量差。
func TestJSParser_TSXFileUsesTSXGrammar(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}

	jsParser := NewJSParser(tsParser)

	code := `import React from 'react';

interface GreetingProps {
	name: string;
}

export function Greeting({ name }: GreetingProps) {
	return <div className="greeting">Hello, {name}!</div>;
}

export default function App() {
	return <Greeting name="world" />;
}`

	tmpDir := t.TempDir()
	tmpFile := filepath.Join(tmpDir, "app.tsx")
	if err := os.WriteFile(tmpFile, []byte(code), 0644); err != nil {
		t.Fatalf("Failed to write test file: %v", err)
	}

	// scanner 对 .tsx 返回 "TypeScript"（与 .ts 相同），解析器需结合扩展名区分
	scannedFile := ScannedFile{
		Path:     "src/app.tsx",
		AbsPath:  tmpFile,
		Language: "TypeScript",
		Size:     int64(len(code)),
	}

	parsedFile, err := jsParser.Parse(scannedFile)
	if err != nil {
		t.Fatalf("Parse failed (tsx grammar routing broken?): %v", err)
	}

	if parsedFile.Language != "tsx" {
		t.Errorf("Expected parsed language 'tsx', got '%s'", parsedFile.Language)
	}

	// JSX 组件应被提取为函数符号
	found := map[string]bool{}
	for _, sym := range parsedFile.Symbols {
		found[sym.Name] = true
	}
	for _, expected := range []string{"Greeting", "App"} {
		if !found[expected] {
			t.Errorf("Component %q not found in symbols (got: %v)", expected, symbolNames(parsedFile))
		}
	}
}

func symbolNames(f *ParsedFile) []string {
	names := make([]string, 0, len(f.Symbols))
	for _, sym := range f.Symbols {
		names = append(names, sym.Name)
	}
	return names
}

// TestJSParser_ModernJSFileVariants 验证 .mjs/.cjs/.mts/.cts 文件能端到端解析：
// 这些扩展名此前不在 scanner 的 languageMap，会被静默跳过不索引。
func TestJSParser_ModernJSFileVariants(t *testing.T) {
	tsParser, err := NewTreeSitterParser()
	if err != nil {
		t.Fatalf("Failed to create Tree-sitter parser: %v", err)
	}
	jsParser := NewJSParser(tsParser)

	tsContent := `export interface Config {
	debug: boolean;
}

export function loadConfig(): Config {
	return { debug: false };
}`
	jsContent := `import path from 'path';

export default function resolve(base) {
	return path.resolve(base);
}`

	cases := []struct {
		ext         string
		language    string // scanner 返回的语言标记
		content     string
		wantSymbol  string
		wantKind    string
	}{
		{".mts", "TypeScript", tsContent, "loadConfig", "function"},
		{".cts", "TypeScript", tsContent, "loadConfig", "function"},
		{".mjs", "JavaScript", jsContent, "resolve", "function"},
		{".cjs", "JavaScript", jsContent, "resolve", "function"},
	}

	for _, c := range cases {
		t.Run(c.ext, func(t *testing.T) {
			tmpDir := t.TempDir()
			tmpFile := filepath.Join(tmpDir, "file"+c.ext)
			if err := os.WriteFile(tmpFile, []byte(c.content), 0644); err != nil {
				t.Fatalf("write test file: %v", err)
			}
			scannedFile := ScannedFile{
				Path:     "src/file" + c.ext,
				AbsPath:  tmpFile,
				Language: c.language,
				Size:     int64(len(c.content)),
			}
			parsedFile, err := jsParser.Parse(scannedFile)
			if err != nil {
				t.Fatalf("Parse failed: %v", err)
			}
			for _, sym := range parsedFile.Symbols {
				if sym.Name == c.wantSymbol && sym.Kind == c.wantKind {
					return
				}
			}
			t.Errorf("symbol %s (%s) not found in %s file (got: %v)",
				c.wantSymbol, c.wantKind, c.ext, symbolNames(parsedFile))
		})
	}
}
