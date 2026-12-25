-- CreateEnum
CREATE TYPE "DurableRecordType" AS ENUM ('conversation', 'entry', 'task', 'submission', 'document');

-- CreateEnum
CREATE TYPE "DurableTaskStatus" AS ENUM ('pending', 'running', 'waiting', 'sleeping', 'completing', 'terminal');

-- CreateEnum
CREATE TYPE "DurableSubmissionStatus" AS ENUM ('queued', 'placed', 'done', 'unanswered');

-- CreateEnum
CREATE TYPE "DurableDocScopeKind" AS ENUM ('session', 'conversation', 'task');

-- CreateEnum
CREATE TYPE "DurableDocRevisionKind" AS ENUM ('base', 'delta');

-- CreateEnum
CREATE TYPE "MemoryScope" AS ENUM ('user', 'workspace');

-- CreateEnum
CREATE TYPE "MemoryKind" AS ENUM ('preference', 'fact', 'decision', 'constraint');

-- CreateEnum
CREATE TYPE "MemoryStatus" AS ENUM ('active', 'superseded', 'revoked', 'deleted');

-- CreateEnum
CREATE TYPE "McpTransportKind" AS ENUM ('streamable_http', 'stdio');

-- CreateTable
CREATE TABLE "durable_metadata" (
    "singleton" INTEGER NOT NULL DEFAULT 1,
    "next_id" BIGINT NOT NULL DEFAULT 2,
    "next_seq" BIGINT NOT NULL DEFAULT 1,

    CONSTRAINT "durable_metadata_pkey" PRIMARY KEY ("singleton")
);

-- CreateTable
CREATE TABLE "durable_record_ids" (
    "id" BIGINT NOT NULL,
    "record_type" "DurableRecordType" NOT NULL,

    CONSTRAINT "durable_record_ids_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "durable_conversations" (
    "id" BIGINT NOT NULL,
    "owner_conversation_id" BIGINT,
    "owner_task_id" BIGINT,
    "record" TEXT NOT NULL,

    CONSTRAINT "durable_conversations_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "durable_entries" (
    "id" BIGINT NOT NULL,
    "conversation_id" BIGINT NOT NULL,
    "head" BIGINT,
    "commit_seq" BIGINT NOT NULL,
    "record" TEXT NOT NULL,

    CONSTRAINT "durable_entries_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "durable_tasks" (
    "id" BIGINT NOT NULL,
    "conversation_id" BIGINT NOT NULL,
    "kind" TEXT NOT NULL,
    "status" "DurableTaskStatus" NOT NULL,
    "abort_requested" BOOLEAN NOT NULL DEFAULT false,
    "background" BOOLEAN NOT NULL DEFAULT false,
    "record" TEXT NOT NULL,

    CONSTRAINT "durable_tasks_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "durable_submissions" (
    "id" BIGINT NOT NULL,
    "conversation_id" BIGINT NOT NULL,
    "request_id" TEXT,
    "status" "DurableSubmissionStatus" NOT NULL,
    "record" TEXT NOT NULL,

    CONSTRAINT "durable_submissions_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "durable_documents" (
    "id" BIGINT NOT NULL,
    "kind" TEXT NOT NULL,
    "family" BOOLEAN NOT NULL,
    "key_value" TEXT NOT NULL,
    "scope_kind" "DurableDocScopeKind" NOT NULL,
    "owner_id" BIGINT NOT NULL,
    "created_at" BIGINT NOT NULL,
    "retired_at" BIGINT,
    "record" TEXT NOT NULL,

    CONSTRAINT "durable_documents_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "durable_document_revisions" (
    "document_id" BIGINT NOT NULL,
    "seq" BIGINT NOT NULL,
    "kind" "DurableDocRevisionKind" NOT NULL,
    "version" INTEGER NOT NULL,
    "content" TEXT NOT NULL,

    CONSTRAINT "durable_document_revisions_pkey" PRIMARY KEY ("document_id","seq")
);

-- CreateTable
CREATE TABLE "agent_conversation_meta" (
    "conversation_id" BIGINT NOT NULL,
    "workspace_id" VARCHAR(128) NOT NULL,
    "user_id" VARCHAR(64) NOT NULL,
    "session_key" VARCHAR(128) NOT NULL,
    "role" VARCHAR(64) NOT NULL DEFAULT 'assistant',
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL,

    CONSTRAINT "agent_conversation_meta_pkey" PRIMARY KEY ("conversation_id")
);

-- CreateTable
CREATE TABLE "agent_memories" (
    "id" UUID NOT NULL,
    "workspace_id" VARCHAR(128) NOT NULL,
    "user_id" VARCHAR(64) NOT NULL,
    "scope" "MemoryScope" NOT NULL,
    "kind" "MemoryKind" NOT NULL,
    "summary" VARCHAR(2000) NOT NULL,
    "tags" TEXT[] DEFAULT ARRAY[]::TEXT[],
    "source_run_id" VARCHAR(128) NOT NULL DEFAULT '',
    "source_refs" JSONB NOT NULL DEFAULT '[]',
    "importance" SMALLINT NOT NULL DEFAULT 3,
    "status" "MemoryStatus" NOT NULL DEFAULT 'active',
    "expires_at" TIMESTAMPTZ,
    "last_recalled_at" TIMESTAMPTZ,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL,

    CONSTRAINT "agent_memories_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "agent_skills" (
    "id" VARCHAR(64) NOT NULL,
    "name" VARCHAR(128) NOT NULL,
    "description" VARCHAR(512) NOT NULL,
    "enabled" BOOLEAN NOT NULL DEFAULT false,
    "current_version_id" UUID,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL,

    CONSTRAINT "agent_skills_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "agent_skill_versions" (
    "id" UUID NOT NULL,
    "skill_id" VARCHAR(64) NOT NULL,
    "content_hash" CHAR(64) NOT NULL,
    "runtime_tag" VARCHAR(64) NOT NULL DEFAULT 'apelles-agent',
    "body" TEXT NOT NULL,
    "tags" TEXT[] DEFAULT ARRAY[]::TEXT[],
    "recommended_tools" TEXT[] DEFAULT ARRAY[]::TEXT[],
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "agent_skill_versions_pkey" PRIMARY KEY ("id")
);

-- CreateTable
CREATE TABLE "agent_skill_files" (
    "version_id" UUID NOT NULL,
    "relative_path" VARCHAR(256) NOT NULL,
    "content_hash" CHAR(64) NOT NULL,
    "content" TEXT NOT NULL,

    CONSTRAINT "agent_skill_files_pkey" PRIMARY KEY ("version_id","relative_path")
);

-- CreateTable
CREATE TABLE "agent_run_skill_pins" (
    "conversation_id" BIGINT NOT NULL,
    "skill_id" VARCHAR(64) NOT NULL,
    "version_id" UUID NOT NULL,
    "content_hash" CHAR(64) NOT NULL,
    "pinned_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,

    CONSTRAINT "agent_run_skill_pins_pkey" PRIMARY KEY ("conversation_id","skill_id")
);

-- CreateTable
CREATE TABLE "agent_mcp_servers" (
    "id" VARCHAR(64) NOT NULL,
    "transport" "McpTransportKind" NOT NULL,
    "endpoint" VARCHAR(1024) NOT NULL,
    "enabled" BOOLEAN NOT NULL DEFAULT false,
    "allowed_tools" TEXT[] DEFAULT ARRAY[]::TEXT[],
    "pinned_schema_hashes" JSONB NOT NULL DEFAULT '{}',
    "default_risk_level" VARCHAR(32) NOT NULL DEFAULT 'write_reversible',
    "requires_approval" BOOLEAN NOT NULL DEFAULT true,
    "timeout_ms" INTEGER NOT NULL DEFAULT 15000,
    "created_at" TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMPTZ NOT NULL,

    CONSTRAINT "agent_mcp_servers_pkey" PRIMARY KEY ("id")
);

-- CreateIndex
CREATE INDEX "durable_conversations_owner_conv_idx" ON "durable_conversations"("owner_conversation_id", "id");

-- CreateIndex
CREATE INDEX "durable_conversations_owner_task_idx" ON "durable_conversations"("owner_task_id", "id");

-- CreateIndex
CREATE INDEX "durable_entries_conv_id_desc_idx" ON "durable_entries"("conversation_id", "id" DESC);

-- CreateIndex
CREATE INDEX "durable_entries_conv_head_idx" ON "durable_entries"("conversation_id", "head", "id" DESC);

-- CreateIndex
CREATE INDEX "durable_tasks_status_idx" ON "durable_tasks"("status", "id");

-- CreateIndex
CREATE INDEX "durable_tasks_conv_idx" ON "durable_tasks"("conversation_id", "id");

-- CreateIndex
CREATE INDEX "durable_tasks_kind_idx" ON "durable_tasks"("kind", "id");

-- CreateIndex
CREATE INDEX "durable_tasks_abort_idx" ON "durable_tasks"("abort_requested", "id");

-- CreateIndex
CREATE INDEX "durable_tasks_bg_idx" ON "durable_tasks"("background", "id");

-- CreateIndex
CREATE INDEX "durable_submissions_req_idx" ON "durable_submissions"("conversation_id", "request_id");

-- CreateIndex
CREATE INDEX "durable_submissions_conv_idx" ON "durable_submissions"("conversation_id", "id");

-- CreateIndex
CREATE INDEX "durable_submissions_status_idx" ON "durable_submissions"("status", "id");

-- CreateIndex
CREATE INDEX "durable_docs_address_idx" ON "durable_documents"("kind", "scope_kind", "owner_id", "family", "key_value", "created_at" DESC, "retired_at");

-- CreateIndex
CREATE INDEX "durable_docs_scope_idx" ON "durable_documents"("scope_kind", "owner_id", "id");

-- CreateIndex
CREATE INDEX "durable_docs_scope_kind_idx" ON "durable_documents"("scope_kind", "owner_id", "kind", "id");

-- CreateIndex
CREATE INDEX "durable_doc_revisions_kind_idx" ON "durable_document_revisions"("document_id", "kind", "seq" DESC);

-- CreateIndex
CREATE INDEX "agent_conv_meta_lookup_idx" ON "agent_conversation_meta"("workspace_id", "user_id", "updated_at" DESC);

-- CreateIndex
CREATE UNIQUE INDEX "agent_conv_meta_scope_key_uq" ON "agent_conversation_meta"("workspace_id", "user_id", "session_key");

-- CreateIndex
CREATE INDEX "agent_memories_user_idx" ON "agent_memories"("workspace_id", "user_id", "status", "updated_at" DESC);

-- CreateIndex
CREATE INDEX "agent_memories_workspace_idx" ON "agent_memories"("workspace_id", "scope", "status", "importance" DESC, "updated_at" DESC);

-- CreateIndex
CREATE UNIQUE INDEX "agent_skill_versions_hash_uq" ON "agent_skill_versions"("skill_id", "content_hash");

-- AddForeignKey
ALTER TABLE "durable_document_revisions" ADD CONSTRAINT "durable_document_revisions_document_id_fkey" FOREIGN KEY ("document_id") REFERENCES "durable_documents"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "agent_conversation_meta" ADD CONSTRAINT "agent_conversation_meta_conversation_id_fkey" FOREIGN KEY ("conversation_id") REFERENCES "durable_conversations"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "agent_skill_versions" ADD CONSTRAINT "agent_skill_versions_skill_id_fkey" FOREIGN KEY ("skill_id") REFERENCES "agent_skills"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "agent_skill_files" ADD CONSTRAINT "agent_skill_files_version_id_fkey" FOREIGN KEY ("version_id") REFERENCES "agent_skill_versions"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "agent_run_skill_pins" ADD CONSTRAINT "agent_run_skill_pins_skill_id_fkey" FOREIGN KEY ("skill_id") REFERENCES "agent_skills"("id") ON DELETE CASCADE ON UPDATE CASCADE;

-- AddForeignKey
ALTER TABLE "agent_run_skill_pins" ADD CONSTRAINT "agent_run_skill_pins_version_id_fkey" FOREIGN KEY ("version_id") REFERENCES "agent_skill_versions"("id") ON DELETE RESTRICT ON UPDATE CASCADE;
