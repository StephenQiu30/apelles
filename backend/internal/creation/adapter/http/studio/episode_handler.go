package studio

import (
	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/creation/domain"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

type WorkList struct {
	Items []domain.WorkSummary `json:"items" binding:"required"`
}
type CandidateList struct {
	Items []domain.ShotCandidate `json:"items" binding:"required"`
}
type CreateEpisodeRequest struct {
	Title string `json:"title" binding:"required"`
	Brief string `json:"brief"`
}
type SaveScriptRequest struct {
	ExpectedVersionID string         `json:"expectedVersionId"`
	Scenes            []domain.Scene `json:"scenes" binding:"required"`
}
type SaveStoryboardRequest struct {
	ExpectedVersionID string            `json:"expectedVersionId"`
	ScriptVersionID   string            `json:"scriptVersionId" binding:"required"`
	Shots             []domain.ShotPlan `json:"shots" binding:"required"`
}
type AddCandidateRequest struct {
	ExpectedRevision int    `json:"expectedRevision" binding:"required"`
	Slot             string `json:"slot" binding:"required" enums:"visual,audio"`
	AssetVersionID   string `json:"assetVersionId" binding:"required"`
}

func (h *Handler) registerEpisodeRoutes(workspace *gin.RouterGroup) {
	workspace.GET("/ips/:ipId/works", h.listWorks)
	workspace.POST("/ips/:ipId/works", h.createEpisode)
	work := workspace.Group("/works/:workId")
	work.GET("", h.getWork)
	work.POST("/scripts", h.saveScript)
	work.POST("/storyboards", h.saveStoryboard)
	work.GET("/shots/:shotId/candidates", h.listShotCandidates)
	work.POST("/shots/:shotId/candidates", h.addShotCandidate)
	work.POST("/shots/:shotId/revisions", h.saveShot)
}

// @Summary List works in this IP
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "workspaceId"
// @Param ipId path string true "ipId"
// @Success 200 {object} WorkList
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListWorks
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works [get]
func (h *Handler) listWorks(c *gin.Context) {
	item, err := h.episodes.ListWorks(c.Request.Context(), workspaceActor(c), c.Param("ipId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(200, WorkList{Items: item})
}

// @Summary Create a work and its pilot episode
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "workspaceId"
// @Param ipId path string true "ipId"
// @Accept json
// @Param body body CreateEpisodeRequest true "Revision input"
// @Success 201 {object} domain.Work
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioCreateEpisode
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works [post]
func (h *Handler) createEpisode(c *gin.Context) {
	var body CreateEpisodeRequest
	if httpapi.DecodeJSON(c, &body) != nil {
		writeError(c, domain.ErrWorkInput)
		return
	}
	item, err := h.episodes.CreateEpisode(c.Request.Context(), workspaceActor(c), c.Param("ipId"), body.Title, body.Brief)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(201, item)
}

// @Summary Get episode scripts and the selected storyboard
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "workspaceId"
// @Param workId path string true "workId"
// @Param boardVersionId query string false "Historical storyboard version"
// @Success 200 {object} domain.WorkDetail
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioGetWork
// @Router /api/studio/workspaces/{workspaceId}/works/{workId} [get]
func (h *Handler) getWork(c *gin.Context) {
	item, err := h.episodes.ReadWork(c.Request.Context(), workspaceActor(c), c.Param("workId"), c.Query("boardVersionId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(200, item)
}

// @Summary Save a script revision
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "workspaceId"
// @Param workId path string true "workId"
// @Accept json
// @Param body body SaveScriptRequest true "Revision input"
// @Success 201 {object} domain.ScriptVersion
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioSaveScript
// @Router /api/studio/workspaces/{workspaceId}/works/{workId}/scripts [post]
func (h *Handler) saveScript(c *gin.Context) {
	var body SaveScriptRequest
	if httpapi.DecodeJSON(c, &body) != nil {
		writeError(c, domain.ErrWorkInput)
		return
	}
	item, err := h.episodes.SaveScript(c.Request.Context(), workspaceActor(c), c.Param("workId"), body.ExpectedVersionID, body.Scenes)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(201, item)
}

// @Summary Save ordered shots for an exact script version
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "workspaceId"
// @Param workId path string true "workId"
// @Accept json
// @Param body body SaveStoryboardRequest true "Revision input"
// @Success 201 {object} domain.StoryboardVersion
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioSaveStoryboard
// @Router /api/studio/workspaces/{workspaceId}/works/{workId}/storyboards [post]
func (h *Handler) saveStoryboard(c *gin.Context) {
	var body SaveStoryboardRequest
	if httpapi.DecodeJSON(c, &body) != nil {
		writeError(c, domain.ErrWorkInput)
		return
	}
	item, err := h.episodes.SaveStoryboard(c.Request.Context(), workspaceActor(c), c.Param("workId"), body.ExpectedVersionID, body.ScriptVersionID, body.Shots)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(201, item)
}

// @Summary List authorized candidate media
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "workspaceId"
// @Param workId path string true "workId"
// @Param shotId path string true "shotId"
// @Success 200 {object} CandidateList
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListShotCandidates
// @Router /api/studio/workspaces/{workspaceId}/works/{workId}/shots/{shotId}/candidates [get]
func (h *Handler) listShotCandidates(c *gin.Context) {
	item, err := h.episodes.ListCandidates(c.Request.Context(), workspaceActor(c), c.Param("workId"), c.Param("shotId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(200, CandidateList{Items: item})
}

// @Summary Register a candidate for one shot revision
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "workspaceId"
// @Param workId path string true "workId"
// @Param shotId path string true "shotId"
// @Accept json
// @Param body body AddCandidateRequest true "Revision input"
// @Success 201 {object} domain.ShotCandidate
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioAddShotCandidate
// @Router /api/studio/workspaces/{workspaceId}/works/{workId}/shots/{shotId}/candidates [post]
func (h *Handler) addShotCandidate(c *gin.Context) {
	var body AddCandidateRequest
	if httpapi.DecodeJSON(c, &body) != nil {
		writeError(c, domain.ErrWorkInput)
		return
	}
	item, err := h.episodes.AddCandidate(c.Request.Context(), workspaceActor(c), c.Param("workId"), c.Param("shotId"), body.ExpectedRevision, body.Slot, body.AssetVersionID)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(201, item)
}

// @Summary Adopt media and confirm the shot revision
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "workspaceId"
// @Param workId path string true "workId"
// @Param shotId path string true "shotId"
// @Accept json
// @Param body body application.ShotSelection true "Revision input"
// @Success 201 {object} domain.StoryboardVersion
// @Failure 400,401,403,404,409,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioSaveShot
// @Router /api/studio/workspaces/{workspaceId}/works/{workId}/shots/{shotId}/revisions [post]
func (h *Handler) saveShot(c *gin.Context) {
	var body application.ShotSelection
	if httpapi.DecodeJSON(c, &body) != nil {
		writeError(c, domain.ErrWorkInput)
		return
	}
	item, err := h.episodes.SaveShot(c.Request.Context(), workspaceActor(c), c.Param("workId"), c.Param("shotId"), body)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(201, item)
}
