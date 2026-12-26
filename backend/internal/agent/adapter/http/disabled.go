// Package http binds the Agent module's HTTP endpoints.
package http

import (
	"net/http"

	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// RegisterDisabledRoutes keeps the disabled service distinguishable from missing routes.
func RegisterDisabledRoutes(router gin.IRouter) {
	disabled := func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		httpapi.Fail(c, http.StatusServiceUnavailable, "agent_service_disabled", "")
	}
	router.Any("/api/assistant/*path", disabled)
	router.Any("/api/studio/workspaces/:workspaceId/ips/:ipId/knowledge/*path", disabled)
	router.Any("/api/works/:workId/knowledge/*path", disabled)
	router.Any("/api/works/:workId/remix/knowledge/*path", disabled)
	router.Any("/internal/agent/*path", disabled)
}
