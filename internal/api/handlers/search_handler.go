package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yourtionguo/CodeAtlas/internal/indexer"
	"github.com/yourtionguo/CodeAtlas/internal/retrieval"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

// EmbedderConfig is an alias for indexer.EmbedderConfig for easier imports
type EmbedderConfig = indexer.EmbedderConfig

// SearchHandler handles search operations
type SearchHandler struct {
	db         *models.DB
	vectorRepo *models.VectorRepository
	symbolRepo *models.SymbolRepository
	fileRepo   *models.FileRepository
	embedder   indexer.Embedder
}

// NewSearchHandler creates a new search handler with embedder configuration
func NewSearchHandler(db *models.DB, embedderConfig *EmbedderConfig) *SearchHandler {
	// Use default config if none provided
	if embedderConfig == nil {
		embedderConfig = indexer.DefaultEmbedderConfig()
	}

	return &SearchHandler{
		db:         db,
		vectorRepo: models.NewVectorRepository(db),
		symbolRepo: models.NewSymbolRepository(db),
		fileRepo:   models.NewFileRepository(db),
		embedder:   indexer.NewOpenAIEmbedder(embedderConfig, models.NewVectorRepository(db)),
	}
}

// NewSearchHandlerWithEmbedder creates a new search handler with custom embedder
func NewSearchHandlerWithEmbedder(db *models.DB, embedder indexer.Embedder) *SearchHandler {
	return &SearchHandler{
		db:         db,
		vectorRepo: models.NewVectorRepository(db),
		symbolRepo: models.NewSymbolRepository(db),
		fileRepo:   models.NewFileRepository(db),
		embedder:   embedder,
	}
}

// SearchRequest represents the request body for POST /api/v1/search
type SearchRequest struct {
	Scopes   []source.ReadScope `json:"scopes,omitempty"`
	Query    string             `json:"query" binding:"required"`
	RepoIDs  []string           `json:"repo_ids,omitempty"`
	Language string             `json:"language,omitempty"`
	Kind     []string           `json:"kind,omitempty"`
	Limit    int                `json:"limit,omitempty"`
	// Mode 控制检索策略：vector（纯向量）、keyword（纯关键词）、hybrid（混合重排）。
	// 默认 hybrid。hybrid 适合自然语言提问，keyword 适合精确符号名查找。
	Mode string `json:"mode,omitempty"`
}

// SearchResponse represents the response for POST /api/v1/search
type SearchResponse struct {
	Scopes  []source.ReadScope `json:"scopes,omitempty"`
	Results []SearchResult     `json:"results"`
	Total   int                `json:"total"`
}

// SearchResult represents a single search result
type SearchResult struct {
	SourceRef  *source.Ref `json:"source_ref,omitempty"`
	SymbolID   string      `json:"symbol_id"`
	Name       string      `json:"name"`
	Kind       string      `json:"kind"`
	Signature  string      `json:"signature"`
	FilePath   string      `json:"file_path"`
	Docstring  string      `json:"docstring,omitempty"`
	Similarity float64     `json:"similarity"`
}

// maxSearchLimit 限制单次检索返回数上限，防止 limit: 1000000 之类请求
// 拉取海量向量数据。
const maxSearchLimit = 100

// validSearchModes 是 mode 参数白名单。非法值（如拼写错误 "vecor"）
// 直接返回 400，而不是静默落入 hybrid 让调用方无从察觉。
var validSearchModes = map[string]bool{"vector": true, "keyword": true, "hybrid": true}

// Search handles POST /api/v1/search
func (h *SearchHandler) Search(c *gin.Context) {
	var req SearchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request body",
			"details": err.Error(),
		})
		return
	}

	// limit 边界：<=0 用默认值，超过上限截断。负数若透传到 SQL，
	// PostgreSQL 会对 LIMIT 报错并返回 500。
	if req.Limit <= 0 {
		req.Limit = 10
	}
	if req.Limit > maxSearchLimit {
		req.Limit = maxSearchLimit
	}

	// mode 默认 hybrid：向量召回（语义）+ 关键词召回（精确符号名）+ 重排。
	// keyword 模式跳过 embedding 生成，适合精确符号查找且省一次 API 调用。
	mode := req.Mode
	if mode == "" {
		mode = "hybrid"
	}
	if !validSearchModes[mode] {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid mode",
			"details": fmt.Sprintf("mode must be one of vector, keyword, hybrid (got %q)", mode),
		})
		return
	}

	ctx := c.Request.Context()
	var response *SearchResponse
	var err error
	if req.Scopes != nil {
		req.RepoIDs, err = scopedRepoIDs(req.Scopes, req.RepoIDs)
		if err != nil || h.db == nil {
			scopedReadError(c, models.ErrInvalidScope)
			return
		}
		ctx, err = retrieval.PrepareEmbedding(ctx, h.embedder, req.Query, mode)
		if err != nil {
			internalError(c, "Failed to generate embedding", err)
			return
		}
		err = h.db.WithReadScopes(ctx, req.Scopes, func(readCtx context.Context, _ map[string]*models.IndexPublication) error {
			response, err = h.search(readCtx, req, mode)
			return err
		})
	} else {
		response, err = h.search(ctx, req, mode)
	}
	if err != nil {
		var operation *searchFailure
		if errors.As(err, &operation) {
			internalError(c, operation.message, operation.cause)
		} else {
			scopedReadError(c, err)
		}
		return
	}
	c.JSON(http.StatusOK, response)
}

type searchFailure struct {
	message string
	cause   error
}

func (e *searchFailure) Error() string { return e.message + ": " + e.cause.Error() }
func (e *searchFailure) Unwrap() error { return e.cause }

func (h *SearchHandler) search(ctx context.Context, req SearchRequest, mode string) (*SearchResponse, error) {

	// 构建检索过滤：kind/language/repo 全部下沉到 SQL（JOIN symbols/files），
	// 过滤在 LIMIT 前应用，保证返回数满 limit。
	filters := models.VectorSearchFilters{
		EntityType:  "symbol",
		Limit:       req.Limit,
		Kind:        req.Kind,
		Language:    req.Language,
		RepoIDs:     req.RepoIDs,
		WithDetails: true, // JOIN 顺带返回 name/kind/signature/docstring/file_path/language/repo
	}

	// 按 mode 分发到不同检索路径
	var hybridResults []*models.HybridSearchResult
	switch mode {
	case "keyword":
		// 纯关键词召回（无需 embedding）
		kwResults, err := h.vectorRepo.KeywordSearch(ctx, req.Query, filters)
		if err != nil {
			return nil, &searchFailure{message: "Failed to perform keyword search", cause: err}
		}
		// ts_rank 原始量纲不可控（可能远大于 1），除以本批 max 归一化到 [0,1]，
		// 与 vector / hybrid 模式保持相似度同量纲（响应字段语义一致）。
		kwMax := 0.0
		for _, kw := range kwResults {
			if kw.Similarity > kwMax {
				kwMax = kw.Similarity
			}
		}
		hybridResults = make([]*models.HybridSearchResult, 0, len(kwResults))
		for _, kw := range kwResults {
			score := kw.Similarity
			if kwMax > 0 {
				score /= kwMax
			}
			kw.Similarity = score // 写回，使响应直接读到归一化后的值
			hybridResults = append(hybridResults, &models.HybridSearchResult{
				VectorSearchResult: *kw, KeywordScore: score,
			})
		}
	case "vector":
		// 纯向量召回
		embedding, err := retrieval.QueryEmbedding(ctx, h.embedder, req.Query)
		if err != nil {
			return nil, &searchFailure{message: "Failed to generate embedding", cause: err}
		}
		vecResults, err := h.vectorRepo.SimilaritySearchWithFilters(ctx, embedding, filters)
		if err != nil {
			return nil, &searchFailure{message: "Failed to perform semantic search", cause: err}
		}
		hybridResults = make([]*models.HybridSearchResult, 0, len(vecResults))
		for _, v := range vecResults {
			hybridResults = append(hybridResults, &models.HybridSearchResult{
				VectorSearchResult: *v, VectorScore: v.Similarity,
			})
		}
	default:
		// hybrid：向量 + 关键词 + 重排（默认）
		embedding, err := retrieval.QueryEmbedding(ctx, h.embedder, req.Query)
		if err != nil {
			return nil, &searchFailure{message: "Failed to generate embedding", cause: err}
		}
		// 权重：向量为主 0.7，关键词为辅 0.3
		hybridResults, err = h.vectorRepo.HybridSearch(ctx, req.Query, embedding, filters, 0.7, 0.3)
		if err != nil {
			return nil, &searchFailure{message: "Failed to perform hybrid search", cause: err}
		}
	}

	// 构造响应（检索已 JOIN 返回全部所需详情）
	results := make([]SearchResult, 0, len(hybridResults))
	for _, h := range hybridResults {
		results = append(results, SearchResult{
			SymbolID:   h.EntityID,
			Name:       h.Name,
			Kind:       h.Kind,
			Signature:  h.Signature,
			FilePath:   h.FilePath,
			Docstring:  h.Docstring,
			Similarity: h.Similarity,
		})
	}

	response := SearchResponse{
		Results: results,
		Total:   len(results),
	}

	if source.IsScoped(ctx) {
		ids := make([]string, 0, len(results))
		for _, result := range results {
			ids = append(ids, result.SymbolID)
		}
		refs, err := models.ResolveScopedSourceRefs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for i := range response.Results {
			response.Results[i].SourceRef = refs[response.Results[i].SymbolID]
		}
		response.Scopes = source.Scopes(ctx)
	}
	return &response, nil
}
