package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/yourtionguo/CodeAtlas/internal/indexer"
	"github.com/yourtionguo/CodeAtlas/internal/qa"
	"github.com/yourtionguo/CodeAtlas/internal/retrieval"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

// QAHandler handles QA endpoints.
type QAHandler struct {
	db         *models.DB
	embedder   indexer.Embedder
	qaService  qa.Service
	vectorRepo *models.VectorRepository // 给 chunks 端点用
}

// NewQAHandler creates a QA handler. 组装真实依赖（与 NewSearchHandler 的组装方式一致）。
// embedderConfig 用 *EmbedderConfig（handlers 包 alias），与 NewSearchHandler 保持一致。
func NewQAHandler(db *models.DB, embedderConfig *EmbedderConfig) *QAHandler {
	vectorRepo := models.NewVectorRepository(db)
	edgeRepo := models.NewEdgeRepository(db)
	// 与 NewSearchHandler 一致：nil config 退回默认配置
	if embedderConfig == nil {
		embedderConfig = indexer.DefaultEmbedderConfig()
	}
	emb := indexer.NewOpenAIEmbedder(embedderConfig, vectorRepo)
	retriever := retrieval.NewHybridRetriever(vectorRepo, edgeRepo, emb, retrieval.DefaultHybridRetrieverConfig())
	sf := &vectorSourceFetcher{vr: vectorRepo}
	return &QAHandler{
		db: db, embedder: emb,
		qaService:  qa.NewService(retriever, sf, qa.DefaultPromptBuildOptions()),
		vectorRepo: vectorRepo,
	}
}

// NewQAHandlerWithService creates a QA handler with an injected qa.Service
// and VectorRepository, 方便测试注入 mock（无需真实 DB）。
func NewQAHandlerWithService(svc qa.Service, vr *models.VectorRepository) *QAHandler {
	return &QAHandler{
		qaService:  svc,
		vectorRepo: vr,
	}
}

// vectorSourceFetcher 把 VectorRepository 适配成 qa.SourceFetcher。
type vectorSourceFetcher struct {
	vr *models.VectorRepository
}

func (f *vectorSourceFetcher) GetByVectorIDs(ctx context.Context, ids []string) (map[string]string, error) {
	vectors, err := f.vr.GetByVectorIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(vectors))
	for _, v := range vectors {
		m[v.VectorID] = v.Content
	}
	return m, nil
}

// askRequestBody 是 POST /api/v1/qa 的请求体。
type askRequestBody struct {
	Scopes        []source.ReadScope `json:"scopes,omitempty"`
	Query         string             `json:"query" binding:"required"`
	RepoIDs       []string           `json:"repo_ids,omitempty"`
	Language      string             `json:"language,omitempty"`
	Kind          []string           `json:"kind,omitempty"`
	Mode          string             `json:"mode,omitempty"`
	Limit         int                `json:"limit,omitempty"`
	IncludeSource bool               `json:"include_source,omitempty"`
	ExpandCallers *bool              `json:"expand_callers,omitempty"` // 指针区分"未传"(nil→默认true)和"传false"
	ExpandCallees *bool              `json:"expand_callees,omitempty"`
}

// Ask handles POST /api/v1/qa
func (h *QAHandler) Ask(c *gin.Context) {
	var body askRequestBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body", "details": err.Error()})
		return
	}

	// 三态处理：ExpandCallers/Callees 未传时默认 true
	expandCallers := true
	if body.ExpandCallers != nil {
		expandCallers = *body.ExpandCallers
	}
	expandCallees := true
	if body.ExpandCallees != nil {
		expandCallees = *body.ExpandCallees
	}

	req := qa.AskRequest{
		Query:         body.Query,
		RepoIDs:       body.RepoIDs,
		Language:      body.Language,
		Kind:          body.Kind,
		Mode:          body.Mode,
		Limit:         body.Limit,
		IncludeSource: body.IncludeSource,
		ExpandCallers: expandCallers,
		ExpandCallees: expandCallees,
	}

	ctx := c.Request.Context()
	var resp *qa.AskResponse
	var err error
	if body.Scopes != nil {
		req.RepoIDs, err = scopedRepoIDs(body.Scopes, body.RepoIDs)
		if err != nil || h.db == nil || h.embedder == nil {
			scopedReadError(c, models.ErrInvalidScope)
			return
		}
		ctx, err = retrieval.PrepareEmbedding(ctx, h.embedder, body.Query, body.Mode)
		if err != nil {
			internalError(c, "Failed to generate embedding", err)
			return
		}
		err = h.db.WithReadScopes(ctx, body.Scopes, func(readCtx context.Context, _ map[string]*models.IndexPublication) error {
			resp, err = h.qaService.Ask(readCtx, req)
			if resp != nil {
				resp.Scopes = source.Scopes(readCtx)
			}
			return err
		})
	} else {
		resp, err = h.qaService.Ask(ctx, req)
	}
	if err != nil {
		if body.Scopes != nil {
			scopedReadError(c, err)
			return
		}
		internalError(c, "QA failed", err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// GetChunks handles GET /api/v1/qa/chunks?ids=id1,id2
func (h *QAHandler) GetChunks(c *gin.Context) {
	idsParam := c.Query("ids")
	if idsParam == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ids parameter required"})
		return
	}
	ids := strings.Split(idsParam, ",")
	if len(ids) > 50 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "too many ids, max 50"})
		return
	}

	vectors, err := h.vectorRepo.GetByVectorIDs(c.Request.Context(), ids)
	if err != nil {
		internalError(c, "failed to fetch chunks", err)
		return
	}

	chunks := make([]chunkJSON, 0, len(vectors))
	for _, v := range vectors {
		kind := ""
		if source.IsScoped(c.Request.Context()) {
			kind = "embedding_text"
		}
		chunks = append(chunks, chunkJSON{
			ContentKind: kind,
			ChunkID:     v.VectorID,
			SymbolID:    v.EntityID,
			Content:     v.Content,
		})
	}
	c.JSON(http.StatusOK, gin.H{"chunks": chunks})
}

type chunkJSON struct {
	ContentKind string `json:"content_kind,omitempty"`
	ChunkID     string `json:"chunk_id"`
	SymbolID    string `json:"symbol_id"`
	Content     string `json:"content"`
}
