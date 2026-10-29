package indexer

import (
	"context"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

// pipelineExecutor 抽象索引管道中产生数据库副作用的三个阶段，
// 使其可被测试 fake 接管以做行为断言（例如钉住 IndexWithProgress
// 不应重复执行整个管道）。
//
// Indexer 自身实现该接口（方法已存在）；测试可注入 fakeExecutor
// 来记录各阶段调用次数而无需真实数据库。
type pipelineExecutor interface {
	writeRepository(ctx context.Context) error
	writeData(ctx context.Context, files []schema.File, edges []schema.DependencyEdge) (*WriteResult, error)
	generateEmbeddings(ctx context.Context, files []schema.File) *EmbedResult
}

// Indexer orchestrates the indexing pipeline
type Indexer struct {
	manifestReceipt *source.ManifestReceipt
	validator       Validator
	writer          *Writer
	embedder        Embedder
	config          *IndexerConfig
	db              *models.DB
	logger          IndexerLogger
	streamProcessor *StreamProcessor
	batchOptimizer  *BatchOptimizer

	// executor 是管道副作用的执行入口，默认指向 Indexer 自身。
	// 测试中可替换为 fakeExecutor 以断言调用行为，无需真实数据库。
	executor pipelineExecutor
}

// IndexerLogger defines the logging interface for the indexer
type IndexerLogger interface {
	Info(msg string, args ...interface{})
	Warn(msg string, args ...interface{})
	Error(msg string, args ...interface{})
	Debug(msg string, args ...interface{})
	InfoWithFields(msg string, fields ...LogField)
	WarnWithFields(msg string, fields ...LogField)
	ErrorWithFields(msg string, err error, fields ...LogField)
	DebugWithFields(msg string, fields ...LogField)
}

// LogField represents a structured logging field
type LogField struct {
	Key   string
	Value interface{}
}

// IndexerConfig contains configuration options for the indexer
type IndexerConfig struct {
	// Repository information
	RepoID         string `json:"repo_id"`
	RepoName       string `json:"repo_name"`
	RepoURL        string `json:"repo_url,omitempty"`
	Branch         string `json:"branch,omitempty"`
	CommitHash     string `json:"commit_hash,omitempty"`
	IdentityScheme string `json:"identity_scheme,omitempty"`

	// Processing options
	BatchSize       int  `json:"batch_size"`
	WorkerCount     int  `json:"worker_count"`
	SkipVectors     bool `json:"skip_vectors"`
	Incremental     bool `json:"incremental"`
	UseTransactions bool `json:"use_transactions"`

	// Embedding options
	EmbeddingModel string `json:"embedding_model,omitempty"`
}

// DefaultIndexerConfig returns default configuration for the indexer
func DefaultIndexerConfig() *IndexerConfig {
	return &IndexerConfig{
		BatchSize:       100,
		WorkerCount:     4,
		SkipVectors:     false,
		Incremental:     false,
		UseTransactions: true,
	}
}

// NewIndexer creates a new indexer instance
func NewIndexer(db *models.DB, config *IndexerConfig) *Indexer {
	return NewIndexerWithLogger(db, config, &noOpLogger{})
}

// NewIndexerWithEmbedder creates a new indexer instance with a custom embedder
func NewIndexerWithEmbedder(db *models.DB, config *IndexerConfig, embedder Embedder) *Indexer {
	return newIndexerInternal(db, config, &noOpLogger{}, embedder)
}

// NewIndexerWithLogger creates a new indexer instance with a custom logger
func NewIndexerWithLogger(db *models.DB, config *IndexerConfig, logger IndexerLogger) *Indexer {
	return newIndexerInternal(db, config, logger, nil)
}

// newIndexerInternal is the internal constructor with all options
func newIndexerInternal(db *models.DB, config *IndexerConfig, logger IndexerLogger, embedder Embedder) *Indexer {
	if config == nil {
		config = DefaultIndexerConfig()
	}

	if logger == nil {
		logger = &noOpLogger{}
	}

	// Create validator
	validator := NewSchemaValidator()

	// Create writer with config
	writerConfig := &WriterConfig{
		MaxRetries:     3,
		BaseRetryDelay: 100 * time.Millisecond,
		MaxRetryDelay:  5 * time.Second,
		BatchSize:      config.BatchSize,
	}
	writer := NewWriter(db, writerConfig)

	// Create embedder with config (if not skipping vectors and not provided)
	if embedder == nil && !config.SkipVectors {
		embedderConfig := EmbedderConfigFromEnv()
		if config.EmbeddingModel != "" {
			embedderConfig.Model = config.EmbeddingModel
		}
		embedderConfig.BatchSize = config.BatchSize
		vectorRepo := models.NewVectorRepository(db)
		embedder = NewOpenAIEmbedder(embedderConfig, vectorRepo)
	}

	// Create stream processor for memory management
	streamConfig := DefaultStreamConfig()
	streamConfig.BatchSize = config.BatchSize
	streamConfig.MaxGoroutines = config.WorkerCount * 2
	streamProcessor := NewStreamProcessor(streamConfig)

	// Create batch optimizer
	batchOptimizer := NewBatchOptimizer(DefaultBatchOptimizerConfig())

	return &Indexer{
		validator:       validator,
		writer:          writer,
		embedder:        embedder,
		config:          config,
		db:              db,
		logger:          logger,
		streamProcessor: streamProcessor,
		batchOptimizer:  batchOptimizer,
	}
}

// SetExecutor 替换管道执行入口，仅供测试注入 fake。
// 传入 nil 等价于恢复默认（Indexer 自身执行）。
func (idx *Indexer) SetExecutor(e pipelineExecutor) {
	if e == nil {
		idx.executor = idx
	} else {
		idx.executor = e
	}
}

// ensureExecutor 确保 executor 已初始化（默认指向自身）。
// 在每个使用 executor 的方法入口调用。
func (idx *Indexer) ensureExecutor() {
	if idx.executor == nil {
		idx.executor = idx
	}
}

// noOpLogger is a no-op logger implementation
type noOpLogger struct{}

func (l *noOpLogger) Info(msg string, args ...interface{})                      {}
func (l *noOpLogger) Warn(msg string, args ...interface{})                      {}
func (l *noOpLogger) Error(msg string, args ...interface{})                     {}
func (l *noOpLogger) Debug(msg string, args ...interface{})                     {}
func (l *noOpLogger) InfoWithFields(msg string, fields ...LogField)             {}
func (l *noOpLogger) WarnWithFields(msg string, fields ...LogField)             {}
func (l *noOpLogger) ErrorWithFields(msg string, err error, fields ...LogField) {}
func (l *noOpLogger) DebugWithFields(msg string, fields ...LogField)            {}

// IndexResult contains the results of an indexing operation
type IndexResult struct {
	RunID          string                 `json:"run_id"`
	RepoID         string                 `json:"repo_id"`
	Status         string                 `json:"status"`
	FilesProcessed int                    `json:"files_processed"`
	SymbolsCreated int                    `json:"symbols_created"`
	NodesCreated   int                    `json:"nodes_created"`
	EdgesCreated   int                    `json:"edges_created"`
	VectorsCreated int                    `json:"vectors_created"`
	Duration       time.Duration          `json:"duration"`
	Errors         []*IndexerError        `json:"errors,omitempty"`
	Summary        map[string]interface{} `json:"summary,omitempty"`
}

// failResult 构造一个失败的 IndexResult，记录起止时间与失败阶段。
// 用于 Index / IndexWithProgress 在错误路径下与成功路径一致地返回非空结果，
// 调用方据此读取 Status / Errors 而无需 nil 检查。
func (idx *Indexer) failResult(startTime time.Time, stage string, cause error) *IndexResult {
	return &IndexResult{
		RepoID:   idx.config.RepoID,
		Status:   "failed",
		Duration: time.Since(startTime),
		Summary:  map[string]interface{}{"failed_stage": stage},
		Errors:   []*IndexerError{NewDatabaseError(stage, "", "", cause, true)},
	}
}

// Index coordinates the validation → write → graph → embeddings pipeline
func (idx *Indexer) Index(ctx context.Context, input *schema.ParseOutput) (result *IndexResult, runErr error) {
	idx.ensureExecutor()
	if idx.config.RepoID == "" {
		idx.config.RepoID = uuid.NewString()
	}
	ctx = idx.observeRun(ctx)
	run := StartStage(ctx, "run", "runs", 1)
	defer func() {
		obs := ctx.Value(observationKey{}).(*observation)
		run.Finish(runErr, 1, 0)
		if result != nil {
			result.RunID = obs.runID
			if result.Summary == nil {
				result.Summary = make(map[string]interface{})
			}
			if obs.failed != "" && (runErr != nil || result.Status != "success") {
				result.Summary["failed_stage"] = obs.failed
			}
			if _, ok := result.Summary["embedding_status"]; !ok {
				result.Summary["embedding_status"] = "not_started"
			}
		}
	}()
	startTime := time.Now()
	result = &IndexResult{
		RepoID:  idx.config.RepoID,
		Status:  "in_progress",
		Summary: make(map[string]interface{}),
	}

	idx.logger.InfoWithFields("starting indexing operation",
		LogField{Key: "repo_id", Value: idx.config.RepoID},
		LogField{Key: "repo_name", Value: idx.config.RepoName},
		LogField{Key: "files_count", Value: len(input.Files)},
		LogField{Key: "relationships_count", Value: len(input.Relationships)},
	)

	// Collect errors throughout the process
	errorCollector := NewErrorCollector()

	// Step 1: Validate input
	idx.logger.Debug("validating input")
	validationStage := StartStage(ctx, "validation", "files", len(input.Files))
	var validationErr error
	prepared, err := idx.prepareInput(ctx, input)
	if err != nil {
		validationStage.Finish(err, len(input.Files), 0)
		result := idx.failResult(startTime, "validation", err)
		result.Errors = []*IndexerError{NewValidationError(err.Error(), idx.config.RepoID, "", err)}
		return result, err
	}
	input = prepared
	validationResult := idx.validator.Validate(input)
	if validationResult.HasErrors() {
		validationErr = fmt.Errorf("validation failed")
	}
	validationStage.Finish(validationErr, len(input.Files), 0)
	if validationResult.HasErrors() {
		idx.logger.ErrorWithFields("validation failed", nil,
			LogField{Key: "error_count", Value: validationResult.ErrorCount()},
			LogField{Key: "repo_id", Value: idx.config.RepoID},
		)
		for _, valErr := range validationResult.Errors {
			errorCollector.Add(NewValidationError(
				valErr.Message,
				valErr.EntityID,
				valErr.FilePath,
				nil,
			))
		}
		result.Status = "failed"
		result.Errors = convertErrors(errorCollector.Errors())
		result.Duration = time.Since(startTime)
		return result, fmt.Errorf("validation failed with %d errors", validationResult.ErrorCount())
	}
	idx.logger.InfoWithFields("validation completed successfully",
		LogField{Key: "repo_id", Value: idx.config.RepoID},
	)

	if idx.db != nil {
		lockStage := StartStage(ctx, "publication_lock", "repositories", 1)
		var release func()
		var err error
		ctx, release, err = idx.db.LockIndex(ctx, idx.config.RepoID)
		lockStage.Finish(err, 1, 0)
		if err != nil {
			return idx.failResult(startTime, "publication_lock", err), err
		}
		defer release()
	}

	// Step 2: Create identity without changing an existing publication
	idx.logger.Debug("writing repository metadata")
	if err := observeStage(ctx, "repository", "repositories", 1, func() error { return idx.executor.writeRepository(ctx) }); err != nil {
		idx.logger.ErrorWithFields("failed to write repository metadata", err,
			LogField{Key: "repo_id", Value: idx.config.RepoID},
		)
		errorCollector.Add(NewDatabaseError(
			"failed to write repository metadata",
			idx.config.RepoID,
			"",
			err,
			true,
		))
		result.Status = "failed"
		result.Errors = convertErrors(errorCollector.Errors())
		result.Duration = time.Since(startTime)
		return result, err
	}
	idx.logger.InfoWithFields("repository metadata written",
		LogField{Key: "repo_id", Value: idx.config.RepoID},
	)

	// Step 2.5: Ensure external file exists
	idx.logger.Debug("ensuring external file exists")
	if err := observeStage(ctx, "external_file", "files", 1, func() error { return idx.ensureExternalFile(ctx) }); err != nil {
		idx.logger.WarnWithFields("failed to create external file", LogField{Key: "error", Value: err})
		// Non-fatal, continue
	}

	// Step 3: Process files (with incremental support)
	filesToProcess := input.Files
	if idx.config.Incremental {
		idx.logger.Debug("filtering changed files for incremental indexing")
		filterStage := StartStage(ctx, "incremental", "files", len(input.Files))
		filesToProcess = idx.filterChangedFiles(ctx, input.Files)
		filterStage.Finish(nil, len(filesToProcess), 0)
		idx.logger.InfoWithFields("incremental filtering completed",
			LogField{Key: "total_files", Value: len(input.Files)},
			LogField{Key: "changed_files", Value: len(filesToProcess)},
			LogField{Key: "skipped_files", Value: len(input.Files) - len(filesToProcess)},
		)
	}

	// Step 4: Write data to database
	idx.logger.InfoWithFields("writing data to database",
		LogField{Key: "files_to_process", Value: len(filesToProcess)},
		LogField{Key: "relationships", Value: len(input.Relationships)},
	)
	structureStage := StartStage(ctx, "structure", "files", len(filesToProcess))
	writeResult, err := idx.executor.writeData(ctx, filesToProcess, input.Relationships)
	if err != nil {
		structureStage.Finish(err, 0, 0)
	} else {
		structureStage.Finish(nil, writeResult.FilesProcessed, writeResult.FilesProcessed)
	}
	if err != nil {
		idx.logger.ErrorWithFields("failed to write data", err,
			LogField{Key: "repo_id", Value: idx.config.RepoID},
		)
		// 数据未落库（事务模式下整体回滚）：硬失败并短路返回。
		// 若继续执行 header 关联和 embedding，只会产出悬空数据
		// （如 entity_id 指向不存在符号的向量），且 status 会被误判为
		// success_with_warnings，API 调用方无从得知索引实际失败。
		return idx.failResult(startTime, "write_data", err),
			fmt.Errorf("failed to write data: %w", err)
	}
	result.FilesProcessed = writeResult.FilesProcessed
	result.SymbolsCreated = writeResult.SymbolsCreated
	result.NodesCreated = writeResult.NodesCreated
	result.EdgesCreated = writeResult.EdgesCreated
	if writeResult.Publication != nil {
		result.Summary["index_publication"] = writeResult.Publication
	}

	idx.logger.InfoWithFields("data written to database",
		LogField{Key: "files_processed", Value: writeResult.FilesProcessed},
		LogField{Key: "symbols_created", Value: writeResult.SymbolsCreated},
		LogField{Key: "nodes_created", Value: writeResult.NodesCreated},
		LogField{Key: "edges_created", Value: writeResult.EdgesCreated},
		LogField{Key: "write_errors", Value: len(writeResult.Errors)},
	)

	// Collect write errors
	for _, writeErr := range writeResult.Errors {
		idx.logger.WarnWithFields("write error occurred",
			LogField{Key: "entity_type", Value: writeErr.EntityType},
			LogField{Key: "entity_id", Value: writeErr.EntityID},
			LogField{Key: "message", Value: writeErr.Message},
			LogField{Key: "retryable", Value: writeErr.Retryable},
		)
		errorCollector.Add(NewDatabaseError(
			writeErr.Message,
			writeErr.EntityID,
			"",
			nil,
			writeErr.Retryable,
		))
	}

	// Step 4.5: Associate header and implementation files (for C/C++/Objective-C)
	idx.logger.Info("associating header and implementation files")
	graphStage := StartStage(ctx, "graph", "files", len(filesToProcess))
	var assocResult *AssociationResult
	if idx.db == nil {
		// 测试环境（db 未注入，走 fake executor）下跳过；
		// 该步骤为非致命的增强关联，真实路径中会执行。
		assocResult = &AssociationResult{}
	} else {
		headerImplAssociator := NewHeaderImplAssociator(idx.db, idx.logger)
		assocResult, err = headerImplAssociator.AssociateHeadersAndImplementations(ctx, filesToProcess)
	}
	if err != nil {
		idx.logger.WarnWithFields("header-implementation association failed", LogField{Key: "error", Value: err})
		// Non-fatal, continue
	} else {
		result.Summary["header_impl_pairs"] = assocResult.PairsFound
		result.Summary["header_impl_edges"] = assocResult.EdgesCreated
		result.EdgesCreated += assocResult.EdgesCreated

		idx.logger.InfoWithFields("header-implementation association completed",
			LogField{Key: "pairs_found", Value: assocResult.PairsFound},
			LogField{Key: "edges_created", Value: assocResult.EdgesCreated},
		)

		// Collect association errors (non-fatal)
		for _, assocErr := range assocResult.Errors {
			idx.logger.WarnWithFields("association error occurred",
				LogField{Key: "file", Value: assocErr.File},
				LogField{Key: "message", Value: assocErr.Message},
			)
		}
	}

	graphStage.Finish(err, len(filesToProcess), 0)

	// Step 5: Generate embeddings (async, optional)
	result.Summary["embedding_status"] = "disabled"
	if idx.embedder != nil && !idx.config.SkipVectors {
		idx.logger.Info("generating vector embeddings")
		embeddingStage := StartStage(ctx, "embedding", "vectors", 0)
		embedResult := idx.executor.generateEmbeddings(ctx, filesToProcess)
		var embeddingErr error
		result.Summary["embedding_status"] = "completed"
		if len(embedResult.Errors) > 0 {
			embeddingErr = fmt.Errorf("%d embedding errors", len(embedResult.Errors))
			result.Summary["embedding_status"] = "failed"
		}
		embeddingStage.Finish(embeddingErr, embedResult.VectorsCreated, embedResult.VectorsCreated)
		result.VectorsCreated = embedResult.VectorsCreated

		idx.logger.InfoWithFields("vector embeddings generated",
			LogField{Key: "vectors_created", Value: embedResult.VectorsCreated},
			LogField{Key: "embedding_errors", Value: len(embedResult.Errors)},
		)

		// Collect embedding errors (non-fatal)
		for _, embedErr := range embedResult.Errors {
			idx.logger.WarnWithFields("embedding error occurred",
				LogField{Key: "entity_id", Value: embedErr.EntityID},
				LogField{Key: "message", Value: embedErr.Message},
			)
			errorCollector.Add(NewEmbeddingError(
				embedErr.Message,
				embedErr.EntityID,
				"",
				nil,
				true,
			))
		}
	}

	// Finalize result
	result.Duration = time.Since(startTime)
	result.Errors = convertErrors(errorCollector.Errors())

	// Determine final status
	if errorCollector.HasErrors() {
		nonRetryable := errorCollector.FilterNonRetryable()
		if len(nonRetryable) > 0 {
			result.Status = "partial_success"
			idx.logger.WarnWithFields("indexing completed with errors",
				LogField{Key: "status", Value: result.Status},
				LogField{Key: "total_errors", Value: errorCollector.Count()},
				LogField{Key: "non_retryable_errors", Value: len(nonRetryable)},
			)
		} else {
			result.Status = "success_with_warnings"
			idx.logger.InfoWithFields("indexing completed with warnings",
				LogField{Key: "status", Value: result.Status},
				LogField{Key: "total_warnings", Value: errorCollector.Count()},
			)
		}
	} else {
		result.Status = "success"
		idx.logger.InfoWithFields("indexing completed successfully",
			LogField{Key: "status", Value: result.Status},
		)
	}

	// Add summary statistics
	result.Summary["total_errors"] = errorCollector.Count()
	result.Summary["error_types"] = errorCollector.Summary()
	result.Summary["validation_errors"] = validationResult.ErrorCount()

	idx.logger.InfoWithFields("indexing operation completed",
		LogField{Key: "repo_id", Value: idx.config.RepoID},
		LogField{Key: "status", Value: result.Status},
		LogField{Key: "duration", Value: result.Duration},
		LogField{Key: "files_processed", Value: result.FilesProcessed},
		LogField{Key: "symbols_created", Value: result.SymbolsCreated},
		LogField{Key: "edges_created", Value: result.EdgesCreated},
		LogField{Key: "vectors_created", Value: result.VectorsCreated},
		LogField{Key: "total_errors", Value: errorCollector.Count()},
	)

	if err := ctx.Err(); err != nil {
		result.Status = "failed"
		return result, err
	}
	return result, nil
}

// IndexWithProgress indexes with progress tracking
func (idx *Indexer) IndexWithProgress(ctx context.Context, input *schema.ParseOutput, progressChan chan<- IndexProgress) (*IndexResult, error) {
	if progressChan == nil {
		return idx.Index(ctx, input)
	}
	defer close(progressChan)
	ctx = idx.observeRun(ctx)
	obs := ctx.Value(observationKey{}).(*observation)
	previous := obs.observer
	// A slow/disconnected progress consumer cannot keep a transaction open.
	// The final IndexResult is authoritative; intermediate events are best effort.
	obs.observer = func(e StageEvent) {
		if previous != nil {
			previous(e)
		}
		stage := map[string]string{"validation": "validation", "repository": "repository", "incremental": "incremental", "structure": "writing", "embedding": "embeddings", "run": "complete"}[e.Stage]
		if stage == "" || (e.Stage == "run" && e.Status == "started") {
			return
		}
		progress := float64(0)
		if e.Status == "completed" {
			progress = 100
		}
		update := IndexProgress{Stage: stage, Progress: progress, TotalFiles: len(input.Files), Message: e.Stage + ": " + e.Status,
			Error: e.Status == "failed" || e.Status == "canceled" || e.Status == "timed_out"}
		if stage == "writing" {
			update.FilesProcessed = e.Committed
		}
		select {
		case progressChan <- update:
		case <-ctx.Done():
		default:
		}
	}
	defer func() { obs.observer = previous }()
	return idx.Index(ctx, input)
}

// writeRepository writes repository metadata
func (idx *Indexer) writeRepository(ctx context.Context) error {
	repo := idx.repository()
	repos := models.NewRepositoryRepository(idx.db)
	if idx.config.UseTransactions {
		return repos.EnsureIdentity(ctx, repo)
	}
	existing, err := repos.GetByID(ctx, repo.RepoID)
	if err != nil {
		return err
	}
	if existing != nil && existing.Metadata["index_publication"] != nil {
		return fmt.Errorf("nontransactional indexing cannot overwrite a published generation")
	}
	return idx.writer.WriteRepository(ctx, repo)
}

func (idx *Indexer) repository() *models.Repository {
	return &models.Repository{
		RepoID:     idx.config.RepoID,
		Name:       idx.config.RepoName,
		URL:        idx.config.RepoURL,
		Branch:     idx.config.Branch,
		CommitHash: idx.config.CommitHash,
	}
}

func (idx *Indexer) validatePublication(input *schema.ParseOutput) error {
	if idx.config.CommitHash == "" {
		return nil
	}
	if len(idx.config.CommitHash) != 40 && len(idx.config.CommitHash) != 64 {
		return fmt.Errorf("commit_hash must be a full 40 or 64 character hexadecimal revision")
	}
	if _, err := hex.DecodeString(idx.config.CommitHash); err != nil {
		return fmt.Errorf("commit_hash must be hexadecimal: %w", err)
	}
	if !idx.config.UseTransactions || idx.config.Incremental || len(input.Files) == 0 {
		return fmt.Errorf("revision publication requires a nonempty full indexed manifest and transactional indexing; incremental is unsupported")
	}
	if input.Metadata.FailureCount > 0 {
		return fmt.Errorf("revision publication cannot replace the indexed manifest when parsing reported failed files")
	}
	idx.config.CommitHash = strings.ToLower(idx.config.CommitHash)
	return nil
}

func (idx *Indexer) prepareInput(ctx context.Context, input *schema.ParseOutput) (*schema.ParseOutput, error) {
	idx.manifestReceipt = nil
	if err := idx.validatePublication(input); err != nil {
		return nil, err
	}
	if idx.config.IdentityScheme == "" {
		idx.config.IdentityScheme = schema.LegacyIdentity
	}
	if manifest := input.SourceManifest; manifest != nil {
		if idx.config.IdentityScheme != schema.RepositoryIdentityV1 || idx.config.CommitHash == "" || !idx.config.UseTransactions || idx.config.Incremental {
			return nil, fmt.Errorf("Git content verification requires repo_v1 and a full transactional revision publication")
		}
		claims := make([]source.FileClaim, 0, len(input.Files))
		for _, file := range input.Files {
			claims = append(claims, source.FileClaim{Path: file.Path, Checksum: file.Checksum, Size: file.Size})
			validSpan := func(span schema.Span) bool {
				return span.StartByte >= 0 && span.EndByte >= span.StartByte && int64(span.EndByte) <= file.Size
			}
			for _, s := range file.Symbols {
				if !validSpan(s.Span) {
					return nil, fmt.Errorf("symbol span outside manifest bytes: %s", file.Path)
				}
			}
			for _, n := range file.Nodes {
				if !validSpan(n.Span) {
					return nil, fmt.Errorf("AST span outside manifest bytes: %s", file.Path)
				}
			}
		}
		receipt, err := manifest.Verify(ctx, idx.config.CommitHash, claims)
		if err != nil {
			return nil, fmt.Errorf("source manifest verification: %w", err)
		}
		idx.manifestReceipt = receipt
	}
	switch idx.config.IdentityScheme {
	case schema.LegacyIdentity:
		return input, nil
	case schema.RepositoryIdentityV1:
		if !idx.config.UseTransactions || idx.config.Incremental || len(input.Files) == 0 || input.Metadata.FailureCount > 0 {
			return nil, fmt.Errorf("repo_v1 requires a nonempty complete indexed manifest and transactional full replacement")
		}
		return schema.ScopeRepository(input, idx.config.RepoID)
	default:
		return nil, fmt.Errorf("unsupported identity_scheme: %s", idx.config.IdentityScheme)
	}
}

// filterChangedFiles filters files based on checksum for incremental indexing
func (idx *Indexer) filterChangedFiles(ctx context.Context, files []schema.File) []schema.File {
	fileRepo := models.NewFileRepository(idx.db)
	var changedFiles []schema.File

	for _, file := range files {
		// Check if file exists with same checksum
		existingFile, err := fileRepo.GetByID(ctx, file.FileID)
		if err != nil || existingFile == nil {
			// File doesn't exist, include it
			changedFiles = append(changedFiles, file)
			continue
		}

		// Check if checksum changed
		if existingFile.Checksum != file.Checksum {
			changedFiles = append(changedFiles, file)
		}
	}

	return changedFiles
}

// writeData writes files, symbols, nodes, and edges to database with streaming and optimization
func (idx *Indexer) writeData(ctx context.Context, files []schema.File, edges []schema.DependencyEdge) (*WriteResult, error) {
	result := &WriteResult{}

	if idx.config.UseTransactions {
		return idx.writeDataWithTransaction(ctx, files, edges)
	}

	// Optimize database for bulk inserts
	if err := idx.db.OptimizeForBulkInserts(ctx); err != nil {
		idx.logger.WarnWithFields("failed to optimize database for bulk inserts", LogField{Key: "error", Value: err})
	}
	defer func() {
		if err := idx.db.ResetOptimizations(ctx); err != nil {
			idx.logger.WarnWithFields("failed to reset database optimizations", LogField{Key: "error", Value: err})
		}
	}()

	// Write files with streaming
	filesResult, err := idx.writer.WriteFiles(ctx, idx.config.RepoID, files)
	if err != nil {
		return result, err
	}
	result.FilesProcessed = filesResult.FilesProcessed
	result.Errors = append(result.Errors, filesResult.Errors...)

	// Collect all symbols and nodes from files
	var allSymbols []schema.Symbol
	var allNodes []schema.ASTNode
	for _, file := range files {
		allSymbols = append(allSymbols, file.Symbols...)
		allNodes = append(allNodes, file.Nodes...)
	}

	// Write symbols with adaptive batch sizing
	batchSize := idx.batchOptimizer.GetBatchSize()
	symbolsResult, err := idx.writeSymbolsOptimized(ctx, allSymbols, batchSize)
	if err != nil {
		return result, err
	}
	result.SymbolsCreated = symbolsResult.SymbolsCreated
	result.Errors = append(result.Errors, symbolsResult.Errors...)

	// Write AST nodes with streaming (to handle large trees)
	nodesResult, err := idx.writeNodesStreaming(ctx, allNodes)
	if err != nil {
		return result, err
	}
	result.NodesCreated = nodesResult.NodesCreated
	result.Errors = append(result.Errors, nodesResult.Errors...)

	// Write edges
	edgesResult, err := idx.writer.WriteEdges(ctx, edges)
	if err != nil {
		return result, err
	}
	result.EdgesCreated = edgesResult.EdgesCreated
	result.Errors = append(result.Errors, edgesResult.Errors...)

	// Analyze tables after bulk insert
	if err := idx.db.AnalyzeTables(ctx); err != nil {
		idx.logger.WarnWithFields("failed to analyze tables", LogField{Key: "error", Value: err})
	}

	// Log memory stats
	memStats := idx.streamProcessor.GetMemoryStats()
	idx.logger.InfoWithFields("write operation completed",
		LogField{Key: "memory_pressure", Value: fmt.Sprintf("%.1f%%", memStats.MemoryPressure())},
		LogField{Key: "goroutine_pressure", Value: fmt.Sprintf("%.1f%%", memStats.GoroutinePressure())},
		LogField{Key: "batch_size", Value: idx.batchOptimizer.GetBatchSize()},
		LogField{Key: "avg_latency", Value: idx.batchOptimizer.GetAverageLatency()},
	)

	return result, nil
}

// writeDataWithTransaction writes all data within a single transaction
func (idx *Indexer) writeDataWithTransaction(ctx context.Context, files []schema.File, edges []schema.DependencyEdge) (*WriteResult, error) {
	result := &WriteResult{}

	// Begin transaction
	tx, err := idx.writer.BeginTx(ctx)
	if err != nil {
		return result, fmt.Errorf("failed to begin transaction: %w", err)
	}
	// Rollback is harmless after Commit and also covers errors returned through
	// local variables (for example stale-file cleanup failures).
	defer tx.Rollback()

	// Convert and write files
	fileRepo := models.NewFileRepository(idx.db)
	modelFiles := make([]*models.File, 0, len(files))
	for _, file := range files {
		modelFile := &models.File{
			FileID:   file.FileID,
			RepoID:   idx.config.RepoID,
			Path:     file.Path,
			Language: file.Language,
			Size:     file.Size,
			Checksum: file.Checksum,
		}
		modelFiles = append(modelFiles, modelFile)
	}

	if len(modelFiles) > 0 {
		if err := fileRepo.CheckOwnershipTx(ctx, tx, idx.config.RepoID, modelFiles); err != nil {
			return result, err
		}
		// Delete-then-insert：先删同 (repo_id, path) 的旧文件行（级联清理
		// symbols/ast_nodes/edges，vectors 手动清理），再插入新数据。
		// fileID 由 path+checksum 派生，内容变化即产生新 fileID；若不先删旧行，
		// 新 fileID 的 symbols 插入会违反 file_id 外键导致整个事务回滚——
		// 这正是"文件修改后二次索引失败"的根因。
		paths := make([]string, 0, len(modelFiles))
		for _, f := range modelFiles {
			paths = append(paths, f.Path)
		}
		var deleted int64
		delErr := observeStage(ctx, "old_data", "paths", len(paths), func() error {
			var cleanupErr error
			if idx.config.CommitHash != "" || idx.config.IdentityScheme == schema.RepositoryIdentityV1 {
				deleted, cleanupErr = fileRepo.DeleteByRepoTx(ctx, tx, idx.config.RepoID, schema.ExternalFileID)
			} else {
				deleted, cleanupErr = fileRepo.DeleteByRepoAndPathsTx(ctx, tx, idx.config.RepoID, paths)
			}
			return cleanupErr
		})
		if delErr != nil {
			return result, fmt.Errorf("failed to clean stale files: %w", delErr)
		}
		if deleted > 0 {
			idx.logger.InfoWithFields("removed stale files before re-insert",
				LogField{Key: "deleted_files", Value: deleted},
			)
		}

		err = observeStage(ctx, "files", "files", len(modelFiles), func() error { return fileRepo.BatchCreateTx(ctx, tx, modelFiles) })
		if err != nil {
			return result, fmt.Errorf("failed to write files: %w", err)
		}
		result.FilesProcessed = len(modelFiles)
	}

	// Collect all symbols and nodes
	var allSymbols []schema.Symbol
	var allNodes []schema.ASTNode
	for _, file := range files {
		allSymbols = append(allSymbols, file.Symbols...)
		allNodes = append(allNodes, file.Nodes...)
	}

	// Convert and write symbols
	symbolRepo := models.NewSymbolRepository(idx.db)
	modelSymbols := make([]*models.Symbol, 0, len(allSymbols))
	for _, symbol := range allSymbols {
		modelSymbol := &models.Symbol{
			SymbolID:        symbol.SymbolID,
			FileID:          symbol.FileID,
			Name:            symbol.Name,
			Kind:            string(symbol.Kind),
			Signature:       symbol.Signature,
			StartLine:       symbol.Span.StartLine,
			EndLine:         symbol.Span.EndLine,
			StartByte:       symbol.Span.StartByte,
			EndByte:         symbol.Span.EndByte,
			Docstring:       symbol.Docstring,
			SemanticSummary: symbol.SemanticSummary,
		}
		modelSymbols = append(modelSymbols, modelSymbol)
	}

	if len(modelSymbols) > 0 {
		err = observeStage(ctx, "symbols", "symbols", len(modelSymbols), func() error { return symbolRepo.BatchCreateTx(ctx, tx, modelSymbols) })
		if err != nil {
			return result, fmt.Errorf("failed to write symbols: %w", err)
		}
		result.SymbolsCreated = len(modelSymbols)
	}

	// Convert and write AST nodes
	conversionStage := StartStage(ctx, "ast_convert", "nodes", len(allNodes))
	astNodeRepo := models.NewASTNodeRepository(idx.db)
	modelNodes := make([]*models.ASTNode, 0, len(allNodes))
	for _, node := range allNodes {
		var parentID *string
		if node.ParentID != "" {
			parentID = &node.ParentID
		}

		modelNode := &models.ASTNode{
			NodeID:     node.NodeID,
			FileID:     node.FileID,
			Type:       node.Type,
			ParentID:   parentID,
			StartLine:  node.Span.StartLine,
			EndLine:    node.Span.EndLine,
			StartByte:  node.Span.StartByte,
			EndByte:    node.Span.EndByte,
			Text:       node.Text,
			Attributes: node.Attributes,
		}
		modelNodes = append(modelNodes, modelNode)
	}

	conversionStage.Finish(nil, len(modelNodes), 0)
	if len(modelNodes) > 0 {
		astStage := StartStage(ctx, "ast_write", "nodes", len(modelNodes))
		err = astNodeRepo.BatchCreateTxWithProgress(ctx, tx, modelNodes, astStage.Progress)
		astStage.Finish(err, astStage.processed, 0)
		if err != nil {
			return result, fmt.Errorf("failed to write AST nodes: %w", err)
		}
		result.NodesCreated = len(modelNodes)
	}

	// Convert and write edges
	edgeRepo := models.NewEdgeRepository(idx.db)
	modelEdges := make([]*models.Edge, 0, len(edges))
	for _, edge := range edges {
		var targetID *string
		if edge.TargetID != "" {
			targetID = &edge.TargetID
		}

		var targetFile *string
		if edge.TargetFile != "" {
			targetFile = &edge.TargetFile
		}

		var targetModule *string
		if edge.TargetModule != "" {
			targetModule = &edge.TargetModule
		}

		modelEdge := &models.Edge{
			EdgeID:       edge.EdgeID,
			SourceID:     edge.SourceID,
			TargetID:     targetID,
			EdgeType:     string(edge.EdgeType),
			SourceFile:   edge.SourceFile,
			TargetFile:   targetFile,
			TargetModule: targetModule,
		}
		modelEdges = append(modelEdges, modelEdge)
	}

	if len(modelEdges) > 0 {
		err = observeStage(ctx, "edges", "edges", len(modelEdges), func() error { return edgeRepo.BatchCreateTx(ctx, tx, modelEdges) })
		if err != nil {
			return result, fmt.Errorf("failed to write edges: %w", err)
		}
		result.EdgesCreated = len(modelEdges)
	}

	publication, err := models.NewRepositoryRepository(idx.db).PublishIndexTx(ctx, tx, idx.repository(), idx.config.IdentityScheme, idx.manifestReceipt)
	if err != nil {
		return result, fmt.Errorf("failed to publish structure: %w", err)
	}

	// Commit transaction
	commitStage := StartStage(ctx, "commit", "transactions", 1)
	err = tx.Commit()
	if err != nil {
		commitStage.Finish(err, 0, 0)
		return result, fmt.Errorf("failed to commit transaction: %w", err)
	}
	commitStage.Finish(nil, 1, 1)
	result.Publication = publication

	return result, nil
}

// generateEmbeddings generates vector embeddings for symbols
func (idx *Indexer) generateEmbeddings(ctx context.Context, files []schema.File) *EmbedResult {
	result := &EmbedResult{}

	// Collect all symbols
	var allSymbols []schema.Symbol
	for _, file := range files {
		allSymbols = append(allSymbols, file.Symbols...)
	}

	if len(allSymbols) == 0 {
		return result
	}

	// Process symbols in parallel batches
	if idx.config.WorkerCount > 1 {
		return idx.generateEmbeddingsParallel(ctx, allSymbols)
	}

	// Sequential processing
	embedResult, err := idx.embedder.EmbedSymbols(ctx, allSymbols)
	if err != nil {
		result.Errors = append(result.Errors, EmbedError{
			Message: err.Error(),
		})
	} else {
		result.VectorsCreated = embedResult.VectorsCreated
		result.Errors = append(result.Errors, embedResult.Errors...)
	}

	return result
}

// generateEmbeddingsParallel generates embeddings using parallel workers
func (idx *Indexer) generateEmbeddingsParallel(ctx context.Context, symbols []schema.Symbol) *EmbedResult {
	result := &EmbedResult{}
	var mu sync.Mutex
	var wg sync.WaitGroup

	// Calculate batch size per worker
	batchSize := (len(symbols) + idx.config.WorkerCount - 1) / idx.config.WorkerCount

	// Process in parallel
	for i := 0; i < idx.config.WorkerCount; i++ {
		start := i * batchSize
		if start >= len(symbols) {
			break
		}
		end := start + batchSize
		if end > len(symbols) {
			end = len(symbols)
		}

		wg.Add(1)
		go func(batch []schema.Symbol) {
			defer wg.Done()

			embedResult, err := idx.embedder.EmbedSymbols(ctx, batch)

			mu.Lock()
			defer mu.Unlock()

			if err != nil {
				result.Errors = append(result.Errors, EmbedError{
					Message: err.Error(),
				})
			} else {
				result.VectorsCreated += embedResult.VectorsCreated
				result.Errors = append(result.Errors, embedResult.Errors...)
			}
		}(symbols[start:end])
	}

	wg.Wait()
	return result
}

// IndexProgress represents progress information during indexing
type IndexProgress struct {
	Stage          string  `json:"stage"`
	Progress       float64 `json:"progress"`
	TotalFiles     int     `json:"total_files,omitempty"`
	FilesProcessed int     `json:"files_processed,omitempty"`
	Message        string  `json:"message"`
	Error          bool    `json:"error,omitempty"`
}

// convertErrors converts internal errors to IndexerError format
func convertErrors(errors []error) []*IndexerError {
	var result []*IndexerError
	for _, err := range errors {
		if indexerErr, ok := err.(*IndexerError); ok {
			result = append(result, indexerErr)
		} else {
			result = append(result, &IndexerError{
				Type:      "unknown",
				Message:   err.Error(),
				Retryable: false,
			})
		}
	}
	return result
}

// writeSymbolsOptimized writes symbols with adaptive batch sizing
func (idx *Indexer) writeSymbolsOptimized(ctx context.Context, symbols []schema.Symbol, batchSize int) (*WriteResult, error) {
	result := &WriteResult{}

	if len(symbols) == 0 {
		return result, nil
	}

	// Convert schema symbols to model symbols
	modelSymbols := make([]*models.Symbol, 0, len(symbols))
	for _, symbol := range symbols {
		modelSymbol := &models.Symbol{
			SymbolID:        symbol.SymbolID,
			FileID:          symbol.FileID,
			Name:            symbol.Name,
			Kind:            string(symbol.Kind),
			Signature:       symbol.Signature,
			StartLine:       symbol.Span.StartLine,
			EndLine:         symbol.Span.EndLine,
			StartByte:       symbol.Span.StartByte,
			EndByte:         symbol.Span.EndByte,
			Docstring:       symbol.Docstring,
			SemanticSummary: symbol.SemanticSummary,
		}
		modelSymbols = append(modelSymbols, modelSymbol)
	}

	// Process symbols in adaptive batches
	symbolRepo := models.NewSymbolRepository(idx.db)
	for i := 0; i < len(modelSymbols); i += batchSize {
		// 顶部检查 ctx：BatchCreate 内部虽透传 ctx，但顶部显式检查可让取消/超时
		// 在一个 batch 边界即响应，避免等下一个 BatchCreate 才发现。
		if err := ctx.Err(); err != nil {
			return result, fmt.Errorf("write symbols cancelled before batch %d: %w", i/batchSize, err)
		}
		end := i + batchSize
		if end > len(modelSymbols) {
			end = len(modelSymbols)
		}

		batch := modelSymbols[i:end]
		startTime := time.Now()

		err := symbolRepo.BatchCreate(ctx, batch)
		latency := time.Since(startTime)

		// Record latency for adaptive batch sizing
		idx.batchOptimizer.RecordLatency(latency)

		if err != nil {
			result.Errors = append(result.Errors, WriteError{
				EntityType: "symbols_batch",
				EntityID:   fmt.Sprintf("batch_%d", i/batchSize),
				Message:    err.Error(),
				Retryable:  false,
			})
		} else {
			result.SymbolsCreated += len(batch)
		}

		// Update batch size for next iteration
		batchSize = idx.batchOptimizer.GetBatchSize()
	}

	return result, nil
}

// writeNodesStreaming writes AST nodes using streaming to handle large trees
func (idx *Indexer) writeNodesStreaming(ctx context.Context, nodes []schema.ASTNode) (*WriteResult, error) {
	result := &WriteResult{}

	if len(nodes) == 0 {
		return result, nil
	}

	// Use stream processor to handle large AST trees
	err := idx.streamProcessor.StreamASTNodes(ctx, nodes, idx.config.BatchSize, func(ctx context.Context, batch []schema.ASTNode) error {
		// Convert schema nodes to model nodes
		modelNodes := make([]*models.ASTNode, 0, len(batch))
		for _, node := range batch {
			var parentID *string
			if node.ParentID != "" {
				parentID = &node.ParentID
			}

			modelNode := &models.ASTNode{
				NodeID:     node.NodeID,
				FileID:     node.FileID,
				Type:       node.Type,
				ParentID:   parentID,
				StartLine:  node.Span.StartLine,
				EndLine:    node.Span.EndLine,
				StartByte:  node.Span.StartByte,
				EndByte:    node.Span.EndByte,
				Text:       node.Text,
				Attributes: node.Attributes,
			}
			modelNodes = append(modelNodes, modelNode)
		}

		// Write batch
		astNodeRepo := models.NewASTNodeRepository(idx.db)
		if err := astNodeRepo.BatchCreate(ctx, modelNodes); err != nil {
			return err
		}

		result.NodesCreated += len(modelNodes)
		return nil
	})

	if err != nil {
		result.Errors = append(result.Errors, WriteError{
			EntityType: "ast_nodes_streaming",
			Message:    err.Error(),
			Retryable:  false,
		})
		return result, err
	}

	return result, nil
}

// GetPerformanceStats returns performance statistics for the indexer
func (idx *Indexer) GetPerformanceStats() map[string]interface{} {
	memStats := idx.streamProcessor.GetMemoryStats()
	batchStats := BatchStats{
		CurrentBatchSize: idx.batchOptimizer.GetBatchSize(),
		AverageLatency:   idx.batchOptimizer.GetAverageLatency(),
	}
	poolStats := idx.db.GetPoolStats()

	return map[string]interface{}{
		"memory": map[string]interface{}{
			"current_mb":       memStats.CurrentMemoryMB,
			"max_mb":           memStats.MaxMemoryMB,
			"pressure_percent": memStats.MemoryPressure(),
		},
		"goroutines": map[string]interface{}{
			"active":           memStats.ActiveGoroutines,
			"max":              memStats.MaxGoroutines,
			"pressure_percent": memStats.GoroutinePressure(),
		},
		"batch": map[string]interface{}{
			"current_size":       batchStats.CurrentBatchSize,
			"average_latency_ms": batchStats.AverageLatency.Milliseconds(),
		},
		"connection_pool": map[string]interface{}{
			"open_connections":    poolStats.OpenConnections,
			"in_use":              poolStats.InUse,
			"idle":                poolStats.Idle,
			"wait_count":          poolStats.WaitCount,
			"wait_duration_ms":    poolStats.WaitDuration.Milliseconds(),
			"max_idle_closed":     poolStats.MaxIdleClosed,
			"max_lifetime_closed": poolStats.MaxLifetimeClosed,
		},
	}
}

// ensureExternalFile creates the special external file if it doesn't exist
func (idx *Indexer) ensureExternalFile(ctx context.Context) error {
	if idx.db == nil {
		// 测试环境（db 未注入，走 fake executor）下跳过；
		// 外部文件会在真实写入路径中按需创建。
		return nil
	}
	fileRepo := models.NewFileRepository(idx.db)

	// Check if external file exists
	existing, err := fileRepo.GetByID(ctx, schema.ExternalFileID)
	if err != nil {
		return fmt.Errorf("failed to check for external file: %w", err)
	}

	if existing == nil {
		// Create external file
		externalFile := &models.File{
			FileID:   schema.ExternalFileID,
			RepoID:   idx.config.RepoID,
			Path:     schema.ExternalFilePath,
			Language: "external",
			Size:     0,
			Checksum: "external",
		}
		if err := fileRepo.Create(ctx, externalFile); err != nil {
			return fmt.Errorf("failed to create external file: %w", err)
		}
		idx.logger.InfoWithFields("created external file",
			LogField{Key: "file_id", Value: schema.ExternalFileID},
			LogField{Key: "repo_id", Value: idx.config.RepoID},
		)
	}

	return nil
}
