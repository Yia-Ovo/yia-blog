<div align="center">

# Yia Blog

**一个关于阅读、记录与分享的个人博客与 AI 工作台**

![Go](https://img.shields.io/badge/Go-1.25-00ADD8?logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-19-149ECA?logo=react&logoColor=white)
![TypeScript](https://img.shields.io/badge/TypeScript-3178C6?logo=typescript&logoColor=white)
![License](https://img.shields.io/badge/License-MIT-green)

[在线体验](https://sryia.cn/) · [前端源码](https://github.com/Yia-Ovo/yia-blog/tree/main/blog-web) · [后端源码](https://github.com/Yia-Ovo/yia-blog/tree/main/blog-server)

**简体中文** · [English](README_EN.md)

</div>

---

Yia Blog 使用 Go 和 React 开发，把文章创作、小说阅读、技术资讯和 AI 项目问答放在一个独立空间中。既可以用来记录与分享，也可以在授权账号下通过网页和电脑继续项目工作。

后端以 DDD 分层组织权限与业务规则，前端提供四语言界面、每日配色、深浅主题和适配手机的工作区。AI、电脑桥接和资料共享按站点配置与账号权限启用。

## ✨ 特性亮点

- **阅读与创作**：文章发布、分类与搜索、小说章节阅读；支持 Markdown 编辑与导入、草稿图片预览、头像和文章图片上传。
- **草稿与互动**：浏览器草稿恢复、未保存提示、评论和点赞（事务行锁 + 唯一约束防并发重复）；已审核评论修改后重新进入待审状态。
- **权限与角色治理**：用户与管理员双套 JWT 鉴权（Redis 在线令牌 + 黑名单 + `token_version`，Redis 异常走 Fail-Closed）；后台支持分级管理员角色治理、`system_ownership` 归属与 `admin_role_audit` 角色审计记录。
- **AI 项目助手**：支持服务器配置的默认 / CC / Neon 独立模型通道，切换模型保留历史；支持代码、文本、图片与 PDF 附件输入，授权账号可结合受控项目资料提问与分叉快照。
- **资讯与开源发现**：聚合 Go、AI 和工程技术来源，提供 AI 模型、工具、教程与 GitHub 项目筛选，并保留原文入口。
- **每日小记**：天气卡片与每日一言；语录支持每日固定内容、换一句和来源展示，后台可接入独立 Python 语录服务。
- **主题、性能与移动体验**：按北京时间轮换背景和配色，提供深浅两种呈现；支持静态资源 CDN 分发与首屏瘦身、中英日越四语言界面、阅读进度与手机端自适应布局。
- **受控发布与 CI 门禁**：提供单一打包入口与自动化门禁检查（源码、Vitest、固定八位 hash CDN 部署域、产物 SHA 绑定及线上回验）和 GitHub Actions 持续验证。

用户与管理员采用独立 JWT 认证，权限、资源归属及状态变化由后端校验。界面语言切换保留文章原文。

## 📷 页面预览

以下为项目既有的公开页面截图。样式持续迭代，当前效果可在在线站点查看。

**首页**

![首页](blog-web/readme-assets/home.png)

<details>
<summary>查看文章阅读与数据看板</summary>

![文章阅读](blog-web/readme-assets/article.png)
![数据看板](blog-web/readme-assets/dashboard.png)

</details>

## 🌐 在线体验

- [文章与分类](https://sryia.cn/)：无需登录即可阅读。
- [小说阅读](https://sryia.cn/novels)：浏览已公开的小说与章节。
- [技术资讯](https://sryia.cn/news)：查看 AI 发现、GitHub 项目和全部动态。
- [注册账号](https://sryia.cn/register)：注册后可使用个人写作功能。
- [数据看板](https://sryia.cn/dashboard)：查看公告；常见问答和服务监控仍为占位功能。

管理员和 AI 功能需要授权，不提供公开管理员账号。草稿恢复保存在当前浏览器；源码中的功能是否在站点可用，取决于部署版本与服务器配置。

## AI 与电脑接续

### 网页 AI

站点所有者需要启用 AI、配置可用的模型 API、数据目录和允许访问的管理员账号。项目资料、共享记录与电脑配对还要求现行超级管理员身份，并将账号加入 `private_knowledge_admin_ids`。服务器只读取部署方提供的受控资料副本。

模型选择来自服务器配置，API 密钥保存在后端。网页聊天由所选模型回答；共享历史提供参考上下文，各端继续处理自己的新消息。

独立模型可通过 `ai.models` 注册，支持 Responses、Chat Completions、Gemini 与 Messages 接口，密钥引用服务端环境变量。DeepSeek Flash 的配置及密钥写入方式见[模型配置指南](deploy/ubuntu/README-ai-models.md)；启用后网页、手机和云端 `yia-chat --model deepseek` 使用同一注册选项。

### 电脑桥接

电脑端需要 Windows、Python、可用的 Codex CLI 和本项目源码，并能够访问同一个站点。首次连接由满足上述权限的账号在网页生成一次性配对码，再通过仓库中的 [安装脚本](https://github.com/Yia-Ovo/yia-blog/blob/main/blog-server/tools/codex-sync/install-bridge.ps1) 完成配对；安装时按实际路径指定 `-Project` 与 `-Python` 参数，并指定自己的站点地址；安装后在 Windows 登录时启动同步程序。

目录同步后，电脑离线时网页仍可读取服务器已保存的未归档历史。电脑在线时，手机可发送原聊天接续请求；电脑离线时，符合条件的无原文件请求由服务器模型回答，需要原文件的请求等待电脑恢复。重连不会把已由服务器回答的旧请求重新交给电脑执行。归档聊天从活动目录隐藏，已保存的历史继续保留。

项目源码、个人资料与网页聊天记录需要各自配置和维护，仓库克隆不会带来站点所有者的私人上下文。

## 🧩 架构概览

```mermaid
flowchart LR
    Web[React + TypeScript] --> Handler[Gin Handler]
    Handler --> App[App Service]
    App --> Domain[Domain Service]
    Domain --> Repo[Repository interface]
    Infra[Infrastructure repositories] -. implements .-> Repo
    Infra --> MySQL[(MySQL)]
    Infra --> Files[(JSON files)]
    Infra --> HTTP[Model and quote APIs]
    App --> Cache[Redis repository]
    Cache --> Redis[(Redis)]
```

Handler 处理 HTTP，App 编排用例、缓存与后台任务，Domain 执行权限、资源归属和状态规则，基础设施仓储实现数据读写与外部服务调用。

文章、用户、分类、评论及角色治理审计使用 MySQL（6 张业务表 + `system_ownership` / `admin_role_audit`，无 AutoMigrate）；Redis 保存读缓存与登录状态。AI 状态、导入历史、任务队列和资讯快照采用受控本地 JSON 文件仓储（原子写），按单服务实例运行。公开静态画作与前端构建资源支持导出至 Cloudflare Pages 固定部署域分发；语录服务使用 Python、FastAPI 和独立 JSON 存储。

## 技术栈

| 部分 | 技术 |
| --- | --- |
| 前端 | React 19、TypeScript、Vite、React Router |
| 内容展示 | Markdown、DOMPurify 内容净化 |
| 后端 | Go、Gin、GORM、DDD 分层 |
| 数据与认证 | MySQL、Redis、双 JWT（Fail-Closed）、bcrypt、角色审计 |
| 发布与分发 | Cloudflare Pages 静态 CDN、受控发布门禁（PowerShell / Python）、GitHub Actions CI |
| 本地配置与日志 | goccy/go-yaml、Zap |
| 语录服务 | Python、FastAPI、httpx |

## 项目结构

```text
blog-server/       Go 后端、DDD 分层、测试、配置示例与手工 SQL 迁移
blog-web/          React 前端、测试、构建配置、静态资源导出与展示图片
deploy/            受控发布脚本、发布门禁检查（release_gate.py）、部署指南与测试
quote-service/     Python 每日一言服务、抓取插件与测试
README.md          中文项目介绍
README_EN.md       English introduction
LICENSE            MIT 代码许可证
CONTRIBUTING.md    贡献说明
SECURITY.md        安全问题报告说明
```

源码不包含真实配置、业务数据库、个人技术文档、聊天记录、文章原稿或小说手稿。

## 开发运行

### 1. 准备环境与配置

需要 Go 1.25.3+、Node.js 22.12+、MySQL 和 Redis。独立语录服务另外需要 Python 3.11+。

将 [后端配置示例](blog-server/config/config.example.yaml) 复制为同目录的 `config.dev.yaml`，替换数据库、Redis 和两套 JWT 的占位配置。根据本机系统调整 AI 数据与工作区路径；示例中的 `/var/lib/yia-blog/` 路径面向 Linux。

新建空数据库执行 `blog-server/migrations/20260913_initial_schema.sql`，已有数据库按 [迁移说明](blog-server/migrations/README.md) 核对所需增量。应用不自动迁移数据库或创建管理员账号。

### 2. 启动后端

```bash
cd blog-server
go run . -c config/config.dev.yaml
```

默认监听 `127.0.0.1:8081`，API 基础路径为 `/api/blog/v1`，本机服务存活检查为 `GET /ping`。

### 3. 启动前端

```bash
cd blog-web
npm ci --ignore-scripts
npm run dev
```

访问 [http://localhost:5173](http://localhost:5173)。开发服务器默认将 `/api` 转发到本机后端，代理和跨域配置见 [前端开发说明](blog-web/README.md)。

### 4. 可选服务

- **每日一言**：按 [quote-service 说明](quote-service/README.md) 创建 Python 虚拟环境并启动，Go 后端的 `quote.base_url` 与监听地址保持一致。未启用或暂不可达时，页面仍可使用本地书摘。
- **AI**：完成后端模型、账号权限和目录配置后启用；服务密钥通过后端环境变量提供。
- **电脑桥接**：在网页 AI 可用后另外安装与配对，不随 Go 或前端启动自动启用。

真实配置和密钥不要提交到 Git。

## 检查与构建

在各自目录执行：

```bash
# blog-server/
go test ./...
go vet ./...
go build .
```

```bash
# blog-web/
npm test
npm run build
```

前端构建包含 TypeScript 检查。发布门禁与线上验收详见 [发布规范](deploy/RELEASE_GUIDE.md)，语录服务测试见其独立说明。

## AI 辅助开发说明

AI 编程工具（包括 Codex）在 Yia Blog 的开发过程中发挥了重要作用。

- **后端**：部分代码由 AI 辅助实现。
- **前端**：主要使用 AI 开发。
- **测试和部署**：由 AI 辅助完成。

我负责项目规划、需求定义、技术方向，同时参与了后端开发。

## 授权

代码采用 [MIT License](LICENSE)。第三方图片、个人作品和站点上传内容的权利独立于代码许可证。

## 🤝 交流与贡献

欢迎交流想法、反馈问题，也欢迎参与改进。Bug 或功能建议可以提交 Issue；代码或文档改进欢迎发起 Pull Request。

参与前请阅读 [贡献说明](CONTRIBUTING.md)。安全问题请按 [SECURITY.md](SECURITY.md) 报告。
