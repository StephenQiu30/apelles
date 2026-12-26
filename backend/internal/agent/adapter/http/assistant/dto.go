package assistant

import (
	"time"

	"github.com/StephenQiu30/apelles/backend/internal/infra/httpapi"
	"github.com/gin-gonic/gin"
)

// UpdateModelRequest defines admin updates to a model's enabled status or price version.
type UpdateModelRequest struct {
	DisplayName         *string    `json:"displayName,omitempty"`
	PriceVersion        *string    `json:"priceVersion,omitempty" example:"v2-2026-12"`
	PromptPricePerK     *int       `json:"promptPricePerK,omitempty" example:"1"`
	CompletionPricePerK *int       `json:"completionPricePerK,omitempty" example:"2"`
	EffectiveFrom       *time.Time `json:"effectiveFrom,omitempty"`
	ExpiresAt           *time.Time `json:"expiresAt,omitempty"`
	Enabled             *bool      `json:"enabled,omitempty"`
}

// UpdateBudgetConfigRequest defines admin budget configuration overrides.
type UpdateBudgetConfigRequest struct {
	UserDailyQuestions    *int `json:"userDailyQuestions,omitempty"`
	UserPerMinute         *int `json:"userPerMinute,omitempty"`
	UserConcurrency       *int `json:"userConcurrency,omitempty"`
	PlatformConcurrency   *int `json:"platformConcurrency,omitempty"`
	MaxSingleReserveCents *int `json:"maxSingleReserveCents,omitempty"`
	UserDailyCents        *int `json:"userDailyCents,omitempty"`
	PlatformDailyCents    *int `json:"platformDailyCents,omitempty"`
	PlatformMonthlyCents  *int `json:"platformMonthlyCents,omitempty"`
	BackgroundDailyCents  *int `json:"backgroundDailyCents,omitempty"`
	AlertThresholdPct     *int `json:"alertThresholdPct,omitempty"`
}

// PauseAIRequest defines admin toggle for pausing/resuming new AI requests.
type PauseAIRequest struct {
	Paused bool   `json:"paused"`
	Reason string `json:"reason" example:"上游供应商故障，临时暂停新 AI 请求"`
}

// ResolveReconciliationRequest defines admin resolution of an unknown-cost item.
type ResolveReconciliationRequest struct {
	ResolvedCents int    `json:"resolvedCents" example:"8"`
	Note          string `json:"note" example:"已核对供应商账单并确认实际费用"`
}

// StandardResponse wraps simple action confirmation responses.
type StandardResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// ErrorResponse represents a structured API error response.
type ErrorResponse struct {
	Code int `json:"code"`
	httpapi.ErrorResponse
}

func fail(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, ErrorResponse{
		Code: status, ErrorResponse: httpapi.NewError(c, code, message),
	})
}
