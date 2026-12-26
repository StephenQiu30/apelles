# apelles backend

单一 Go 应用。入口位于 `cmd/apelles/`，业务实现与测试目录见[工程目录](../workspace/02-项目工程说明.md#目录)。

## 本地启动

只启动后端时，先在本目录把 `DATABASE_URL` 指向独立的 PostgreSQL。只对空库执行一次 `make init-db`，再启动服务。

```sh
make init-db
AGENT_ENABLED=false SWAGGER_ENABLED=true make run
```

默认监听 `127.0.0.1:3123`，可通过 `HTTP_ADDR` 修改。[就绪检查](http://127.0.0.1:3123/api/health)只检查数据库。需要联调页面时，可从仓库根目录执行 `docker compose up --build -d frontend`。Compose 在首次初始化数据库卷时应用 `schema.sql`。

按需同时设置 `BOOTSTRAP_ADMIN_EMAIL` 与 `BOOTSTRAP_ADMIN_PASSWORD` 创建本地管理员。涉及付费回调或媒体签发时，通过 `PAYMENT_WEBHOOK_SECRET` 和 `PLAYBACK_SIGNING_SECRET` 提供对应密钥。

## 后端基础能力

- `internal/infra/postgres` 管理一个连接池。GORM 通过 `stdlib.OpenDBFromPool` 使用 pgx 的连接预算，按需在连接串中配置 `pool_max_conns`。表结构只由 [schema.sql](./schema.sql) 定义，启动时检查结构，不执行迁移。进程退出先关闭 SQL 桥接，再关闭 pgx。
- 新增数据访问写在业务模块的 PostgreSQL 适配器里。普通会话操作使用 GORM。改密、停用账号时，撤销会话沿用账号写入的同一笔 pgx 事务。不要在事务里从连接池另取句柄。
- `internal/infra/httpapi` 校验单个 JSON 对象和 Gin 的 `binding` 标签。默认上限 1 MiB，部分路由另有更小的限制。成功直接返回声明的 DTO 或空的 204。通用错误使用 `error`、可选 `message` 和 `requestId`。每个响应都带 `X-Request-ID`，业务幂等键由各模块单独验证。
- `POST /api/identity/sessions` 签发 HttpOnly 的 `ai2_session`，`GET /api/identity/me` 查询当前身份，`DELETE /api/identity/sessions/current` 撤销会话。HTTPS 环境设置 `COOKIE_SECURE=true`。身份模块校验登录态，资源权限由所属模块判断。浏览器通过同源路径写入，限流默认使用直连地址。

依赖方向和模块职责见[工程规范](../workspace/content/03-项目文档与设计规范.md#工程规范与目录设计)，事务和交付流程见[后端工程设计](../workspace/content/design/034-后端工程生命周期与交付设计.md)。

## 制作知识问答

本地试点可在根目录执行 `MILVUS_URL=http://milvus:19530 docker compose --profile knowledge up -d --build milvus frontend`。Milvus 仅在 Compose 网络中提供检索服务。原生测试使用隔离的 `TEST_DATABASE_URL` 与 `TEST_MILVUS_URL` 运行 `go test -race ./tests/agent -run "TestMilvus|TestPublishedAndRemixEvidenceScope" -count=1 -v`。

在 IP 工作台提问。Go 使用 `AI_KNOWLEDGE_PROVIDER` 和 `AI_KNOWLEDGE_MODEL` 选取已启用的目录模型，沿用该供应商的密钥和地址。例如可指定 `deepseek` 与 `deepseek-chat`。资料索引通过 `MILVUS_URL` 连接 Milvus 2.6 的 REST v2 服务，启用认证时设置 `MILVUS_TOKEN`。Go 会创建集合，按已批准设定、获准剧本及制作素材标题建立索引。IP 负责人可在设定或素材库查看处理状态、重试和调整文本用途。检索组合 BM25 和本地 256 维字符特征，使用 RRF 排序。问答循环由独立的 `agent/`（NestJS + Pi）服务执行：通过 `AGENT_SERVICE_URL`、`AGENT_SERVICE_TOKEN` 和 `AGENT_CALLBACK_URL` 对接 Go 的一次性回调桥接接口（`POST /internal/agent/knowledge-runs/:runId/bridge`），Go 继续持有授权检索、读原文、引文核验与计费事实。若需关闭全部 Agent 能力且不影响其他业务域，可设置 `AGENT_ENABLED=false`。独立开发环境可在不配置供应商密钥时启用 `AI_ALLOW_LOCAL_SIMULATION=true` 验证工具往返。

## 制作素材存储

登记素材时使用启用版本控制的私有腾讯 COS 桶。设置 `COS_BUCKET_URL`、`COS_SECRET_ID` 和 `COS_SECRET_KEY`。使用临时凭证时另设 `COS_SESSION_TOKEN`。桶的 CORS 规则须允许业务前端的来源执行 PUT，并允许 `Content-Type` 和 `x-cos-acl` 请求头。上传请求由浏览器直传，私有预览和下载由 Go 核验当前许可后读取登记时的对象版本。未配置桶也可使用工作区和设定库。[COS 预签名上传](https://intl.cloud.tencent.com/zh/document/product/436/31528)

## 审片与成片

从单集的「审片与发布」确认分镜。Go 记录冻结版本和镜头意见，制作域取得渲染任务后调用 Remotion，读取固定版本的画面与音频，把字幕烧录到 MP4 并写入私有 COS。发布者可以在审核页检查成片和公开拆解。撤回许可后，旧媒体链接重新鉴权。

镜像内已包含运行文件。原生启动时，`make run` 按包锁安装 Remotion。按本机安装位置设置 `STUDIO_RENDER_BROWSER` 指向 Chromium 或 Chrome 可执行文件。从其他目录启动 Go 时，用 `STUDIO_RENDER_RUNTIME` 指向上述执行器目录。平台首版输出 1280 × 720、25 fps 的 H.264/AAC MP4，单次合成最长 5 分钟素材。镜头渲染上限、排队及执行耗时见[成片实施记录](../workspace/content/plan/011-剧本分镜与成片制作实施计划.md)。

## 生成与验证

```sh
make generate
make check build
```

`make generate` 从 Go DTO 和 Swaggo 注解生成 `api/docs.go` 与 `api/swagger.json`，生成物由 Git 忽略。设置 `SWAGGER_ENABLED=true` 后可访问 [Swagger UI](http://127.0.0.1:3123/swagger/index.html) 和 [JSON 契约](http://127.0.0.1:3123/swagger/doc.json)。浏览器先调用登录接口，之后自动携带同源 Cookie。

`go test ./tests/app -run TestSwaggerMatchesRouter` 可独立检查路由、唯一操作 ID、请求 ID 响应头和需要登录的接口。完整验收前，将 `TEST_DATABASE_URL` 指向已初始化的隔离库。不要把测试指向业务库。
