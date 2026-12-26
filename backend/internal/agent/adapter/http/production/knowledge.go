// Package production serves session-bound knowledge requests for an IP workspace.
package production

import (
	"errors"
	"net/http"

	"github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	RAG     *knowledge.ProductionRAG
	Resolve identity.SessionResolver
}

func (h Handler) RegisterRoutes(router gin.IRouter) {
	works := router.Group("/api/works/:workId")
	public := works.Group("/knowledge", h.publishedAuth("public_browse"))
	public.POST("/search", h.publicSearch)
	public.POST("/read", h.publicRead)
	remix := works.Group("/remix/knowledge", h.publishedAuth("remix"))
	remix.POST("/search", h.remixSearch)
	remix.POST("/read", h.remixRead)
	g := router.Group("/api/studio/workspaces/:workspaceId/ips/:ipId/knowledge", h.auth)
	g.POST("/search", h.search)
	g.POST("/read", h.read)
	g.GET("/sources", h.sources)
	g.PUT("/sources/:sourceId/versions/:versionId/purposes/:purpose", h.grant)
	g.POST("/sources/:sourceId/versions/:versionId/retry", h.retry)
}
func (h Handler) auth(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	actor, err := h.Resolve.FromRequest(c.Request)
	if err != nil {
		fail(c, err)
		return
	}
	c.Set("knowledgeScope", knowledge.ProductionScope{WorkspaceID: c.Param("workspaceId"), IPID: c.Param("ipId"), UserID: actor.ID})
	c.Next()
}
func scope(c *gin.Context, work string) knowledge.ProductionScope {
	s := c.MustGet("knowledgeScope").(knowledge.ProductionScope)
	if s.WorkID == "" {
		s.WorkID = work
	}
	return s
}

type Error struct {
	Code string `json:"code" binding:"required"`
	httpapi.ErrorResponse
}

func writeError(c *gin.Context, status int, code string) {
	c.AbortWithStatusJSON(status, Error{Code: code, ErrorResponse: httpapi.NewError(c, code, "")})
}

func fail(c *gin.Context, err error) {
	status, code := 503, "evidence_unavailable"
	switch {
	case errors.Is(err, identity.ErrInvalidSession):
		status, code = 401, "authentication_required"
	case errors.Is(err, knowledge.ErrEvidenceDenied), errors.Is(err, identity.ErrInactiveAccount):
		status, code = 403, "evidence_denied"
	case errors.Is(err, knowledge.ErrEvidenceInvalid):
		status, code = 400, "invalid_evidence_request"
	}
	writeError(c, status, code)
}

type EvidenceSearchRequest struct {
	Query  string `json:"query" binding:"required,max=1024"`
	WorkID string `json:"workId,omitempty" binding:"max=128"`
}
type EvidenceReadRequest struct {
	knowledge.EvidencePin
	WorkID string `json:"workId,omitempty" binding:"max=128"`
}
type SourceGrantRequest struct {
	Granted *bool `json:"granted" binding:"required"`
}

// @Summary Search authorized production knowledge
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Param request body EvidenceSearchRequest true "Query"
// @Success 200 {object} knowledge.EvidenceResult
// @Failure 400,401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioSearchEvidence
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/search [post]
func (h Handler) search(c *gin.Context) {
	var in EvidenceSearchRequest
	if httpapi.DecodeJSON(c, &in) != nil {
		fail(c, knowledge.ErrEvidenceInvalid)
		return
	}
	result, err := h.RAG.Search(c.Request.Context(), scope(c, in.WorkID), in.Query)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, result)
}

// @Summary Open an exact production evidence location
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Param request body EvidenceReadRequest true "Version and location"
// @Success 200 {object} knowledge.ProductionEvidence
// @Failure 400,401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioReadEvidence
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/read [post]
func (h Handler) read(c *gin.Context) {
	var in EvidenceReadRequest
	if httpapi.DecodeJSON(c, &in) != nil {
		fail(c, knowledge.ErrEvidenceInvalid)
		return
	}
	result, err := h.RAG.Read(c.Request.Context(), scope(c, in.WorkID), in.EvidencePin)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, result)
}

// @Summary Inspect production source version processing
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Success 200 {object} knowledge.SourceStatuses
// @Failure 401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListEvidenceSources
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/sources [get]
func (h Handler) sources(c *gin.Context) {
	out, err := h.RAG.Statuses(c.Request.Context(), scope(c, ""))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(200, out)
}

// @Summary Grant or withdraw one text version for a single purpose
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Param sourceId path string true "Source"
// @Param versionId path string true "Version"
// @Param purpose path string true "Purpose" Enums(production,public_browse,remix)
// @Param request body SourceGrantRequest true "Permission"
// @Success 204
// @Failure 400,401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioSetEvidenceGrant
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/sources/{sourceId}/versions/{versionId}/purposes/{purpose} [put]
func (h Handler) grant(c *gin.Context) {
	var in SourceGrantRequest
	if httpapi.DecodeJSON(c, &in) != nil {
		fail(c, knowledge.ErrEvidenceInvalid)
		return
	}
	if err := h.RAG.Grant(c.Request.Context(), scope(c, ""), c.Param("sourceId"), c.Param("versionId"), c.Param("purpose"), *in.Granted); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// @Summary Retry indexing a failed source version
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Param sourceId path string true "Source"
// @Param versionId path string true "Version"
// @Success 204
// @Failure 400,401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioRetryEvidenceIndex
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/sources/{sourceId}/versions/{versionId}/retry [post]
func (h Handler) retry(c *gin.Context) {
	if err := h.RAG.Retry(c.Request.Context(), scope(c, ""), c.Param("sourceId"), c.Param("versionId")); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h Handler) publishedAuth(purpose string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		user := ""
		if purpose == "remix" {
			actor, err := h.Resolve.FromRequest(c.Request)
			if err != nil {
				fail(c, err)
				return
			}
			if !actor.EmailVerified {
				fail(c, knowledge.ErrEvidenceDenied)
				return
			}
			user = actor.ID
		}
		scope, err := h.RAG.PublishedScope(c.Request.Context(), c.Param("workId"), user, purpose)
		if err != nil {
			fail(c, err)
			return
		}
		c.Set("knowledgeScope", scope)
		c.Next()
	}
}

// @Summary Search public work evidence
// @Tags works
// @Accept json
// @Produce json
// @Param workId path string true "Published work"
// @Param request body EvidenceSearchRequest true "Evidence request"
// @Success 200 {object} knowledge.EvidenceResult
// @Failure 400,401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID workPublicSearchEvidence
// @Router /api/works/{workId}/knowledge/search [post]
func (h Handler) publicSearch(c *gin.Context) { h.search(c) }

// @Summary Read public work evidence
// @Tags works
// @Accept json
// @Produce json
// @Param workId path string true "Published work"
// @Param request body EvidenceReadRequest true "Evidence request"
// @Success 200 {object} knowledge.ProductionEvidence
// @Failure 400,401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID workPublicReadEvidence
// @Router /api/works/{workId}/knowledge/read [post]
func (h Handler) publicRead(c *gin.Context) { h.read(c) }

// @Summary Search remix work evidence
// @Security SessionCookie
// @Tags works
// @Accept json
// @Produce json
// @Param workId path string true "Published work"
// @Param request body EvidenceSearchRequest true "Evidence request"
// @Success 200 {object} knowledge.EvidenceResult
// @Failure 400,401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID workRemixSearchEvidence
// @Router /api/works/{workId}/remix/knowledge/search [post]
func (h Handler) remixSearch(c *gin.Context) { h.search(c) }

// @Summary Read remix work evidence
// @Security SessionCookie
// @Tags works
// @Accept json
// @Produce json
// @Param workId path string true "Published work"
// @Param request body EvidenceReadRequest true "Evidence request"
// @Success 200 {object} knowledge.ProductionEvidence
// @Failure 400,401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID workRemixReadEvidence
// @Router /api/works/{workId}/remix/knowledge/read [post]
func (h Handler) remixRead(c *gin.Context) { h.read(c) }
