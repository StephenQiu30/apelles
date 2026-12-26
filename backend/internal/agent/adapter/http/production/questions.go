package production

import (
	"errors"
	"net/http"

	app "github.com/StephenQiu30/apelles/backend/internal/agent/application/agent"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

type QuestionsHandler struct {
	Questions *app.Questions
	Resolver  identity.SessionResolver
}

func (h QuestionsHandler) RegisterRoutes(router gin.IRouter) {
	g := router.Group("/api/studio/workspaces/:workspaceId/ips/:ipId/knowledge/questions", Handler{Resolve: h.Resolver}.auth)
	g.POST("", h.start)
	g.GET("", h.list)
	g.GET("/:runId", h.get)
	g.POST("/:runId/cancel", h.cancel)
}
func questionError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, app.ErrQuestionInvalid):
		writeError(c, 400, "invalid_question")
	case errors.Is(err, app.ErrQuestionConflict):
		writeError(c, 409, "request_key_conflict")
	case errors.Is(err, app.ErrQuestionMissing):
		writeError(c, 404, "question_not_found")
	default:
		fail(c, err)
	}
}

// @Summary 提交当前知识库的问题
// @Security SessionCookie
// @Tags studio
// @Accept json
// @Produce json
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Param request body app.QuestionRequest true "Question"
// @Success 202 {object} app.QuestionSummary
// @Failure 400,401,403,404,409,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioAskKnowledge
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/questions [post]
func (h QuestionsHandler) start(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var req app.QuestionRequest
	if httpapi.DecodeJSON(c, &req) != nil {
		questionError(c, app.ErrQuestionInvalid)
		return
	}
	row, err := h.Questions.Start(c.Request.Context(), scope(c, req.WorkID), req)
	if err != nil {
		questionError(c, err)
		return
	}
	c.JSON(202, row)
}

// @Summary 查看自己的知识问答历史
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Param workId query string false "Work"
// @Success 200 {array} app.QuestionSummary
// @Failure 401,403,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioListQuestions
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/questions [get]
func (h QuestionsHandler) list(c *gin.Context) {
	rows, err := h.Questions.List(c.Request.Context(), scope(c, c.Query("workId")))
	if err != nil {
		questionError(c, err)
		return
	}
	c.JSON(200, rows)
}

// @Summary 查看复核过的回答、引用和模型尝试
// @Security SessionCookie
// @Tags studio
// @Produce json
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Param runId path string true "Run"
// @Param workId query string false "Work"
// @Success 200 {object} app.QuestionView
// @Failure 401,403,404,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioGetQuestion
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/questions/{runId} [get]
func (h QuestionsHandler) get(c *gin.Context) {
	row, err := h.Questions.View(c.Request.Context(), scope(c, c.Query("workId")), c.Param("runId"))
	if err != nil {
		questionError(c, err)
		return
	}
	c.JSON(200, row)
}

// @Summary 取消正在运行的知识问答
// @Security SessionCookie
// @Tags studio
// @Param workspaceId path string true "Workspace"
// @Param ipId path string true "IP"
// @Param runId path string true "Run"
// @Param workId query string false "Work"
// @Success 204
// @Failure 401,403,404,503 {object} Error
// @Failure 500 {object} httpapi.ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID studioCancelQuestion
// @Router /api/studio/workspaces/{workspaceId}/ips/{ipId}/knowledge/questions/{runId}/cancel [post]
func (h QuestionsHandler) cancel(c *gin.Context) {
	if err := h.Questions.Cancel(c.Request.Context(), scope(c, c.Query("workId")), c.Param("runId")); err != nil {
		questionError(c, err)
		return
	}
	c.Status(204)
}
