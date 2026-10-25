package handlers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/yourtionguo/CodeAtlas/internal/source"
	"github.com/yourtionguo/CodeAtlas/pkg/models"
)

func queryReadScope(c *gin.Context, repoID string) source.ReadScope {
	return source.ReadScope{RepoID: repoID, Revision: strings.ToLower(c.Query("revision")), Generation: c.Query("generation")}
}

func scopedReadError(c *gin.Context, err error) {
	status, code := http.StatusInternalServerError, "read_failed"
	switch {
	case errors.Is(err, models.ErrInvalidScope):
		status, code = http.StatusBadRequest, "invalid_scope"
	case errors.Is(err, models.ErrScopeUnavailable):
		status, code = http.StatusConflict, "scope_unavailable"
	case errors.Is(err, models.ErrSourceUnavailable):
		status, code = http.StatusConflict, "source_identity_unavailable"
	case errors.Is(err, models.ErrFileOutsideScope):
		status, code = http.StatusNotFound, "file_not_in_scope"
	case errors.Is(err, models.ErrEvidenceTooLarge):
		status, code = http.StatusUnprocessableEntity, "evidence_too_large"
	default:
		c.Error(err)
	}
	c.JSON(status, gin.H{"error": code, "code": code})
}

// GetFiles requires an explicit generation, including version_unknown scopes.
func (h *RepositoryHandler) GetFiles(c *gin.Context) {
	result, err := h.repoRepository.ReadFiles(c.Request.Context(), queryReadScope(c, c.Param("id")))
	if err != nil {
		scopedReadError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *RelationshipHandler) getScopedFileSymbols(c *gin.Context) {
	if _, err := uuid.Parse(c.Param("id")); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_file_id", "code": "invalid_file_id"})
		return
	}
	result, err := models.NewRepositoryRepository(h.db).ReadFileSymbols(c.Request.Context(), queryReadScope(c, c.Query("repo_id")), c.Param("id"))
	if err != nil {
		scopedReadError(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
