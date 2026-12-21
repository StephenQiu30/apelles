# apelles · 学屿

<p align="center">
  <strong>面向原创 IP 团队的制作与共创平台</strong><br>
  从世界观设定和素材管理，到剧本、分镜、成片、发布与社区共创
</p>

<p align="center">
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-MIT-222222?style=flat-square" alt="MIT License"></a>
  <img src="https://img.shields.io/badge/backend-Go-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go backend">
  <img src="https://img.shields.io/badge/frontend-Next.js-111111?style=flat-square&logo=nextdotjs&logoColor=white" alt="Next.js frontend">
</p>

<p align="center">
  <a href="./workspace/content/00-文档导航.md">文档导航</a> ·
  <a href="./workspace/01-项目总体设计.md">项目设计</a> ·
  <a href="./BACKLOG.md">交付进度</a> ·
  <a href="#快速开始">快速开始</a>
</p>

学屿把原创 IP 的制作与运营串成一条可追溯的工作流：团队管理设定和授权素材，完成剧本与分镜制作、审片和成片发布，再围绕正式作品开展学习、讨论与二创。制作知识库和 Pi Agent 为团队提供带来源依据的问答。

> **当前状态：** M1–M6 已完成本地隔离联验。真实 IP 与素材授权、私有 COS、模型质量和费用、发布运营规则仍需在试点环境确认，详见 [BACKLOG](./BACKLOG.md)。

## 产品范围

| 环节 | 能力 |
| --- | --- |
| 设定与素材 | 管理 IP 成员、设定版本、素材来源和使用许可；撤回后按最新授权限制后续读取。 |
| 剧本与成片 | 编写剧本、组织分镜和选材，冻结版本后审片并生成 MP4。 |
| 制作知识问答 | 基于获准资料进行检索和 Pi Agent 问答，回答可回到对应来源核对。 |
| 发布与共创 | 发布正式作品快照，支持观看、制作学习、讨论和受控的二创投稿。 |

```mermaid
flowchart LR
    A[设定与授权素材] --> B[剧本与分镜]
    B --> C[审片与成片]
    C --> D[作品发布]
    D --> E[学习、讨论与二创]
    A -. 获准资料与来源引用 .-> F[Pi 知识问答]
    F --> B
```

## 工程组成

| 模块 | 技术与职责 |
| --- | --- |
| `frontend/` | Next.js、React、TypeScript、Tailwind CSS 与 shadcn/ui，提供孵化首页、制作工作台、作品页和共创入口。 |
| `backend/` | Go 模块化单体与 PostgreSQL，负责业务 API、权限、制作流程和知识检索。 |
| `agent/` | NestJS、Pi 与 Vercel AI SDK 构成的内部 Agent 服务；Kafka 用于异步任务流程。 |
| `workspace/` | Fumadocs 知识库，维护需求、设计、PRD、实施计划与工程说明。 |

## 快速开始

需要 Docker Compose。克隆仓库后，在根目录启动业务应用：

```sh
git clone https://github.com/StephenQiu30/apelles.git
cd apelles
docker compose up --build -d frontend
```

打开 [业务工作台](http://127.0.0.1:3121)。首次运行会创建本地开发所需服务和数据卷。知识库可单独启动：

```sh
docker compose up --build -d workspace
```

打开 [项目知识库](http://127.0.0.1:3122/docs/)。端口、依赖和本地开发方式见[项目工程说明](./workspace/02-项目工程说明.md)。

## 文档与进度

- [项目总体设计](./workspace/01-项目总体设计.md) — 产品范围、架构和模块边界。
- [文档导航](./workspace/content/00-文档导航.md) — 原创 IP 各专题的需求、设计、PRD 与实施计划。
- [BACKLOG](./BACKLOG.md) — 里程碑、已验证结果和真实试点的待确认事项。
- [前端说明](./frontend/README.md) · [后端说明](./backend/README.md) · [Agent 说明](./agent/README.md) · [知识库说明](./workspace/README.md)

## License

项目基于 [MIT License](./LICENSE) 开源。
