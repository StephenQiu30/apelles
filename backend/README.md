# apelles backend

单一 Go 应用。入口位于 `cmd/apelles/`，业务实现与测试目录见[工程目录](../workspace/02-项目工程说明.md#目录)。

## 本地启动

在仓库根目录执行：

```sh
docker compose up --build -d frontend
```

Compose 启动 PostgreSQL、后端和前端。应用入口为 `http://127.0.0.1:3121`，后端就绪检查为 `http://127.0.0.1:3123/api/health`，Swagger 为 `http://127.0.0.1:3123/swagger/index.html`。

`schema.sql` 是数据库结构的唯一事实源。Compose 在数据库卷首次初始化时应用它。原生运行时，在本目录将 `DATABASE_URL` 指向一个空 PostgreSQL 数据库并执行：

```sh
make init-db
SWAGGER_ENABLED=true make run
```

`HTTP_ADDR` 默认为 `127.0.0.1:3123`。按需同时设置 `BOOTSTRAP_ADMIN_EMAIL` 与 `BOOTSTRAP_ADMIN_PASSWORD` 创建本地管理员。涉及付费回调或媒体签发时，通过 `PAYMENT_WEBHOOK_SECRET` 和 `PLAYBACK_SIGNING_SECRET` 提供对应密钥。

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

`make generate` 生成一份 Swagger。进程启动依赖已初始化的数据库。用 `TEST_DATABASE_URL` 指向隔离且已初始化的数据库，可运行 `tests/` 中的数据库集成验收。
