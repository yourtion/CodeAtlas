package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yourtionguo/CodeAtlas/internal/schema"
	"github.com/yourtionguo/CodeAtlas/internal/source"
)

// APIClient provides HTTP client for CLI to communicate with API server
type APIClient struct {
	baseURL    string
	httpClient *http.Client
	token      string
	maxRetries int
}

// NewAPIClient creates a new API client
func NewAPIClient(baseURL string, options ...ClientOption) *APIClient {
	client := &APIClient{
		baseURL:    baseURL,
		maxRetries: 3,
		httpClient: &http.Client{
			Timeout: 5 * time.Minute,
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 10,
				IdleConnTimeout:     90 * time.Second,
			},
		},
	}

	// Apply options
	for _, opt := range options {
		opt(client)
	}

	return client
}

// ClientOption is a function that configures the API client
type ClientOption func(*APIClient)

// WithTimeout sets the HTTP client timeout
func WithTimeout(timeout time.Duration) ClientOption {
	return func(c *APIClient) {
		c.httpClient.Timeout = timeout
	}
}

// WithToken sets the authentication token
func WithToken(token string) ClientOption {
	return func(c *APIClient) {
		c.token = token
	}
}

// WithMaxRetries sets the maximum number of retry attempts
func WithMaxRetries(maxRetries int) ClientOption {
	return func(c *APIClient) {
		c.maxRetries = maxRetries
	}
}

// IndexRequest represents the request body for POST /api/v1/index
type IndexRequest struct {
	RepoID      string             `json:"repo_id,omitempty"`
	RepoName    string             `json:"repo_name"`
	RepoURL     string             `json:"repo_url,omitempty"`
	Branch      string             `json:"branch,omitempty"`
	CommitHash  string             `json:"commit_hash,omitempty"`
	ParseOutput schema.ParseOutput `json:"parse_output"`
	Options     IndexOptions       `json:"options,omitempty"`
}

// IndexOptions contains optional configuration for indexing
type IndexOptions struct {
	IdentityScheme string `json:"identity_scheme,omitempty"`
	Incremental    bool   `json:"incremental"`
	SkipVectors    bool   `json:"skip_vectors"`
	BatchSize      int    `json:"batch_size"`
	WorkerCount    int    `json:"worker_count"`
	EmbeddingModel string `json:"embedding_model,omitempty"`
}

// IndexResponse represents the response for POST /api/v1/index
type IndexResponse struct {
	RunID          string                 `json:"run_id"`
	NodesCreated   int                    `json:"nodes_created"`
	Summary        map[string]interface{} `json:"summary,omitempty"`
	RepoID         string                 `json:"repo_id"`
	Status         string                 `json:"status"`
	FilesProcessed int                    `json:"files_processed"`
	SymbolsCreated int                    `json:"symbols_created"`
	EdgesCreated   int                    `json:"edges_created"`
	VectorsCreated int                    `json:"vectors_created"`
	Errors         []IndexError           `json:"errors,omitempty"`
	Duration       string                 `json:"duration"`
}

// IndexError represents an error that occurred during indexing
type IndexError struct {
	Type      string `json:"type"`
	Message   string `json:"message"`
	EntityID  string `json:"entity_id,omitempty"`
	FilePath  string `json:"file_path,omitempty"`
	Retryable bool   `json:"retryable"`
}

// SearchFilters contains filters for search queries
type SearchFilters struct {
	Scopes   []source.ReadScope `json:"scopes,omitempty"`
	Mode     string             `json:"mode,omitempty"`
	RepoIDs  []string           `json:"repo_ids,omitempty"`
	Language string             `json:"language,omitempty"`
	Kind     []string           `json:"kind,omitempty"`
	Limit    int                `json:"limit,omitempty"`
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

// RelationshipResponse represents the response for relationship queries
type RelationshipResponse struct {
	Scopes           []source.ReadScope `json:"scopes,omitempty"`
	SubjectSourceRef *source.Ref        `json:"subject_source_ref,omitempty"`
	Symbols          []RelatedSymbol    `json:"symbols"`
	Total            int                `json:"total"`
}

// RelatedSymbol represents a symbol in a relationship query result
type RelatedSymbol struct {
	SourceRef *source.Ref `json:"source_ref,omitempty"`
	SymbolID  string      `json:"symbol_id"`
	Name      string      `json:"name"`
	Kind      string      `json:"kind"`
	FilePath  string      `json:"file_path"`
	Signature string      `json:"signature"`
}

// DependencyResponse represents the response for dependency queries
type DependencyResponse struct {
	Scopes           []source.ReadScope `json:"scopes,omitempty"`
	SubjectSourceRef *source.Ref        `json:"subject_source_ref,omitempty"`
	Dependencies     []Dependency       `json:"dependencies"`
	Total            int                `json:"total"`
}

// Dependency represents a dependency relationship
type Dependency struct {
	SourceRef *source.Ref `json:"source_ref,omitempty"`
	SymbolID  string      `json:"symbol_id,omitempty"`
	Name      string      `json:"name"`
	Kind      string      `json:"kind"`
	FilePath  string      `json:"file_path,omitempty"`
	Module    string      `json:"module,omitempty"`
	EdgeType  string      `json:"edge_type"`
	Signature string      `json:"signature,omitempty"`
}

// TransitiveResponse 是多跳可达性查询的响应。
type TransitiveResponse struct {
	Scopes           []source.ReadScope `json:"scopes,omitempty"`
	SubjectSourceRef *source.Ref        `json:"subject_source_ref,omitempty"`
	Symbols          []ReachableSymbol  `json:"symbols"`
	Total            int                `json:"total"`
	Depth            int                `json:"depth"`
}

// ReachableSymbol 是多跳查询的单条结果，Depth 为相对起始符号的跳数。
type ReachableSymbol struct {
	SourceRef *source.Ref `json:"source_ref,omitempty"`
	SymbolID  string      `json:"symbol_id"`
	Name      string      `json:"name"`
	Kind      string      `json:"kind"`
	FilePath  string      `json:"file_path"`
	Signature string      `json:"signature"`
	Depth     int         `json:"depth"`
}

// SymbolsResponse represents the response for file symbols query
type SymbolsResponse struct {
	Symbols []SymbolInfo `json:"symbols"`
	Total   int          `json:"total"`
}

// SymbolInfo represents symbol information
type SymbolInfo struct {
	SourceRef       *source.Ref `json:"source_ref,omitempty"`
	SymbolID        string      `json:"symbol_id"`
	Name            string      `json:"name"`
	Kind            string      `json:"kind"`
	Signature       string      `json:"signature"`
	StartLine       int         `json:"start_line"`
	EndLine         int         `json:"end_line"`
	Docstring       string      `json:"docstring,omitempty"`
	SemanticSummary string      `json:"semantic_summary,omitempty"`
}

// QARequest represents the request for POST /api/v1/qa
type QARequest struct {
	Scopes        []source.ReadScope `json:"scopes,omitempty"`
	Query         string             `json:"query"`
	RepoIDs       []string           `json:"repo_ids,omitempty"`
	Language      string             `json:"language,omitempty"`
	Kind          []string           `json:"kind,omitempty"`
	Mode          string             `json:"mode,omitempty"`
	Limit         int                `json:"limit,omitempty"`
	IncludeSource bool               `json:"include_source,omitempty"`
	ExpandCallers *bool              `json:"expand_callers,omitempty"`
	ExpandCallees *bool              `json:"expand_callees,omitempty"`
}

// QAResponse represents the response for POST /api/v1/qa
type QAResponse struct {
	Scopes    []source.ReadScope `json:"scopes,omitempty"`
	Query     string             `json:"query"`
	Blocks    []QABlock          `json:"blocks"`
	Prompt    string             `json:"prompt"`
	Truncated bool               `json:"truncated"`
	ChunkIDs  []string           `json:"chunk_ids"`
}

type QABlock struct {
	SourceKind string     `json:"source_kind,omitempty"`
	Symbol     QASymbol   `json:"symbol"`
	Similarity float64    `json:"similarity"`
	MatchMode  string     `json:"match_mode"`
	Callers    []QASymbol `json:"callers"`
	Callees    []QASymbol `json:"callees"`
	ChunkID    string     `json:"chunk_id"`
	Source     string     `json:"source,omitempty"`
}

type QASymbol struct {
	SourceRef *source.Ref `json:"source_ref,omitempty"`
	SymbolID  string      `json:"symbol_id"`
	Name      string      `json:"name"`
	Kind      string      `json:"kind"`
	Signature string      `json:"signature,omitempty"`
	FilePath  string      `json:"file_path,omitempty"`
	Language  string      `json:"language,omitempty"`
	Docstring string      `json:"docstring,omitempty"`
}

// ChunksResponse represents the response for GET /api/v1/qa/chunks
type ChunksResponse struct {
	Scopes []source.ReadScope `json:"scopes,omitempty"`
	Chunks []Chunk            `json:"chunks"`
}

type Chunk struct {
	SourceRef   *source.Ref `json:"source_ref,omitempty"`
	ContentKind string      `json:"content_kind,omitempty"`
	ChunkID     string      `json:"chunk_id"`
	SymbolID    string      `json:"symbol_id"`
	Content     string      `json:"content"`
	FilePath    string      `json:"file_path,omitempty"`
}

// Index sends parse output to API server for indexing
func (c *APIClient) Index(ctx context.Context, req *IndexRequest) (*IndexResponse, error) {
	var response IndexResponse
	err := c.doRequestWithRetry(ctx, "POST", "/api/v1/index", req, &response)
	if err != nil {
		return nil, fmt.Errorf("index request failed: %w", err)
	}
	return &response, nil
}

// Search performs semantic search across code
func (c *APIClient) Search(ctx context.Context, query string, embedding []float32, filters SearchFilters) (*SearchResponse, error) {
	searchReq := map[string]interface{}{
		"query":     query,
		"embedding": embedding,
	}

	if len(filters.RepoIDs) > 0 {
		searchReq["repo_ids"] = filters.RepoIDs
	}
	if filters.Scopes != nil {
		searchReq["scopes"] = filters.Scopes
	}
	if filters.Mode != "" {
		searchReq["mode"] = filters.Mode
	}
	if filters.Language != "" {
		searchReq["language"] = filters.Language
	}
	if len(filters.Kind) > 0 {
		searchReq["kind"] = filters.Kind
	}
	if filters.Limit > 0 {
		searchReq["limit"] = filters.Limit
	}

	var response SearchResponse
	err := c.doRequestWithRetry(ctx, "POST", "/api/v1/search", searchReq, &response)
	if err != nil {
		return nil, fmt.Errorf("search request failed: %w", err)
	}
	return &response, nil
}

// GetCallers finds functions that call the specified symbol
func (c *APIClient) GetCallers(ctx context.Context, symbolID string, scopes ...source.ReadScope) (*RelationshipResponse, error) {
	var response RelationshipResponse
	path := fmt.Sprintf("/api/v1/symbols/%s/callers", symbolID)
	path, err := scopeQuery(path, scopes)
	if err != nil {
		return nil, err
	}
	err = c.doRequestWithRetry(ctx, "GET", path, nil, &response)
	if err != nil {
		return nil, fmt.Errorf("get callers request failed: %w", err)
	}
	return &response, nil
}

// GetCallees finds functions called by the specified symbol
func (c *APIClient) GetCallees(ctx context.Context, symbolID string, scopes ...source.ReadScope) (*RelationshipResponse, error) {
	var response RelationshipResponse
	path := fmt.Sprintf("/api/v1/symbols/%s/callees", symbolID)
	path, err := scopeQuery(path, scopes)
	if err != nil {
		return nil, err
	}
	err = c.doRequestWithRetry(ctx, "GET", path, nil, &response)
	if err != nil {
		return nil, fmt.Errorf("get callees request failed: %w", err)
	}
	return &response, nil
}

// GetTransitiveCallees 返回从指定符号出发沿调用边递归可达的全部符号（传递调用链）。
// depth 控制最大跳数，<=0 时由服务端使用默认值。
// 语义："起始符号的执行会触及哪些代码"。
func (c *APIClient) GetTransitiveCallees(ctx context.Context, symbolID string, depth int, scopes ...source.ReadScope) (*TransitiveResponse, error) {
	var response TransitiveResponse
	path := fmt.Sprintf("/api/v1/symbols/%s/transitive-callees", symbolID)
	if depth > 0 {
		path = fmt.Sprintf("%s?depth=%d", path, depth)
	}
	path, err := scopeQuery(path, scopes)
	if err != nil {
		return nil, err
	}
	err = c.doRequestWithRetry(ctx, "GET", path, nil, &response)
	if err != nil {
		return nil, fmt.Errorf("get transitive callees request failed: %w", err)
	}
	return &response, nil
}

// GetTransitiveCallers 返回沿调用边反向递归可达的全部符号（反向影响范围）。
// depth 控制最大跳数，<=0 时由服务端使用默认值。
// 语义："修改起始符号会影响哪些代码"。
func (c *APIClient) GetTransitiveCallers(ctx context.Context, symbolID string, depth int, scopes ...source.ReadScope) (*TransitiveResponse, error) {
	var response TransitiveResponse
	path := fmt.Sprintf("/api/v1/symbols/%s/transitive-callers", symbolID)
	if depth > 0 {
		path = fmt.Sprintf("%s?depth=%d", path, depth)
	}
	path, err := scopeQuery(path, scopes)
	if err != nil {
		return nil, err
	}
	err = c.doRequestWithRetry(ctx, "GET", path, nil, &response)
	if err != nil {
		return nil, fmt.Errorf("get transitive callers request failed: %w", err)
	}
	return &response, nil
}

// GetDependencies finds dependencies of the specified symbol
func (c *APIClient) GetDependencies(ctx context.Context, symbolID string, scopes ...source.ReadScope) (*DependencyResponse, error) {
	var response DependencyResponse
	path := fmt.Sprintf("/api/v1/symbols/%s/dependencies", symbolID)
	path, err := scopeQuery(path, scopes)
	if err != nil {
		return nil, err
	}
	err = c.doRequestWithRetry(ctx, "GET", path, nil, &response)
	if err != nil {
		return nil, fmt.Errorf("get dependencies request failed: %w", err)
	}
	return &response, nil
}

// GetFileSymbols retrieves all symbols in a file
func (c *APIClient) GetFileSymbols(ctx context.Context, fileID string) (*SymbolsResponse, error) {
	var response SymbolsResponse
	path := fmt.Sprintf("/api/v1/files/%s/symbols", fileID)
	err := c.doRequestWithRetry(ctx, "GET", path, nil, &response)
	if err != nil {
		return nil, fmt.Errorf("get file symbols request failed: %w", err)
	}
	return &response, nil
}

// Ask performs a QA context query
func (c *APIClient) Ask(ctx context.Context, req *QARequest) (*QAResponse, error) {
	var response QAResponse
	err := c.doRequestWithRetry(ctx, "POST", "/api/v1/qa", req, &response)
	if err != nil {
		return nil, fmt.Errorf("ask request failed: %w", err)
	}
	return &response, nil
}

// GetChunks fetches source content by chunk IDs
func (c *APIClient) GetChunks(ctx context.Context, ids []string, scopes ...source.ReadScope) (*ChunksResponse, error) {
	if len(ids) == 0 {
		return &ChunksResponse{Chunks: []Chunk{}}, nil
	}
	path := "/api/v1/qa/chunks?ids=" + strings.Join(ids, ",")
	var response ChunksResponse
	path, err := scopeQuery(path, scopes)
	if err != nil {
		return nil, err
	}
	err = c.doRequestWithRetry(ctx, "GET", path, nil, &response)
	if err != nil {
		return nil, fmt.Errorf("get chunks request failed: %w", err)
	}
	return &response, nil
}

// Health checks API server health
func (c *APIClient) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.baseURL+"/health", nil)
	if err != nil {
		return fmt.Errorf("failed to create health check request: %w", err)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("health check request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check failed with status: %d", resp.StatusCode)
	}

	return nil
}

// doRequestWithRetry performs an HTTP request with exponential backoff retry logic
func (c *APIClient) doRequestWithRetry(ctx context.Context, method, path string, body interface{}, result interface{}) error {
	var lastErr error

	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			// Calculate exponential backoff delay
			backoff := time.Duration(math.Pow(2, float64(attempt-1))) * time.Second
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
			}
		}

		err := c.doRequest(ctx, method, path, body, result)
		if err == nil {
			return nil
		}

		lastErr = err

		// Check if error is retryable
		if !c.isRetryable(err) {
			return err
		}
	}

	return fmt.Errorf("request failed after %d attempts: %w", c.maxRetries+1, lastErr)
}

// doRequest performs a single HTTP request
func (c *APIClient) doRequest(ctx context.Context, method, path string, body interface{}, result interface{}) error {
	var reqBody io.Reader
	if body != nil {
		jsonData, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("failed to marshal request body: %w", err)
		}
		reqBody = bytes.NewBuffer(jsonData)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	// Set headers
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	// Execute request
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	// Read response body
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body: %w", err)
	}

	// Check status code
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Try to parse error response
		var errResp map[string]interface{}
		if err := json.Unmarshal(respBody, &errResp); err == nil {
			if errMsg, ok := errResp["error"].(string); ok {
				return &APIError{
					StatusCode: resp.StatusCode,
					Message:    errMsg,
					Details:    errResp["details"],
				}
			}
		}
		return &APIError{
			StatusCode: resp.StatusCode,
			Message:    string(respBody),
		}
	}

	// Parse response
	if result != nil {
		if err := json.Unmarshal(respBody, result); err != nil {
			return fmt.Errorf("failed to parse response: %w", err)
		}
	}

	return nil
}

// isRetryable determines if an error is retryable
func (c *APIClient) isRetryable(err error) bool {
	if err == nil {
		return false
	}

	// Check for API errors
	if apiErr, ok := err.(*APIError); ok {
		// Retry on server errors (5xx) and rate limiting (429)
		return apiErr.StatusCode >= 500 || apiErr.StatusCode == 429
	}

	// Retry on network errors
	return true
}

// APIError represents an error response from the API
type APIError struct {
	StatusCode int
	Message    string
	Details    interface{}
}

func (e *APIError) Error() string {
	if e.Details != nil {
		return fmt.Sprintf("API error (status %d): %s - %v", e.StatusCode, e.Message, e.Details)
	}
	return fmt.Sprintf("API error (status %d): %s", e.StatusCode, e.Message)
}

func scopeQuery(pathValue string, scopes []source.ReadScope) (string, error) {
	if len(scopes) == 0 {
		return pathValue, nil
	}
	if len(scopes) > 32 {
		return "", fmt.Errorf("too many read scopes")
	}
	for _, scope := range scopes {
		if err := scope.Validate(); err != nil {
			return "", err
		}
	}
	encoded, err := json.Marshal(scopes)
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(pathValue)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("scopes", string(encoded))
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
