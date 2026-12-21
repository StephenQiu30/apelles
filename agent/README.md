# apelles Agent

内部 TypeScript 服务基于 NestJS 官方 CLI 脚手架，HTTP 使用官方 Fastify 适配器，由 Pi 执行工具循环，Vercel AI SDK 每轮调用一次模型。Kafka 是唯一消息队列，Agent 和本地 KRaft broker 使用仓库根目录的 Compose 网络。已有 Go 制作问答继续负责业务授权、检索、引用和费用。

## 使用现有 Docker 环境

在仓库根目录运行 `docker compose ls -a`，使用与现有后端相同的项目名。当前开发环境使用 `apelles-main`。已有 Agent 环境文件可直接复用，首次配置可复制示例。

```sh
export COMPOSE_PROJECT_NAME=apelles-main
test -f agent/.env || cp agent/.env.example agent/.env
docker compose --env-file agent/.env up --build -d --wait agent
curl -fsS http://127.0.0.1:3124/health
curl -fsS http://127.0.0.1:3124/ready
```

Compose 复用项目网络，启动 Agent 与单节点 Kafka，Kafka 数据保存在项目命名卷。broker 仅在容器网络内监听，默认地址为 `kafka:9092`。已有可达的明文 Kafka 集群时，将 `KAFKA_BROKERS` 填为其容器可达地址，使用 `docker compose --env-file agent/.env up --build --no-deps -d --wait agent` 直接连接。生产集群的认证和 TLS 待接入。

| 配置 | 用途 |
| --- | --- |
| `AGENT_PORT` | Compose 发布到宿主机的 HTTP 端口，默认 3124。容器内通过服务名与固定容器端口连接。 |
| `KAFKA_BROKERS` | 逗号分隔的引导地址。配置后，`/ready` 每次查询 broker 元数据，连接失败返回 503。`/health` 独立检查进程。 |
| `AGENT_SERVICE_TOKEN` | 内部 HTTP 服务鉴权，调用方发送 Bearer 令牌。 |
| `AI_GATEWAY_MODEL`、`AI_GATEWAY_API_KEY` | 上游模型 ID 和密钥。Vercel AI Gateway 的模型 ID 使用 `provider/model`。 |
| `AI_GATEWAY_BASE_URL` | 留空使用 Vercel AI Gateway，可改为容器可达的 OpenAI Chat Completions 兼容地址。 |
| `AGENT_MAX_TURNS`、`AGENT_RUN_TIMEOUT_MS` | 覆盖角色默认的 8 轮与 60 秒运行上限。 |

`POST /internal/runs` 接受 JSON 请求体 `{"prompt":"用一句话解释什么是分镜。"}`，完成后返回 `{"text":"…"}`。每次请求独立创建 Pi 上下文，客户端断开会取消本次运行。未配置服务令牌或模型时返回 503。

## 工程目录

服务按 NestJS 官方推荐的 Feature-Module（特性模块）架构组织，每个业务能力自包含自己的 Module、Controller、Service、Tools 与角色策略，`AppModule` 仅作为纯净组合根：

| 路径 | 当前职责 |
| --- | --- |
| `src/main.ts`、`src/app.module.ts` | NestFactory + Fastify 进程入口与纯净根模块（仅组合导入特性模块）。 |
| `src/common/` | `@Global()` 横切模块：Fastify HTTP 适配器与 `ServiceTokenGuard` 服务令牌守卫。 |
| `src/core/` | `@Global()` 核心底座：`ConfigModule` 类型化配置、`ShutdownService` 停机广播、`KafkaProbe`、`ModelGatewayService`（真流式 Vercel AI SDK 网关）与唯一 Pi `agent_loop.ts`。 |
| `src/health/` | `HealthModule`：独立进程存活 `/health` 与就绪 `/ready` 检查。 |
| `src/routing/` | `RoutingModule`：L0/L1/L2 三层意图识别与自适应路由。 |
| `src/memory/` | `MemoryModule`：短期情景记忆、长期语义记忆（`MEMORY_STORE` 自定义 Provider 切换内存/Go 持久存储）、L1/L2 上下文压缩引擎、记忆工具与 `/internal/memories` 接口。 |
| `src/capabilities/` | `CapabilitiesModule`：Skills 渐进式披露与版本锁定（`skills/`）、统一工具策略与 HITL 审批护栏（`tools/`）、MCP Client 白名单/命名空间/防 Rug-Pull 治理（`mcp/`）。 |
| `src/runs/` | `RunsModule`：单 Agent 同步（`POST /internal/runs`）与流式 SSE（`POST /internal/runs/stream`）运行编排。 |
| `src/knowledge/` | `KnowledgeModule`：独立知识问答模块（`POST /internal/knowledge-runs`），通过一次性回调桥接 Go 授权 `search`/`read`/计费。 |
| `src/multi_agent/` | `MultiAgentModule`：受限父子委派（`RootDelegationCoordinator`）、`delegate_subagent` 与并行取证+独立复核流水线（`POST /internal/multi-agent/runs`）。 |
| `src/tasks/` | `TasksModule`：Kafka 步骤消费（含毒丸保护）、租约冲突退避与 Go 任务回执。 |
| `tests/`、`tests/integration/`、`tests/evals/` | 协议/能力/记忆/多智能体单元测试、真实 Kafka 集成测试与 023 四轮对照自动化评测。 |

`consumeSteps` 从指定消费组的已提交位置恢复，对新组从最早消息开始。消息 key 使用根运行 ID，消息体包含 `version`、`eventId`、`runId`、`stepId`。处理函数应在 Go 持久记录结果后返回。校验失败、业务处理失败或取消时，该条消息可重投。默认主题为 `apelles.agent.steps`，可从订阅配置覆盖。当前启动入口运行 HTTP 和 Kafka 探针，设置 `AGENT_TASKS_ENABLED=true` 后启用正式订阅及 Go 步骤回执。[通用智能体服务设计](../workspace/content/design/022-通用智能体服务目录与编排设计.md)

工程使用 `nest new --package-manager pnpm --language ts --strict` 生成的配置。新增模块或控制器使用本地 CLI，例如在仓库根目录运行 `pnpm -C agent exec nest generate module <名称>`。开发热重载使用 `pnpm -C agent dev`，生产构建使用 `pnpm -C agent build`。测试集中在 `tests/`。[Nest CLI](https://docs.nestjs.com/cli/usages) · [Nest Fastify 适配器](https://docs.nestjs.com/techniques/performance)

## 异步任务

启用时给 Go 和 Agent 传入同一套配置。设置 `AGENT_TASKS_ENABLED=true`、共享 `AGENT_SERVICE_TOKEN` 和可用模型网关配置。Go 通过 `KAFKA_BROKERS` 发送到 `AGENT_TASK_TOPIC`，NestJS 通过 `AGENT_TASK_GROUP` 消费并将回执发送到 `AGENT_BACKEND_URL`。本地使用一个 Kafka 分区和单个副本。同一部署保留稳定的消费组 ID。

在已有 PostgreSQL 数据卷上，只将 `schema.sql` 末尾的 Agent 任务增量 DDL 应用一次。Compose 创建新库时直接使用完整 schema。

```sh
sed -n '/^CREATE TABLE IF NOT EXISTS agent_tasks (/,$p' backend/schema.sql | sed '/^COMMIT;/d' | \
  docker compose exec -T postgres psql -X -1 -v ON_ERROR_STOP=1 -U apelles -d apelles
docker compose up -d --wait kafka
docker compose exec -T kafka /opt/kafka/bin/kafka-topics.sh \
  --bootstrap-server kafka:9092 --create --if-not-exists \
  --topic apelles.agent.steps --partitions 1 --replication-factor 1
docker compose --env-file agent/.env up --build -d --wait backend agent
```

| Go 内部接口 | 契约 |
| --- | --- |
| `POST /internal/agent/tasks` | Bearer 服务令牌，JSON 字段 `requestId` 和 `prompt`。相同输入和请求键返回既有任务，键相同而内容不同返回 409。 |
| `GET /internal/agent/tasks/:id` | 查询任务状态、尝试次数、结果与结束时间。 |
| `POST /internal/agent/steps/claim` | 消费者发送 Kafka 事件，Go 对未执行步骤签发一次带租期的执行令牌。 |
| `POST /internal/agent/tasks/:id/steps/:stepId/receipt` | 执行者用令牌提交结果。相同回执重试成功，冲突回执返回 409。 |

首条链路执行一个 Pi 步骤。Go 将任务、步骤和待发布事件在同一事务提交，由本进程的发布器发送至 Kafka。消费者收到已完成结果或 Go 持久化回执后才确认 offset。进程在回执前中断且租期已过时，重投将状态记为 `execution_unknown`，保留单次尝试记录供核对。

## 验证

在同一 Compose 项目中运行 Kafka 集成测试。它创建独立测试主题和消费组，验证处理失败与重启后的消费位置，并清理测试主题。挂载目录仅供测试容器读取。

```sh
docker compose run --rm --no-deps -T \
  -e KAFKA_TEST_BROKERS=kafka:9092 \
  -v ./agent/tests:/app/tests:ro \
  agent node --test tests/integration/kafka.test.ts
```

使用 Node.js 24.19 或以上版本在宿主机检查手写 TypeScript，协议测试通过 Nest 官方测试模块加载应用，模型上游使用本地样例。

```sh
pnpm -C agent install --frozen-lockfile
pnpm -C agent lint
pnpm -C agent format:check
pnpm -C agent types:check
pnpm -C agent test
pnpm -C agent build
```
