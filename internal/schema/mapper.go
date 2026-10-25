package schema

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/yourtionguo/CodeAtlas/internal/parser"
	"github.com/yourtionguo/CodeAtlas/internal/utils"
)

// SchemaMapper transforms parsed files into the unified schema format
type SchemaMapper struct {
	// 旧字段（向后兼容 MapToSchema 单文件场景）
	symbolIDMap map[string]string
	// Map to track external symbols (module name -> Symbol)
	externalSymbols map[string]*Symbol

	// 新字段：两遍扫描
	// 候选集：符号名 → 该名字的所有候选（累积，不覆盖）
	symbolCandidates map[string][]symbolCandidate
	symbolFilePaths  map[string]string
	// import 关系：fileID → 该文件 import 过的模块/文件路径集合
	fileImports map[string]map[string]bool
	// 累积的待解析依赖（第一遍收集，第二遍解析）
	pendingDeps []pendingDependency
	// fileID → 语言，用于跨语言同名符号消歧（同语言优先于跨语言）
	fileLang map[string]string
	// fileID → 文件级符号 ID（该文件的第一个符号，或为无符号文件创建的虚拟
	// module 符号）。C/ObjC/Swift 的 import 依赖没有具体源符号（Source 为空），
	// 回退挂到文件级符号——edges.source_id 是 UUID NOT NULL，空值会写入失败。
	fileSymbols map[string]string
	// 日志函数（消歧告警用），nil 则不记日志
	warnLog func(format string, args ...interface{})
}

type symbolCandidate struct {
	SymbolID string
	FileID   string
	FilePath string
	Language string
}

type pendingDependency struct {
	Dep            parser.ParsedDependency
	SourceFileID   string
	SourceFilePath string
}

// NewSchemaMapper creates a new schema mapper
func NewSchemaMapper() *SchemaMapper {
	return &SchemaMapper{
		symbolIDMap:      make(map[string]string),
		externalSymbols:  make(map[string]*Symbol),
		symbolCandidates: make(map[string][]symbolCandidate),
		symbolFilePaths:  make(map[string]string),
		fileImports:      make(map[string]map[string]bool),
		fileLang:         make(map[string]string),
		fileSymbols:      make(map[string]string),
	}
}

// SetWarnLog sets a logger function for disambiguation warnings
func (m *SchemaMapper) SetWarnLog(fn func(format string, args ...interface{})) {
	m.warnLog = fn
}

// CollectSymbols is the first pass: collects symbols to candidate set,
// import relations, pending deps (including imports), external symbols,
// and AST nodes — but does NOT resolve edges.
func (m *SchemaMapper) CollectSymbols(parsed *parser.ParsedFile) (*File, error) {
	checksum := utils.SHA256Checksum(parsed.Content)
	fileID := utils.GenerateDeterministicUUID(fmt.Sprintf("file:%s:%s", parsed.Path, checksum))

	file := &File{
		FileID:   fileID,
		Path:     parsed.Path,
		Language: parsed.Language,
		Size:     int64(len(parsed.Content)),
		Checksum: checksum,
		Nodes:    []ASTNode{},
		Symbols:  []Symbol{},
	}

	// 记录文件语言，供跨语言同名符号消歧使用（同语言优先于跨语言）
	m.fileLang[fileID] = parsed.Language

	// 收集符号到候选集（累积，不覆盖）。
	// 递归展平 Children：Java/Kotlin 解析器把方法/构造器放在类的 Children 字段里，
	// 需要把它们也作为独立符号加入候选集，否则跨文件方法调用边无法消解。
	// seenIDs 按文件内 symbol_id 去重——部分解析器（如 C++）会把同一方法既作为
	// 顶层 function 又作为类的 Children(method) 输出，span 一致导致确定性 ID 撞车；
	// 首次出现的（顶层那条）保留，Children 里的重复条目跳过。
	seenIDs := make(map[string]bool, len(parsed.Symbols))
	for _, parsedSymbol := range parsed.Symbols {
		m.collectSymbolRecursive(parsedSymbol, fileID, parsed.Path, parsed.Language, file, seenIDs)
	}

	// 记录文件级符号（通常是解析器产出的第一个 module/package 符号）；
	// 无符号文件若有依赖，补一个虚拟 module 符号，保证 import 边有 source 可挂。
	if len(file.Symbols) > 0 {
		m.fileSymbols[fileID] = file.Symbols[0].SymbolID
	} else if len(parsed.Dependencies) > 0 {
		fileSymbol := m.createFileSymbol(parsed.Path, fileID)
		file.Symbols = append(file.Symbols, fileSymbol)
		m.fileSymbols[fileID] = fileSymbol.SymbolID
	}

	// 收集外部模块符号（保持现有逻辑）
	externalModules := m.collectExternalModules(parsed.Dependencies)
	for moduleName := range externalModules {
		externalSymbol := m.createExternalSymbol(moduleName)
		m.externalSymbols[moduleName] = &externalSymbol
		m.symbolIDMap[moduleName] = externalSymbol.SymbolID
	}

	// 收集 import 关系
	m.collectFileImports(parsed.Dependencies, fileID)

	// 收集所有 dep 到 pendingDeps（含 import，第二遍统一解析）
	for _, dep := range parsed.Dependencies {
		m.pendingDeps = append(m.pendingDeps, pendingDependency{
			Dep: dep, SourceFileID: fileID, SourceFilePath: parsed.Path,
		})
	}

	// 映射 AST 节点（保持现有逻辑）
	if parsed.RootNode != nil {
		file.Nodes = m.mapASTNodes(parsed.RootNode, fileID, "", parsed.Content)
	}

	return file, nil
}

// collectSymbolRecursive 递归收集符号到候选集和 file.Symbols。
// 方法/构造器/字段等 Children 符号也作为独立符号加入，使跨文件方法调用边可消解。
// seenIDs 记录文件内已收录的 symbol_id，跳过重复条目（部分解析器会把同一符号既放
// 顶层又放 Children，span 一致导致确定性 ID 撞车）。
func (m *SchemaMapper) collectSymbolRecursive(parsedSymbol parser.ParsedSymbol, fileID, filePath, lang string, file *File, seenIDs map[string]bool) {
	symbol := m.mapSymbol(parsedSymbol, fileID)
	if seenIDs[symbol.SymbolID] {
		// 已收录过（如 C++ 同一方法既在顶层又在类 Children 里），跳过重复条目。
		return
	}
	seenIDs[symbol.SymbolID] = true
	file.Symbols = append(file.Symbols, symbol)
	m.symbolFilePaths[symbol.SymbolID] = filePath
	m.symbolIDMap[parsedSymbol.Name] = symbol.SymbolID // 向后兼容
	m.symbolCandidates[parsedSymbol.Name] = append(
		m.symbolCandidates[parsedSymbol.Name],
		symbolCandidate{SymbolID: symbol.SymbolID, FileID: fileID, FilePath: filePath, Language: lang},
	)

	// 递归展平子符号
	for _, child := range parsedSymbol.Children {
		m.collectSymbolRecursive(child, fileID, filePath, lang, file, seenIDs)
	}
}

// createFileSymbol 为无符号文件创建虚拟 module 符号（如只有 #include 的 C 文件），
// 作为该文件 import 边的 source 挂载点。
func (m *SchemaMapper) createFileSymbol(path, fileID string) Symbol {
	base := filepath.Base(path)
	if ext := filepath.Ext(base); ext != "" {
		base = base[:len(base)-len(ext)]
	}
	return Symbol{
		SymbolID:  utils.GenerateDeterministicUUID(fmt.Sprintf("filesymbol:%s", fileID)),
		FileID:    fileID,
		Name:      base,
		Kind:      SymbolModule,
		Signature: fmt.Sprintf("file module: %s", path),
		Span: Span{
			StartLine: 1, // Validators 要求 start_line >= 1
			EndLine:   1,
			StartByte: 0,
			EndByte:   0,
		},
	}
}

// collectFileImports records the import relations for a file
func (m *SchemaMapper) collectFileImports(deps []parser.ParsedDependency, fileID string) {
	for _, dep := range deps {
		if dep.Type == "import" && dep.TargetModule != "" {
			if m.fileImports[fileID] == nil {
				m.fileImports[fileID] = make(map[string]bool)
			}
			m.fileImports[fileID][dep.TargetModule] = true
		}
	}
}

// ResolveEdges is the second pass: resolves all accumulated pending deps
// using the candidate set collected during CollectSymbols.
//
// 边 ID 是确定性的（基于 source_id/edge_type/target_id/source_file 等字段），
// 同一源文件里多次出现同一 (source, type, target) 依赖（如多次调用 console）
// 会生成相同 edge_id。这里按 edge_id 去重，保留首次出现的边——语义上它们是
// 同一条关系，与索引器的 upsert 行为一致，也避免 validator 的 duplicate_id 报错。
func (m *SchemaMapper) ResolveEdges() ([]DependencyEdge, error) {
	var edges []DependencyEdge
	seen := make(map[string]bool, len(m.pendingDeps))
	for _, pd := range m.pendingDeps {
		edge := m.resolveEdge(pd)
		if edge == nil {
			continue
		}
		if seen[edge.EdgeID] {
			continue
		}
		seen[edge.EdgeID] = true
		edges = append(edges, *edge)
	}
	return edges, nil
}

// resolveEdge resolves a single pending dependency to an edge
func (m *SchemaMapper) resolveEdge(pd pendingDependency) *DependencyEdge {
	dep := pd.Dep
	sourceID := m.resolveCandidateID(dep.Source, pd.SourceFileID, pd.SourceFilePath)

	if dep.Type == "import" {
		// C/ObjC/Swift 的 import 无具体源符号：回退到文件级符号，
		// 保证 source_id 非空（edges.source_id 是 UUID NOT NULL）
		if sourceID == "" {
			sourceID = m.fileSymbols[pd.SourceFileID]
		}
		edgeType := m.mapEdgeType(dep.Type)
		edgeID := utils.GenerateDeterministicUUID(fmt.Sprintf("edge:%s:%s:%s:%s", pd.SourceFilePath, dep.Type, dep.Target, dep.TargetModule))
		targetID := m.resolveImportTarget(dep, pd.SourceFileID, pd.SourceFilePath)
		return &DependencyEdge{
			EdgeID:       edgeID,
			SourceID:     sourceID,
			TargetID:     targetID,
			TargetFile:   m.symbolFilePaths[targetID],
			EdgeType:     edgeType,
			SourceFile:   pd.SourceFilePath,
			TargetModule: dep.TargetModule,
		}
	}

	// 非 import 边：source 必须存在
	if sourceID == "" {
		return nil
	}

	targetID, targetFile := m.resolveCandidateWithFile(dep.Target, pd.SourceFileID, pd.SourceFilePath)
	edgeType := m.mapEdgeType(dep.Type)
	// 悬空边（targetID 空）用 dep.Target 裸名区分，避免同 source 的多个外部调用塌缩为同一边
	keyPart := targetID
	if keyPart == "" {
		keyPart = "unresolved:" + dep.Target
	}
	edgeID := utils.GenerateDeterministicUUID(fmt.Sprintf("edge:%s:%s:%s:%s", sourceID, dep.Type, keyPart, pd.SourceFilePath))

	return &DependencyEdge{
		EdgeID:     edgeID,
		SourceID:   sourceID,
		TargetID:   targetID,
		EdgeType:   edgeType,
		SourceFile: pd.SourceFilePath,
		TargetFile: targetFile,
	}
}

// resolveCandidateWithFile 解析符号到 (symbolID, filePath)。
// 与 resolveCandidateID 逻辑一致，但额外返回候选的 FilePath（用于填充 TargetFile）。
// 若 name 是带 receiver 的限定名（如 "view.renderPage"），取最后一段（"renderPage"）
// 查候选——符号候选集以方法短名为键，带 receiver 的 target 仍能按短名消解。
func (m *SchemaMapper) resolveCandidateWithFile(name, sourceFileID, sourceFilePath string) (string, string) {
	if name == "" {
		return "", ""
	}
	lookupName := candidateLookupName(name)
	candidates := m.symbolCandidates[lookupName]
	if len(candidates) == 0 {
		return m.symbolIDMap[lookupName], ""
	}
	candidates = m.compatibleTargetCandidates(candidates, sourceFileID)
	if len(candidates) == 0 {
		return "", ""
	}
	if len(candidates) == 1 {
		return candidates[0].SymbolID, candidates[0].FilePath
	}
	// 多候选消歧——disambiguate 返回 ID，我们再反查 FilePath
	resolvedID := m.disambiguate(lookupName, candidates, sourceFileID, sourceFilePath)
	for _, c := range candidates {
		if c.SymbolID == resolvedID {
			return resolvedID, c.FilePath
		}
	}
	return resolvedID, ""
}

// Compatible runtime families are necessary evidence for implicit short-name
// bindings. A sole C++ "add" cannot satisfy a Kotlin javaList.add call.
func (m *SchemaMapper) compatibleTargetCandidates(candidates []symbolCandidate, sourceFileID string) []symbolCandidate {
	source := m.fileLang[sourceFileID]
	family := func(language string) string {
		switch language {
		case "c", "cpp", "objc", "objcpp":
			return "c"
		case "kotlin", "java":
			return "jvm"
		case "js", "javascript", "ts", "typescript":
			return "js"
		default:
			return language
		}
	}
	var compatible []symbolCandidate
	for _, c := range candidates {
		if source == "" || c.Language == "" || family(source) == family(c.Language) ||
			(source == "swift" && (c.Language == "objc" || c.Language == "objcpp")) ||
			(c.Language == "swift" && (source == "objc" || source == "objcpp")) {
			compatible = append(compatible, c)
		}
	}
	return compatible
}

// resolveCandidateID resolves a symbol name to its ID using the candidate set,
// falling back to symbolIDMap (which contains external symbols).
// 若 name 是带 receiver 的限定名（如 "view.renderPage"），取最后一段查候选。
func (m *SchemaMapper) resolveCandidateID(name, sourceFileID, sourceFilePath string) string {
	if name == "" {
		return ""
	}
	lookupName := candidateLookupName(name)
	candidates := m.symbolCandidates[lookupName]
	if len(candidates) == 0 {
		return m.symbolIDMap[lookupName] // 降级查旧 map（含外部符号）
	}
	if len(candidates) == 1 {
		return candidates[0].SymbolID
	}
	return m.disambiguate(lookupName, candidates, sourceFileID, sourceFilePath)
}

// disambiguate picks a single candidate when multiple exist:
// 1) same-file candidate, 2) import-path match,
// 3) same-language candidate (跨语言同名消歧), 4) first candidate with warning.
func (m *SchemaMapper) disambiguate(name string, candidates []symbolCandidate, sourceFileID, sourceFilePath string) string {
	// 1. 同文件优先
	var sameFile []symbolCandidate
	for _, c := range candidates {
		if c.FilePath == sourceFilePath {
			sameFile = append(sameFile, c)
		}
	}
	if len(sameFile) == 1 {
		return sameFile[0].SymbolID
	}
	if len(sameFile) > 1 {
		sort.Slice(sameFile, func(i, j int) bool { return sameFile[i].SymbolID < sameFile[j].SymbolID })
		m.logDisambiguation(name, sourceFilePath, len(sameFile), "same_file_multiple")
		return sameFile[0].SymbolID
	}

	// 2. import 文件优先（精确匹配文件名，避免 strings.Contains 误匹配）
	imports := m.fileImports[sourceFileID]
	if imports != nil {
		var importMatch []symbolCandidate
		for _, c := range candidates {
			for mod := range imports {
				modBase := filepath.Base(mod)
				if filepath.Base(c.FilePath) == modBase || c.FilePath == mod {
					importMatch = append(importMatch, c)
					break
				}
			}
		}
		if len(importMatch) == 1 {
			return importMatch[0].SymbolID
		}
		if len(importMatch) > 1 {
			sort.Slice(importMatch, func(i, j int) bool { return importMatch[i].SymbolID < importMatch[j].SymbolID })
			m.logDisambiguation(name, sourceFilePath, len(importMatch), "import_multiple")
			return importMatch[0].SymbolID
		}
	}

	// 3. 同语言优先（跨语言同名符号消歧）
	// 多语言项目里同名符号跨语言很常见（如 Kotlin 的 Page 与 Swift 的 Page），
	// 而跨语言文件之间通常没有 import 关系，会直接落到这一级。
	// 优先选择与源文件同语言的候选，避免把 Kotlin 调用误关联到 Swift 实现上。
	sourceLang := m.fileLang[sourceFileID]
	if sourceLang != "" {
		var sameLang []symbolCandidate
		for _, c := range candidates {
			if c.Language == sourceLang {
				sameLang = append(sameLang, c)
			}
		}
		if len(sameLang) == 1 {
			return sameLang[0].SymbolID
		}
		if len(sameLang) > 1 {
			sort.Slice(sameLang, func(i, j int) bool { return sameLang[i].SymbolID < sameLang[j].SymbolID })
			m.logDisambiguation(name, sourceFilePath, len(sameLang), "same_lang_multiple")
			return sameLang[0].SymbolID
		}
	}

	// 4. 首个候选 + 日志
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].SymbolID < candidates[j].SymbolID })
	m.logDisambiguation(name, sourceFilePath, len(candidates), "first_candidate")
	return candidates[0].SymbolID
}

// logDisambiguation logs a disambiguation warning if a warnLog is set
func (m *SchemaMapper) logDisambiguation(name, sourceFile string, count int, strategy string) {
	if m.warnLog != nil {
		m.warnLog("符号消歧: %q 在 %s 有 %d 候选，策略=%s", name, sourceFile, count, strategy)
	}
}

// resolveImportTarget resolves an import edge's target to a symbol ID.
// 不同语言的 import TargetModule 语义不同，按以下优先级消解：
//  1. FQN 直接查符号：Kotlin/Java 类符号的 name 是 FQN（如 com.x.Y），
//     import target 也是 FQN，可直接命中 symbolCandidates[FQN]。
//  2. FQN 末段查短名符号：函数/属性 import 的 target 是 FQN（com.x.Y.func），
//     但函数符号 name 是短名（func），取末段查候选，并用包路径前缀校验。
//  3. 文件路径匹配（兜底）：ObjC 头文件 import（MyClass.h）等 target 是文件名的场景。
func (m *SchemaMapper) resolveImportTarget(dep parser.ParsedDependency, sourceFileID, sourceFilePath string) string {
	if dep.TargetModule == "" {
		return ""
	}
	target := dep.TargetModule

	// 策略 1：FQN 直接查符号候选（Kotlin/Java 类 import）
	if cands, ok := m.symbolCandidates[target]; ok {
		if len(cands) == 1 {
			return cands[0].SymbolID
		}
		if len(cands) > 1 {
			return m.disambiguate(target, cands, sourceFileID, sourceFilePath)
		}
	}

	// 策略 2：FQN 末段查短名符号（函数/属性 import）
	// com.x.Y.func → 取 "func"，并校验候选文件路径是否含 FQN 的包路径段
	lastSeg := lastSegment(target)
	pkgPrefix := packagePathPrefix(target) // "com/x/Y" 用于路径一致性校验
	if lastSeg != "" && lastSeg != target {
		if cands, ok := m.symbolCandidates[lastSeg]; ok {
			// 优先选文件路径含包前缀的候选（路径一致性消歧）
			var pathMatch []symbolCandidate
			var rest []symbolCandidate
			for _, c := range cands {
				if pkgPrefix != "" && strings.Contains(filepath.ToSlash(c.FilePath), pkgPrefix) {
					pathMatch = append(pathMatch, c)
				} else {
					rest = append(rest, c)
				}
			}
			chosen := pathMatch
			if len(chosen) == 0 {
				chosen = rest
			}
			if len(chosen) >= 1 {
				if len(chosen) > 1 {
					sort.Slice(chosen, func(i, j int) bool { return chosen[i].SymbolID < chosen[j].SymbolID })
					m.logDisambiguation(lastSeg, "", len(chosen), "import_lastseg_multiple")
				}
				return chosen[0].SymbolID
			}
		}
	}

	// 策略 3：文件路径匹配（兜底，ObjC 头文件等）
	targetBase := filepath.Base(target)
	var matches []symbolCandidate
	for _, candidates := range m.symbolCandidates {
		for _, c := range candidates {
			if c.FilePath == target || filepath.Base(c.FilePath) == targetBase {
				matches = append(matches, c)
			}
		}
	}
	if len(matches) == 0 {
		return ""
	}
	if len(matches) > 1 {
		// A file import does not identify any one of its functions. Keep the
		// module path instead of inventing a target based on UUID ordering.
		m.logDisambiguation(targetBase, sourceFilePath, len(matches), "import_target_ambiguous")
		return ""
	}
	return matches[0].SymbolID
}

// lastSegment 返回点分或斜杠分隔标识符的末段。
// "com.x.Y.func" → "func"；"a/b/c" → "c"；"func" → "func"。
func lastSegment(s string) string {
	if s == "" {
		return ""
	}
	// 同时处理点分（FQN）和斜杠（路径）
	idxDot := strings.LastIndex(s, ".")
	idxSlash := strings.LastIndex(s, "/")
	idx := idxDot
	if idxSlash > idx {
		idx = idxSlash
	}
	if idx < 0 {
		return s
	}
	return s[idx+1:]
}

// candidateLookupName 将带 receiver 的限定名（如 "view.renderPage"）转换为
// 符号候选集的查找键（"renderPage"）。无 receiver 时原样返回。
func candidateLookupName(name string) string {
	return lastSegment(name)
}

// packagePathPrefix 从点分 FQN 取去掉末段后的包路径，转为斜杠形式用于文件路径校验。
// "com.yourtion.dmind.adapter.KRFontAdapter" → "com/yourtion/dmind/adapter"
// "com.yourtion.dmind.adapter.func" → "com/yourtion/dmind/adapter"
// 若无点分则返回空。
func packagePathPrefix(fqn string) string {
	idx := strings.LastIndex(fqn, ".")
	if idx < 0 {
		return ""
	}
	return strings.ReplaceAll(fqn[:idx], ".", "/")
}

// MapToSchema transforms a ParsedFile into a schema.File (single-file backward-compat).
// Internally calls CollectSymbols, then uses the legacy mapDependencies (via symbolIDMap)
// to keep existing single-file behavior intact. For cross-file resolution, use the
// two-pass CollectSymbols + ResolveEdges flow instead.
func (m *SchemaMapper) MapToSchema(parsed *parser.ParsedFile) (*File, []DependencyEdge, error) {
	// MapToSchema 是单文件向后兼容入口，保持隔离语义
	// 跨文件场景用 CollectSymbols + ResolveEdges
	m.symbolIDMap = make(map[string]string)
	m.symbolCandidates = make(map[string][]symbolCandidate)
	m.fileImports = make(map[string]map[string]bool)
	m.fileLang = make(map[string]string)
	m.fileSymbols = make(map[string]string)
	m.pendingDeps = nil

	file, err := m.CollectSymbols(parsed)
	if err != nil {
		return nil, nil, err
	}
	// 单文件场景：用旧 mapDependencies（symbolIDMap 已在 CollectSymbols 填充）
	edges := m.mapDependencies(parsed.Dependencies, file.FileID, parsed.Path)
	return file, edges, nil
}

// mapSymbol transforms a ParsedSymbol into a schema.Symbol
func (m *SchemaMapper) mapSymbol(parsed parser.ParsedSymbol, fileID string) Symbol {
	// Generate deterministic UUID based on file_id, name, start_line, and start_byte
	// This ensures the same symbol always gets the same ID across multiple parses
	symbolKey := fmt.Sprintf("%s:%s:%d:%d", fileID, parsed.Name, parsed.Span.StartLine, parsed.Span.StartByte)
	symbolID := utils.GenerateDeterministicUUID(symbolKey)

	// Map symbol kind
	kind := m.mapSymbolKind(parsed.Kind)

	// Map span
	span := Span{
		StartLine: parsed.Span.StartLine,
		EndLine:   parsed.Span.EndLine,
		StartByte: parsed.Span.StartByte,
		EndByte:   parsed.Span.EndByte,
	}

	symbol := Symbol{
		SymbolID:  symbolID,
		FileID:    fileID,
		Name:      parsed.Name,
		Kind:      kind,
		Signature: parsed.Signature,
		Span:      span,
		Docstring: parsed.Docstring,
	}

	return symbol
}

// mapSymbolKind maps parser symbol kinds to schema symbol kinds
func (m *SchemaMapper) mapSymbolKind(kind string) SymbolKind {
	switch kind {
	case "function", "method":
		return SymbolFunction
	case "class", "struct":
		return SymbolClass
	case "interface":
		return SymbolInterface
	case "variable", "field", "type":
		return SymbolVariable
	case "package":
		return SymbolPackage
	case "module":
		return SymbolModule
	default:
		return SymbolVariable
	}
}

// mapASTNodes recursively transforms Tree-sitter nodes into schema.ASTNode
func (m *SchemaMapper) mapASTNodes(node *sitter.Node, fileID string, parentID string, content []byte) []ASTNode {
	if node == nil {
		return nil
	}

	var nodes []ASTNode

	// Create node for current Tree-sitter node
	nodeID := utils.GenerateUUID()

	span := Span{
		StartLine: int(node.StartPoint().Row) + 1,
		EndLine:   int(node.EndPoint().Row) + 1,
		StartByte: int(node.StartByte()),
		EndByte:   int(node.EndByte()),
	}

	// Extract text for small nodes (< 100 bytes)
	text := ""
	nodeSize := int(node.EndByte() - node.StartByte())
	if nodeSize < 100 {
		text = node.Content(content)
	}

	astNode := ASTNode{
		NodeID:     nodeID,
		FileID:     fileID,
		Type:       node.Type(),
		Span:       span,
		ParentID:   parentID,
		Text:       text,
		Attributes: make(map[string]string),
	}

	// Add node type as attribute
	if node.IsNamed() {
		astNode.Attributes["named"] = "true"
	}

	nodes = append(nodes, astNode)

	// Recursively process children
	for i := 0; i < int(node.ChildCount()); i++ {
		child := node.Child(i)
		childNodes := m.mapASTNodes(child, fileID, nodeID, content)
		nodes = append(nodes, childNodes...)
	}

	return nodes
}

// mapDependencies transforms ParsedDependency into schema.DependencyEdge
func (m *SchemaMapper) mapDependencies(dependencies []parser.ParsedDependency, fileID string, filePath string) []DependencyEdge {
	var edges []DependencyEdge

	for _, dep := range dependencies {
		edge := m.mapDependency(dep, fileID, filePath)
		if edge != nil {
			edges = append(edges, *edge)
		}
	}

	return edges
}

// mapDependency transforms a single ParsedDependency into a schema.DependencyEdge
func (m *SchemaMapper) mapDependency(dep parser.ParsedDependency, fileID string, filePath string) *DependencyEdge {
	edgeID := utils.GenerateUUID()

	// Map edge type
	edgeType := m.mapEdgeType(dep.Type)

	// Resolve source and target symbol IDs
	sourceID := m.resolveSymbolID(dep.Source)
	targetID := m.resolveSymbolID(dep.Target)

	// For imports, we may not have a target symbol ID (external module)
	// In that case, we still create the edge with target module information
	if dep.Type == "import" {
		edge := DependencyEdge{
			EdgeID:       edgeID,
			SourceID:     sourceID,
			TargetID:     targetID,
			EdgeType:     edgeType,
			SourceFile:   filePath,
			TargetModule: dep.TargetModule,
		}
		return &edge
	}

	// For other edge types, we need both source and target IDs
	if sourceID == "" || targetID == "" {
		// Cannot create edge without both IDs
		return nil
	}

	edge := DependencyEdge{
		EdgeID:     edgeID,
		SourceID:   sourceID,
		TargetID:   targetID,
		EdgeType:   edgeType,
		SourceFile: filePath,
	}

	return &edge
}

// mapEdgeType maps parser dependency types to schema edge types
func (m *SchemaMapper) mapEdgeType(depType string) EdgeType {
	switch depType {
	case "import":
		return EdgeImport
	case "call":
		return EdgeCall
	case "extends":
		return EdgeExtends
	case "implements":
		return EdgeImplements
	case "implements_declaration":
		return EdgeImplementsDeclaration
	case "calls_declaration":
		return EdgeCallsDeclaration
	default:
		return EdgeReference
	}
}

// resolveSymbolID looks up the symbol ID for a given symbol name
func (m *SchemaMapper) resolveSymbolID(symbolName string) string {
	if symbolName == "" {
		return ""
	}
	return m.symbolIDMap[symbolName]
}

// collectExternalModules collects all external module names from dependencies
func (m *SchemaMapper) collectExternalModules(deps []parser.ParsedDependency) map[string]bool {
	modules := make(map[string]bool)
	for _, dep := range deps {
		if dep.IsExternal && dep.Type == "import" && dep.TargetModule != "" {
			modules[dep.TargetModule] = true
		}
	}
	return modules
}

// createExternalSymbol creates a virtual symbol for an external module
func (m *SchemaMapper) createExternalSymbol(moduleName string) Symbol {
	// Generate deterministic ID for external modules
	symbolID := utils.GenerateDeterministicUUID("external:" + moduleName)

	return Symbol{
		SymbolID:  symbolID,
		FileID:    ExternalFileID,
		Name:      moduleName,
		Kind:      SymbolExternal,
		Signature: fmt.Sprintf("external module: %s", moduleName),
		Span: Span{
			StartLine: 1, // Validators require start_line >= 1
			EndLine:   1,
			StartByte: 0,
			EndByte:   0,
		},
	}
}

// GetExternalSymbols returns all external symbols collected during mapping
func (m *SchemaMapper) GetExternalSymbols() []Symbol {
	symbols := make([]Symbol, 0, len(m.externalSymbols))
	for _, symbol := range m.externalSymbols {
		symbols = append(symbols, *symbol)
	}
	return symbols
}
