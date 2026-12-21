# apelles 前端

使用 Next.js、React、TypeScript strict、Tailwind CSS 和通过官方 CLI 引入的 shadcn/ui Radix 组件。业务首页为原创 IP 孵化中心，社区入口为 `/community`。原创 IP 首版设计见[知识库现行专题](../workspace/content/00-文档导航.md#学屿原创-ip-制作与共创-saas)。

使用 Node.js 24.19.0、pnpm 12.4.2，在本目录执行：

```sh
pnpm install --frozen-lockfile
pnpm api:generate
pnpm dev --hostname 127.0.0.1
```

本地生成需要 Go 和 Make，可在启动服务前执行。联调时按[后端说明](../backend/README.md)启动 Go 后端。默认访问 `http://127.0.0.1:3121`，Next.js 将同源 API 转发到本地 3123。

## 原创 IP 页面

- `/` 展示首发 IP 概念和制作拆解示例。正式样片发布前展示准备状态。
- `/dashboard` 展示当前成员可访问的 IP，工作区负责人可创建项目。可用 `/dashboard?workspace=<工作区 ID>` 打开指定工作区，也可用服务端 `STUDIO_WORKSPACE_ID` 设置默认工作区。
- `/studio/ips/<IP ID>?workspace=<工作区 ID>` 展示 IP 概览。负责人可分派成员并单独授予设定审阅资格。设定库支持提交草稿、确认和回查版本。素材库支持登记图片、预览、按用途授权与撤回。
- 单集工作台提供剧本、分镜、逐镜选材与审片。负责人在审片页预览成片、填写公开介绍和拆解，并按需开放一页分镜共创。
- `/works/<作品 ID>` 展示仍获准的发布快照，提供播放、字幕、素材署名、讨论与二创入口。撤回后旧媒体链接也重新鉴权。
- `/dashboard/preview` 展示示例项目、任务与审片面板。

## 生成、检查与构建

```sh
pnpm api:generate
pnpm format:check
pnpm lint
pnpm types:check
pnpm test
pnpm build
```

新增或调整接口时，更新 Go Handler 上的 Swaggo 注解及对应 DTO，然后执行 `pnpm api:generate`。Swaggo 先生成 `backend/api/swagger.json`，再由 `pnpm openapi2ts` 调用官方 CLI。CLI 自动读取本目录的 `openapi2ts.config.ts`，将请求函数与类型写入 `src/services/generated/api/`。Docker 分别在 Go 和 Node 构建阶段执行这两步。两个生成目录均由 Git 忽略。[Umi OpenAPI 官方用法](https://github.com/chenshuai2144/openapi2typescript#使用方法)

业务页面直接导入生成的请求函数。生成器通过 `requestImportStatement` 引入 `src/lib/request/transport.ts` 的 `request`，由 Axios 发起请求并返回响应正文。浏览器使用同源路径，服务端由 `server.ts` 按单次请求传入后端地址与会话信息。

`API_ORIGIN` 如设置，须是无凭据、路径、查询或片段的 HTTP(S) origin。原生开发默认使用 `http://127.0.0.1:3123`。容器构建与运行使用 `http://backend:3123`。正式部署的外部地址和依赖以相应环境配置与验收为准。

手写业务文件使用 snake_case 与命名导出，Next.js 特殊入口及 CLI 组件保留官方约定；ESLint 和类型检查覆盖适用的 Google TS 要求，完整约束仍需设计复核。Prettier 独立运行，未整体关闭业务检查。

前端测试位于本模块的 `tests/`。跨模块验收按[项目工程规范](../workspace/02-项目工程说明.md#独立测试目录)执行。
