# apelles 知识库

[文档导航](./content/00-文档导航.md) · [项目总体设计](./01-项目总体设计.md) · [项目工程说明](./02-项目工程说明.md) · [文档与工程规范](./content/03-项目文档与设计规范.md)

项目总体设计与工程说明位于本目录，专题正文位于 `content/`。Fumadocs 按 00 至 03 展示项目级入口，并从正文生成页面、侧栏和搜索。

## Harness 入口

从 [00 · 项目知识库](./content/00-文档导航.md) 按模块查看需求和设计。服务启动后，Agent 可从 `/llms.mdx/docs.md` 读取同一模块索引，从 `/llms.txt` 查找全部页面。网页搜索和 Markdown 输出均来自已纳入知识库的公开资料。

每个模块在 `content/modules/` 下使用独立目录，模块的 `meta.json` 定义显示名称和分类顺序。领域知识、需求、设计、PRD、实施计划各有一个 `00` 导航，通过分类的 `pagesIndex` 关联。新增正文自动进入侧栏，尚无正文时模块卡片链接到分类导航。

首页和 Agent 索引共用 Fumadocs 页面树。模块正文保留 `/docs/分类/三位编号-标题` 地址，分类导航使用含模块名的地址。新增文档按[模块领域知识与编号](./content/03-项目文档与设计规范.md#模块领域知识与编号)分配序号。

需求保留原始来源和变更记录，设计引用需求条目并注明验证方法。维护时检查双向链接、文档 ID 和历史资料，避免把方案写成已验收能力。

## 本地使用

使用 Node.js 24、pnpm 12，在仓库根目录执行：

```sh
cd workspace
pnpm install --frozen-lockfile
pnpm dev
```

访问 [本地知识库](http://localhost:3122/docs/)。使用目录浏览文档，或通过搜索查找标题和正文。

## 编写文档

在 `workspace/content/` 下新增 `.md` 文件，使用 frontmatter 声明标题和简介，正文从二级标题开始：

```md
---
title: 文档标题
description: 简短介绍
---

## 内容

文档正文。
```

新文档自动进入页面、目录和搜索，无需修改路由或维护文件清单。需要 React 组件时使用 `.mdx`。

文档之间使用相对 Markdown 链接。目录标题与首页顺序沿用 [Fumadocs 页面约定](https://www.fumadocs.dev/docs/next/page-conventions)。

正文内嵌 Archify 图时，使用带标题的 Markdown 链接，例如 `[Pi 知识问答与引用流程](/design/services/agent-run.html "Archify")`。渲染后的页面直接显示同站交互图，链接文字成为其无障碍名称。普通链接仍可用于全屏查看或下载 SVG。

`.local/` 是忽略提交的本机资料目录。凭据、私有配置和运行日志留在知识库内容源之外。

## 检查与预览

在 `workspace/` 中执行：

```sh
pnpm lint
pnpm types:check
pnpm build
pnpm start
```

打开[本地知识库](http://localhost:3122/docs/)，检查文档链接、中文搜索和移动端目录。开发与静态预览共用 3122，切换前先停止正在运行的本项目实例。

## 部署

`workspace/` 可独立构建。静态托管设置如下：

| 设置 | 值 |
| --- | --- |
| 工作目录 | `workspace`，单独部署模块时为模块根目录 |
| 安装命令 | `pnpm install --frozen-lockfile` |
| 构建命令 | `pnpm build` |
| 发布目录 | `out` |

将 `workspace/out/` 整体发布到支持目录索引的静态托管服务。页面 URL 使用末尾斜杠，托管服务应提供对应目录的 `index.html`，不存在的页面返回 `404.html`。

新增或修改文档后重新构建并发布。发布产物不需要数据库、后端常驻进程或私有环境变量。
