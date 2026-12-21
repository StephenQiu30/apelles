package agent

import (
	"github.com/StephenQiu30/apelles/backend/internal/agent/adapter/http/production"
	"github.com/StephenQiu30/apelles/backend/internal/agent/adapter/milvus"
	knowledgepg "github.com/StephenQiu30/apelles/backend/internal/agent/adapter/postgres/knowledge"
	"github.com/StephenQiu30/apelles/backend/internal/agent/application/knowledge"
	"github.com/StephenQiu30/apelles/backend/internal/creation"
	"github.com/StephenQiu30/apelles/backend/internal/identity"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ProductionRAG = knowledge.ProductionRAG
type ProductionScope = knowledge.ProductionScope
type EvidencePin = knowledge.EvidencePin
type EvidenceResult = knowledge.EvidenceResult
type ProductionEvidence = knowledge.ProductionEvidence

func NewProductionRAG(pool *pgxpool.Pool, authority *creation.Module, cfg Config) *ProductionRAG {
	return knowledge.NewProductionRAG(authority, knowledgepg.IndexJobs{Pool: pool}, milvus.New(cfg.MilvusURL, cfg.MilvusToken))
}
func RegisterKnowledgeRoutes(router gin.IRouter, rag *ProductionRAG, resolve identity.SessionResolver) {
	production.Handler{RAG: rag, Resolve: resolve}.RegisterRoutes(router)
}
