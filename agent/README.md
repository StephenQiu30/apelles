# apelles Agent

独立 TypeScript 智能体运行时服务，基于 **NestJS 12 + Fastify 5 + Pi Native (`@earendil-works/pi-*@1.11.0`) + Prisma 7 (`@prisma/adapter-pg`)** 原生构建。

- **Pi Native**：彻底移除 Vercel AI SDK 桥接层；使用 `@earendil-works/pi-ai` 原生 Provider 与 `Models` 集合、`@earendil-works/pi-durable` 持久对话/任务/压缩/HITL 信号引擎、`@earendil-works/pi-schema` 零 `eval` 参数与请求校验、`@earendil-works/pi-mcp` 官方 MCP 客户端。
- **Prisma + PostgreSQL**：复用本机或 Compose PostgreSQL 实例，通过独立 PostgreSQL `agent` schema（`agent/prisma/schema.prisma`）持久化 Pi Durable 原生 8 张核心表及 `AgentConversationMeta`、`AgentMemory`、`AgentSkill*`、`AgentMcpServer` 业务表；`PrismaDurableStorage` 通过 `@earendil-works/pi-durable/testing` 官方 32 项存储一致性套件验证。
- **Go 职责边界**：Go `backend/internal/agent/` 仅保留业务身份/工作区权限校验、Milvus 知识检索与原文读取授权回调、计费/预算账本与 Kafka 步骤派发入口。

## 本地与 Docker 开发

本机开发复用已有 PostgreSQL（默认连接 `postgres://apelles:apelles-local@127.0.0.1:5432/apelles?schema=agent`）：

```sh
pnpm -C agent install --frozen-lockfile
pnpm -C agent prisma:generate
AGENT_DATABASE_URL="postgres://apelles:apelles-local@127.0.0.1:5432/apelles?schema=agent" pnpm -C agent prisma:migrate
pnpm -C agent dev
```

使用根目录 Docker Compose：

```sh
test -f agent/.env || cp agent/.env.example agent/.env
docker compose --profile agent --env-file agent/.env up --build -d --wait agent
curl -fsS http://127.0.0.1:3124/health
curl -fsS http://127.0.0.1:3124/ready
```

| 环境变量 | 用途 |
| --- | --- |
| `AGENT_PORT` | HTTP 监听端口，默认 `3124`。 |
| `AGENT_SERVICE_TOKEN` | 内部接口 Bearer 鉴权令牌。 |
| `AGENT_DATABASE_URL` | PostgreSQL 连接串（默认使用独立 `schema=agent`）。 |
| `AGENT_STORAGE_MODE` | `prisma`（默认，PostgreSQL 持久化）或 `memory`（单测隔离模式）。 |
| `PI_DEFAULT_PROVIDER`、`PI_DEFAULT_MODEL` | 默认 Pi Provider（如 `vercel-ai-gateway`、`openai`、`anthropic`、`deepseek`、`google`、`openrouter`）与模型 ID；对应 API Key 由 `@earendil-works/pi-ai` 原生从标准环境变量解析。 |
| `PI_CUSTOM_BASE_URL`、`PI_CUSTOM_API_KEY` | 可选：通过 `pi-ai` 原生 `createProvider()` 挂载自定义 OpenAI Chat Completions 兼容端点。 |
| `KAFKA_BROKERS`、`AGENT_TASKS_ENABLED` | 可选：Kafka 步骤消费与 Go 幂等回执开关。 |

## 模块目录

| 路径 | 职责 |
| --- | --- |
| `prisma/schema.prisma`、`prisma.config.ts` | PostgreSQL `agent` schema 唯一模型定义与迁移历史。 |
| `src/main.ts`、`src/app.module.ts` | NestFactory + Fastify 进程入口与纯净根模块。 |
| `src/common/` | `@Global()` 横切底座：`FastifyAdapter`、`ServiceTokenGuard`、`PiSchemaValidationPipe`、`AgentExceptionFilter`。 |
| `src/core/` | `@Global()` `pi-schema` 类型化配置、`ShutdownService`、`KafkaProbe`。 |
| `src/prisma/` | `@Global()` `PrismaModule` 与 `@prisma/adapter-pg` `PrismaService`。 |
| `src/pi/` | `@Global()` Pi Native 核心：`ModelsService`、`PrismaDurableStorage`、`DurableHarnessService`、`CoreGuardExtension`、`ApprovalGateExtension`。 |
| `src/health/` | `GET /health` 与 `GET /ready`（核对 Harness、PostgreSQL 与可选 Kafka）。 |
| `src/routing/` | L0/L1 意图路由，动态配置 Pi Durable `thinkingLevel` 与技能推荐。 |
| `src/memory/` | Prisma `AgentMemory` 长期记忆、来源撤回与 Pi Durable `MemoryExtension`。 |
| `src/skills/` | `.agents/skills/`（仅 `metadata.runtime: apelles-agent`）同步至 Prisma 不可变版本表与 `SkillsExtension` 渐进披露。 |
| `src/mcp/` | 基于 `@earendil-works/pi-mcp` 与 Prisma `AgentMcpServer` 的白名单与 SHA-256 防 Rug-Pull 治理。 |
| `src/conversations/` | Durable 会话 REST、原生 NestJS `@Sse()` `watch()` 流式订阅、HITL `POST /internal/signals/:taskId` 与 `POST /internal/runs` 兼容入口。 |
| `src/knowledge/` | `POST /internal/knowledge-runs`：隔离 Durable 会话 + Go 授权 `search`/`read` 回调工具。 |
| `src/multi-agent/` | Pi Durable 原生 Task-owned `SubagentExtension`（`delegate_subagent`）与 `ResearchVerifyTask` 并行取证/复核状态机。 |
| `src/tasks/` | Kafka 步骤消费（`pi-schema` 校验）与 Go 租约/回执。 |

## 验证命令

```sh
pnpm -C agent lint
pnpm -C agent format:check
pnpm -C agent types:check
pnpm -C agent test
pnpm -C agent test:integration
pnpm -C agent build
```
