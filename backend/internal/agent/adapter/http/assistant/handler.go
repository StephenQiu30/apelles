package assistant

import (
	providerapi "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/provider"
	usageapp "github.com/StephenQiu30/apelles/backend/internal/agent/application/usage"
)

// Handler serves the Agent governance and model catalog HTTP API.
type Handler struct {
	audit           QuestionAuditStore
	sessionResolver SessionResolver
	usageService    *usageapp.Service
	modelClient     *providerapi.Client
}

// NewHandler connects the Agent governance services to the HTTP API.
func NewHandler(resolve SessionResolver, usage *usageapp.Service, model *providerapi.Client, audit QuestionAuditStore) *Handler {
	return &Handler{
		audit:           audit,
		sessionResolver: resolve,
		usageService:    usage,
		modelClient:     model,
	}
}
