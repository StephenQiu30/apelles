// Package tasks serves the internal task and step protocol.
package tasks

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	taskdb "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/tasks"
	"github.com/StephenQiu30/apelles/backend/internal/agent/application/tasks"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

func Register(router *gin.Engine, store taskdb.Store, token string, lease time.Duration) {
	expected := []byte("Bearer " + token)
	group := router.Group("/internal/agent", func(c *gin.Context) {
		if subtle.ConstantTimeCompare([]byte(c.GetHeader("Authorization")), expected) != 1 {
			httpapi.Fail(c, http.StatusUnauthorized, "unauthorized", "")
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 112*1024)
		c.Next()
	})
	group.POST("/tasks", func(c *gin.Context) {
		var input struct {
			RequestID string `json:"requestId" binding:"required,max=128"`
			Prompt    string `json:"prompt" binding:"required,max=4096"`
		}
		if httpapi.DecodeJSON(c, &input) != nil || strings.TrimSpace(input.RequestID) == "" || strings.TrimSpace(input.Prompt) == "" {
			invalid(c)
			return
		}
		task, err := store.Create(c.Request.Context(), strings.TrimSpace(input.RequestID), strings.TrimSpace(input.Prompt))
		if !writeError(c, err) {
			c.JSON(http.StatusAccepted, task)
		}
	})
	group.GET("/tasks/:id", func(c *gin.Context) {
		var params struct {
			ID string `uri:"id" binding:"required,uuid"`
		}
		if c.ShouldBindUri(&params) != nil {
			invalid(c)
			return
		}
		task, err := store.Get(c.Request.Context(), params.ID)
		if !writeError(c, err) {
			c.JSON(http.StatusOK, task)
		}
	})
	group.POST("/steps/claim", func(c *gin.Context) {
		var input struct {
			Version int    `json:"version" binding:"eq=1"`
			EventID string `json:"eventId" binding:"required,uuid"`
			RunID   string `json:"runId" binding:"required,uuid"`
			StepID  string `json:"stepId" binding:"required,uuid"`
		}
		if httpapi.DecodeJSON(c, &input) != nil {
			invalid(c)
			return
		}
		claim, err := store.Claim(c.Request.Context(), tasks.Dispatch(input), lease)
		if !writeError(c, err) {
			c.JSON(http.StatusOK, claim)
		}
	})
	group.POST("/tasks/:id/steps/:stepId/receipt", func(c *gin.Context) {
		var params struct {
			ID     string `uri:"id" binding:"required,uuid"`
			StepID string `uri:"stepId" binding:"required,uuid"`
		}
		var receipt tasks.Receipt
		if c.ShouldBindUri(&params) != nil || httpapi.DecodeJSON(c, &receipt) != nil {
			invalid(c)
			return
		}
		if (receipt.Status == tasks.Succeeded && (strings.TrimSpace(receipt.Result) == "" || receipt.Failure != "")) ||
			(receipt.Status == tasks.Failed && (receipt.Result != "" || receipt.Failure == "")) {
			invalid(c)
			return
		}
		if !writeError(c, store.Complete(c.Request.Context(), params.ID, params.StepID, receipt)) {
			c.Status(http.StatusNoContent)
		}
	})
}

func invalid(c *gin.Context) { httpapi.Fail(c, http.StatusBadRequest, "invalid_request", "") }

func writeError(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, tasks.ErrNotFound):
		httpapi.Fail(c, http.StatusNotFound, "not_found", "")
	case errors.Is(err, tasks.ErrConflict):
		httpapi.Fail(c, http.StatusConflict, "conflict", "")
	default:
		httpapi.Fail(c, http.StatusInternalServerError, "internal_error", "")
	}
	return true
}
