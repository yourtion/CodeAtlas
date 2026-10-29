package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/api/handlers"
	"github.com/yourtionguo/CodeAtlas/internal/api/middleware"
	"github.com/yourtionguo/CodeAtlas/internal/utils"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

// ServerConfig holds server configuration
type ServerConfig struct {
	EnableAuth     bool
	AuthTokens     []string
	CORSOrigins    []string
	EmbedderConfig *handlers.EmbedderConfig
}

// Server represents the API server
type Server struct {
	db                  *models.DB
	config              *ServerConfig
	repoRepository      *models.RepositoryRepository
	fileRepository      *models.FileRepository
	indexHandler        *handlers.IndexHandler
	repoHandler         *handlers.RepositoryHandler
	searchHandler       *handlers.SearchHandler
	relationshipHandler *handlers.RelationshipHandler
	qaHandler           *handlers.QAHandler
}

// NewServer creates a new API server
func NewServer(db *models.DB, config *ServerConfig) *Server {
	if config == nil {
		config = &ServerConfig{
			EnableAuth:  false,
			AuthTokens:  []string{},
			CORSOrigins: []string{"*"},
		}
	}

	return &Server{
		db:                  db,
		config:              config,
		repoRepository:      models.NewRepositoryRepository(db),
		fileRepository:      models.NewFileRepository(db),
		indexHandler:        handlers.NewIndexHandler(db, config.EmbedderConfig),
		repoHandler:         handlers.NewRepositoryHandler(db),
		searchHandler:       handlers.NewSearchHandler(db, config.EmbedderConfig),
		relationshipHandler: handlers.NewRelationshipHandler(db),
		qaHandler:           handlers.NewQAHandler(db, config.EmbedderConfig),
	}
}

// SetupRouter creates and configures the Gin router with all middleware and routes
func (s *Server) SetupRouter() *gin.Engine {
	// Create router
	r := gin.New()

	// Add recovery middleware
	r.Use(gin.Recovery())

	// Add logging middleware
	r.Use(middleware.Logging())

	// Limit request body size. Gin 默认不限制 body，超大请求会耗尽内存。
	r.Use(limitBodySize(maxRequestBodyBytes))

	// Add CORS middleware
	corsConfig := middleware.NewCORSConfig(s.config.CORSOrigins)
	r.Use(middleware.CORS(corsConfig))

	// Add authentication middleware
	authConfig := middleware.NewAuthConfig(s.config.EnableAuth, s.config.AuthTokens)
	r.Use(middleware.Auth(authConfig))

	// Register routes
	s.RegisterRoutes(r)

	return r
}

// RegisterRoutes registers all API routes
func (s *Server) RegisterRoutes(r *gin.Engine) {
	// Health check endpoint (no auth required)
	r.GET("/health", s.healthCheck)

	// API v1 routes
	v1 := r.Group("/api/v1")
	{
		// Index endpoint
		v1.POST("/index", s.indexHandler.Index)

		// Repository endpoints
		v1.GET("/repositories", s.repoHandler.GetAll)
		v1.GET("/repositories/:id", s.repoHandler.GetByID)
		v1.GET("/repositories/:id/files", s.repoHandler.GetFiles)
		v1.POST("/repositories", s.createRepository)

		// Search endpoint
		v1.POST("/search", s.searchHandler.Search)

		// Relationship endpoints
		v1.GET("/symbols/:id/callers", handlers.OptionalScope(s.db, s.relationshipHandler.GetCallers, true))
		v1.GET("/symbols/:id/callees", handlers.OptionalScope(s.db, s.relationshipHandler.GetCallees, true))
		v1.GET("/symbols/:id/dependencies", handlers.OptionalScope(s.db, s.relationshipHandler.GetDependencies, true))
		// Transitive (multi-hop) relationship endpoints
		v1.GET("/symbols/:id/transitive-callers", handlers.OptionalScope(s.db, s.relationshipHandler.GetTransitiveCallers, true))
		v1.GET("/symbols/:id/transitive-callees", handlers.OptionalScope(s.db, s.relationshipHandler.GetTransitiveCallees, true))
		v1.GET("/files/:id/symbols", s.relationshipHandler.GetFileSymbols)

		// File endpoints
		v1.POST("/files", s.createFile)

		// QA endpoints
		v1.POST("/qa", s.qaHandler.Ask)
		v1.GET("/qa/chunks", handlers.OptionalScope(s.db, s.qaHandler.GetChunks, false))
	}
}

// maxRequestBodyBytes 限制单请求体大小（512MB）。索引端点的 parse_output JSON
// 随仓库规模增长（AST 节点全量序列化），需要足够大；但无上限会被异常客户端撑爆内存。
const maxRequestBodyBytes = 512 << 20

// limitBodySize caps the request body at limit bytes
func limitBodySize(limit int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}

// healthCheck handles health check requests
func (s *Server) healthCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":  "ok",
		"message": "CodeAtlas API server is running",
	})
}

// createRepository handles repository creation.
// 幂等：重名仓库直接返回已有记录（200），配合 CLI upload 的重复上传场景——
// repositories.name 有唯一约束，直接 Create 会在二次上传时撞约束报 500。
func (s *Server) createRepository(c *gin.Context) {
	var req struct {
		Name   string `json:"name" binding:"required"`
		URL    string `json:"url"`
		Branch string `json:"branch"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()

	if existing, err := s.repoRepository.GetByName(ctx, req.Name); err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create repository"})
		return
	} else if existing != nil {
		c.JSON(http.StatusOK, existing)
		return
	}

	if req.Branch == "" {
		req.Branch = "main"
	}

	repo := &models.Repository{
		RepoID:   uuid.New().String(),
		Name:     req.Name,
		URL:      req.URL,
		Branch:   req.Branch,
		Metadata: map[string]interface{}{},
	}

	if err := s.repoRepository.Create(ctx, repo); err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create repository"})
		return
	}

	c.JSON(http.StatusCreated, repo)
}

// createFile handles file creation
func (s *Server) createFile(c *gin.Context) {
	var req struct {
		RepositoryID string `json:"repository_id" binding:"required"`
		Path         string `json:"path" binding:"required"`
		Content      string `json:"content"`
		Language     string `json:"language"`
		Size         int64  `json:"size"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// checksum 从上传内容计算：增量索引依赖 checksum 对比，
	// 空 checksum 会让该文件每次都被判定为"已变更"而重复处理。
	checksum := utils.SHA256Checksum([]byte(req.Content))
	size := req.Size
	if size == 0 {
		size = int64(len(req.Content))
	}
	language := req.Language
	if language == "" {
		// files.language 是 NOT NULL，空值插入会被数据库拒绝
		language = "unknown"
	}

	file := &models.File{
		FileID:   uuid.New().String(),
		RepoID:   req.RepositoryID,
		Path:     req.Path,
		Language: language,
		Size:     size,
		Checksum: checksum,
	}

	ctx := c.Request.Context()
	ctx, release, err := s.db.LockIndex(ctx, req.RepositoryID)
	if err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to acquire repository write lock"})
		return
	}
	defer release()
	repo, err := s.repoRepository.GetByID(ctx, req.RepositoryID)
	if err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve repository"})
		return
	}
	if repo == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Repository not found"})
		return
	}
	if repo.Metadata["index_publication"] != nil {
		c.JSON(http.StatusConflict, gin.H{"error": "published_repository_requires_reindex", "code": "published_repository_requires_reindex"})
		return
	}
	if err := s.fileRepository.Create(ctx, file); err != nil {
		c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create file"})
		return
	}

	c.JSON(http.StatusCreated, file)
}
