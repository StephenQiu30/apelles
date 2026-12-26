package studio

import (
	"encoding/json"
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/creation/application"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/gin-gonic/gin"
)

// @Summary Observe render status changes for a work
// @Security SessionCookie
// @Tags studio
// @Produce text/event-stream
// @Param workspaceId path string true "Workspace ID"
// @Param ipId path string true "IP ID"
// @Param workId path string true "Work ID"
// @Success 200 {string} string
// @Failure 401,403,500,503 {object} ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioRenderEvents
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/works/{workId}/renders/events [get]
func (h *Handler) renderEvents(d *application.Delivery) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		token := identity.SessionToken(c.Request)
		ip, work := c.Param("ipId"), c.Param("workId")
		previous := ""
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		deadline := time.NewTimer(45 * time.Second)
		defer deadline.Stop()
		for {
			actor, err := h.workspace.Authorize(ctx, token, c.Param("workspaceId"))
			if err != nil {
				if previous == "" {
					writeError(c, err)
				}
				return
			}
			jobs, err := d.Jobs(ctx, actor, ip, work)
			if err != nil {
				if previous == "" {
					deliveryError(c, err)
				}
				return
			}
			type state struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			}
			states := make([]state, 0, len(jobs))
			active := false
			for _, j := range jobs {
				states = append(states, state{j.ID, j.Status})
				active = active || j.Status == "queued" || j.Status == "running"
			}
			payload, _ := json.Marshal(states)
			if string(payload) != previous {
				previous = string(payload)
				c.SSEvent("message", previous)
				c.Writer.Flush()
			}
			if !active {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-deadline.C:
				return
			case <-tick.C:
			}
		}
	}
}
