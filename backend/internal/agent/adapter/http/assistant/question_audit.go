package assistant

import (
	"context"

	app "github.com/StephenQiu30/apelles/backend/internal/agent/application/agent"
	"github.com/gin-gonic/gin"
)

type QuestionAuditStore interface {
	Audit(context.Context) ([]app.QuestionAudit, error)
}

// @Summary 查看最近知识问答的执行阶段和模型回执
// @Security SessionCookie
// @Tags Governance
// @Produce json
// @Success 200 {array} app.QuestionAudit
// @Failure 401,403,500,503 {object} ErrorResponse
// @Header all {string} X-Request-ID "Server request identifier"
// @ID assistantQuestionAudit
// @Router /api/assistant/governance/knowledge-runs [get]
func (m *Handler) questionAudit(c *gin.Context) {
	if _, ok := m.requireAdmin(c); !ok {
		return
	}
	if m.audit == nil {
		fail(c, 503, "audit_unavailable", "运行记录暂不可用")
		return
	}
	rows, err := m.audit.Audit(c.Request.Context())
	if err != nil {
		fail(c, 503, "audit_unavailable", "运行记录暂不可用")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(200, rows)
}
