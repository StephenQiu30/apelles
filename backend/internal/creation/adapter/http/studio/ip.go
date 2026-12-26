package studio

import (
	"net/http"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// @Summary List visible IP projects
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Success 200 {object} IPList
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListIPs
// @Router /api/studio/workspaces/{workspaceId}/ips [get]
func (h *Handler) listIPs(c *gin.Context) {
	actor := workspaceActor(c)
	items, err := h.projects.List(c.Request.Context(), actor)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, IPList{CanCreate: actor.Role == "owner", Items: items})
}

// @Summary Create an IP project
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Accept json
// @Param body body CreateIPRequest true "New project"
// @Success 201 {object} domain.IP
// @Failure 400,401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioCreateIP
// @Router /api/studio/workspaces/{workspaceId}/ips [post]
func (h *Handler) createIP(c *gin.Context) {
	var req CreateIPRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		writeError(c, application.ErrInvalidTitle)
		return
	}
	ip, err := h.projects.Create(c.Request.Context(), workspaceActor(c), req.Title)
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, ip)
}

// @Summary Get project details
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Success 200 {object} IPDetail
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioGetIP
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId} [get]
func (h *Handler) getIP(c *gin.Context) {
	ip, members, err := h.projects.Detail(c.Request.Context(), workspaceActor(c), c.Param("ipId"))
	if err != nil {
		writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, IPDetail{Project: ip, Members: members})
}

// @Summary Assign a workspace member to an IP
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param userId path string true "Workspace member ID"
// @Success 204
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioAssignIPMember
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/members/{userId} [put]
func (h *Handler) assignMember(c *gin.Context) {
	h.setMember(c, true)
}

// @Summary Revoke a member from an IP
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param userId path string true "Workspace member ID"
// @Success 204
// @Failure 401,403,503 {object} ErrorResponse
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioRevokeIPMember
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/members/{userId} [delete]
func (h *Handler) revokeMember(c *gin.Context) {
	h.setMember(c, false)
}

func (h *Handler) setMember(c *gin.Context, assigned bool) {
	err := h.projects.SetMember(c.Request.Context(), workspaceActor(c), c.Param("ipId"), c.Param("userId"), assigned)
	if err != nil {
		writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
