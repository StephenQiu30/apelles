// Package memory exposes internal service-token-protected HTTP endpoints
// so the independent agent service can read/write Go-governed memory records.
package memory

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strconv"

	memapp "github.com/StephenQiu30/apelles/backend/internal/agent/application/memory"
	dom "github.com/StephenQiu30/apelles/backend/internal/agent/domain/memory"
	"github.com/gin-gonic/gin"
)

// Register mounts internal memory endpoints protected by the shared service token.
func Register(router gin.IRouter, service *memapp.Service, token string) {
	if service == nil || token == "" {
		return
	}
	expected := []byte("Bearer " + token)
	group := router.Group("/internal/agent", func(c *gin.Context) {
		if subtle.ConstantTimeCompare([]byte(c.GetHeader("Authorization")), expected) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 256<<10)
		c.Next()
	})

	group.POST("/memories", func(c *gin.Context) {
		var input dom.SaveInput
		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		rec, err := service.Save(c.Request.Context(), input)
		if !writeError(c, err) {
			c.JSON(http.StatusCreated, rec)
		}
	})

	group.POST("/memories/recall", func(c *gin.Context) {
		var input dom.RecallInput
		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		records, err := service.Recall(c.Request.Context(), input)
		if !writeError(c, err) {
			c.JSON(http.StatusOK, gin.H{"memories": records})
		}
	})

	group.DELETE("/memories/:id", func(c *gin.Context) {
		workspaceID := c.Query("workspaceId")
		userID := c.Query("userId")
		err := service.Forget(c.Request.Context(), workspaceID, userID, c.Param("id"))
		if !writeError(c, err) {
			c.Status(http.StatusNoContent)
		}
	})

	group.POST("/memories/revoke-source", func(c *gin.Context) {
		var input struct {
			WorkspaceID string `json:"workspaceId"`
			SourceID    string `json:"sourceId"`
			VersionID   string `json:"versionId,omitempty"`
		}
		if err := c.ShouldBindJSON(&input); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		revoked, err := service.RevokeBySource(c.Request.Context(), input.WorkspaceID, dom.SourceRef{
			SourceID:  input.SourceID,
			VersionID: input.VersionID,
		})
		if !writeError(c, err) {
			c.JSON(http.StatusOK, gin.H{"revokedCount": revoked})
		}
	})

	group.GET("/sessions/:sessionId/context", func(c *gin.Context) {
		limit, _ := strconv.Atoi(c.Query("limit"))
		result, err := service.GetShortTermContext(
			c.Request.Context(),
			c.Query("workspaceId"),
			c.Query("userId"),
			c.Param("sessionId"),
			limit,
			nil,
		)
		if !writeError(c, err) {
			c.JSON(http.StatusOK, result)
		}
	})

	group.POST("/sessions/:sessionId/turns", func(c *gin.Context) {
		var turn dom.ShortTermTurn
		if err := c.ShouldBindJSON(&turn); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		turn.SessionID = c.Param("sessionId")
		saved, err := service.AppendTurn(c.Request.Context(), turn)
		if !writeError(c, err) {
			c.JSON(http.StatusCreated, saved)
		}
	})

	group.POST("/sessions/:sessionId/checkpoints", func(c *gin.Context) {
		var cp dom.SessionCheckpoint
		if err := c.ShouldBindJSON(&cp); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
			return
		}
		cp.SessionID = c.Param("sessionId")
		saved, err := service.SaveCheckpoint(c.Request.Context(), cp)
		if !writeError(c, err) {
			c.JSON(http.StatusCreated, saved)
		}
	})
}

func writeError(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, dom.ErrInvalidMemory):
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_memory_request"})
	case errors.Is(err, dom.ErrMemoryNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "memory_not_found"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal_error"})
	}
	return true
}
