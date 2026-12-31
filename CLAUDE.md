# CLAUDE.md

This file provides shared engineering guidance for all AI agents (Claude Code, Codex, Antigravity) working in this repository.

## 项目简介与模块入口

`yia-blog` —— 基于 Go（Gin + GORM + MySQL + Redis）与 React 19 + TypeScript + Vite 的全栈博客与个人工作台，后端采用严格 DDD 分层与**用户 / 管理员双套 JWT 鉴权**，并包含独立语录服务、本机双端互通客户端与受控发布工具链。

- **`blog-server/`**（所有主后端 Go 命令必须在此目录执行）：`go run .`、`go vet ./...`、`go test -count=1 ./...`、`go build -o blog-server.exe .`。
- **`blog-web/`**（前端命令在此目录执行；Windows PowerShell 策略拦截 `.ps1` 时使用 `npm.cmd` / `npx.cmd`）：`npm ci --ignore-scripts`、`npm test`、`npm run build`（含 `tsc --noEmit`）、`npm run dev`。保留 `package-lock.json`，不提交 `node_modules`、`dist`、`.env.local`。
- **`tools/project-link/`**（本机 `yia-link` 控制面与终端客户端，独立 Go 模块）：改动后在此目录执行 `go vet ./...`、`go test -count=1 ./...`。
- **`quote-service/`**（独立 Python 语录服务）与 **`deploy/`**（受控发布门禁：`python -B -m unittest discover -s deploy -p "test_*.py"`、`node --test deploy/test_release_live.mjs`）。

> 模块专篇按需加载：前端基线见 [blog-web/FRONTEND_GUIDE.md](blog-web/FRONTEND_GUIDE.md)；发布门禁与上线流程见 [deploy/RELEASE_GUIDE.md](deploy/RELEASE_GUIDE.md)。

## 运行约束、配置与存储

- 开发监听 **`:8081`**，API 基础路径 **`/api/blog/v1`**，健康检查 `GET /ping`（仅存活检查）。
- **配置与密钥**：`config/config.*.yaml` 已 `.gitignore`，缺失会 panic。服务端密钥仅通过环境变量注入：`YIA_AI_API_KEY`、`YIA_GEMINI_API_KEY`、`YIA_CC_API_KEY`、`YIA_AI_WORKER_KEY`、`YIA_AI_SEARCH_API_KEY`、`YIA_QUOTE_INTERNAL_TOKEN`（CC 与 Neon 使用独立通道和模型键；`ai.web_search` 未配置时默认启用零密钥 `duckduckgo`）。本地配置由 `go-yaml` 加载；`ETCD_ADDR` 分支未完成生产热更新联调，**不可宣称已具备可靠热更新**。
- **pprof**：默认关闭；仅显式 `dev`/`local`/`test`、回环 IP 监听且 `server.enable_pprof=true` 时挂载 `/debug/pprof/`，只允许本机直接请求。
- **数据库与文件存储（无 AutoMigrate）**：MySQL 6 张业务表（`user`/`admin`/`category`/`article`/`comment`/`comment_like`）及角色治理表（`system_ownership`/`admin_role_audit`）由 `blog-server/migrations/` 与 `.private/05-部署运维/数据库记录/` 手工 SQL 维护；不自动执行迁移或自动选所有者。时间列为 `create_at`/`update_at`，**不内嵌 `gorm.Model`**。AI 状态/导入/工作区/桥接队列/项目互通与资讯快照采用受控本地 JSON 原子写（`临时文件 + fsync + rename`），并发流量监控使用进程内有界内存环形窗，不建 MySQL 表。

## 架构与 DDD 分层硬约束（提交门槛）

严格单向依赖（外层依赖内层，内层永不 import 外层）：

```
api/handler ─▶ app/service ─▶ domain/service ─▶ domain/repo (接口)
   (HTTP)       (编排与缓存)     (纯业务规则)             ▲
                    │                                    │ 实现
                    └────────────▶ infra/repo (MySQL / Redis / 文件 / HTTP / 内存)
```

- **`api/handler`**：只处理 HTTP（绑定 DTO、从鉴权 Context 取身份、包 `context.WithTimeout`、调用 App、写响应）。**禁止**做资源归属、角色限制或状态流转判断。
- **`api/router`**：路由分组与鉴权中间件绑定，唯一依赖 `*ioc.Container`。
- **`app/service`**：用例编排、签发 JWT、Redis/Cache-Aside 读写与失效、并发控制与后台协程调度。**禁止**实现领域权限不变量；用例输入使用独立 `app/command` 或服务内 `Command`，输出使用 `app/result` 或 Domain DO，不直接耦合 `api/dto`。HTTP 请求绑定和响应转换在 API 层完成。
- **`domain/service`**：承载所有核心业务规则（资源归属、操作者/目标关系、角色限制、状态流转、密码校验、白名单权限、流量健康判定）。不碰 Redis、不碰 HTTP、不碰磁盘。
- **`domain/repo` & `infra/repo`**：仓储接口与 MySQL/Redis/文件/HTTP/内存实现。重要权限写操作应在 SQL 条件中再次约束（如 `WHERE id = ? AND user_id = ?` 防并发窗口），但不能用 SQL 条件替代 Domain 规则。
- **手动 IOC**：所有依赖在 `ioc/container.go` 的 `NewContainer` 手动装配；中间件通过全局 `ioc.AppContainer` 访问仓储。

**分层判据**：如果绕过当前 Handler/AppService 从其他入口（测试、任务、未来 RPC）调用仍必须遵守某条规则，它就属于 `domain`。编码或给方案前先列出 `Handler → App → Domain → Repo` 各层改动，完成后反向检查 import 与调用链。

## 核心工程约定

- **三层数据模型与用例边界**：仓储接口只传递 Domain DO，`infra/convert/` 负责 `infra/model.*Model` ↔ `domain/do.*DO`；`api/convert/` 负责请求 DTO → App Command 和 App Result/DO → 响应 DTO。Domain 不导入转换包、Model 或 ORM。原 `common/utils/convert/` 仅保留兼容测试和迁移期间的旧调用，不再新增业务引用。新增字段须同步涉及的 DO、Model、Command/Result、DTO 和转换函数；区分“未传”与“显式 0”使用指针字段。App Result 为保持既有内部缓存编码可保留 JSON 字段名，但不能承担 HTTP 绑定或直接作为 Handler 响应。
- **依赖与规模守卫**：`blog-server/archtest/` 同时检查直接依赖和本地包的传递依赖，禁止经公共辅助包绕行到外层。历史例外必须是固定债务上限的子集，迁移后删除对应条目。`tools/repo-guard/structure_baseline.json` 的大文件上限随整理收紧，不以提高阈值、压缩换行或新增宽泛例外替代职责拆分。
- **统一响应与错误处理**：`common.Errno` 为值类型，用 `.WithMsg()`/`.WithErr()` 链式返回副本（不改包级共享变量）；错误码按领域分段（11xxx–16xxx，`Code==200` 成功）。`response.WriteResp` 统一写 **HTTP 200** JSON 信封 `{code, msg, err_msg, data}` 并向 Context 记录业务码供监控归类；例外为图片/二进制、`/ping`、以及限流/舱壁快速失败（返回 **HTTP 429** + `Cache-Control: no-store` + `Retry-After` + `{code:429, msg, data:null}`）。Handler 必须使用**双值安全断言** `errno, ok := err.(common.Errno)`，失败回退 `common.ServerErr`。
- **双 JWT 鉴权（Fail-Closed）**：用户（`Authorization` / `custom_secret`）与管理员（`Admin-Authorization` / `admin_secret`，超管叠加 `AdminSuperAuth`）完全隔离。逐层校验：① 签名 → ② Redis 在线令牌 → ③ Redis 黑名单 → ④ MySQL 账号存在且启用 → ⑤ `token_version` 一致。Redis 异常直接 `Abort` 拒绝；登出拉黑并清在线令牌；改密/强退原子 `token_version + 1`。JWT Claims 仅含 `id` + `token_version`。前端权限提示不能替代后端领域规则。
- **缓存与并发红线**：
  - Cache-Aside（先更新 DB 再删缓存）位于 `app/service`；空值短 TTL 防穿透；Redis key 使用 `common/consts` 固定前缀，日志中 Token 须 `MaskToken` 脱敏。
  - 后台异步协程（AI 生成、资讯刷新、天气回源）必须基于 `context.Background()` 派生独立超时（不复用 HTTP `ctx`），用 `defer` 释放锁与 `channel` 名额；**严禁持锁期间执行网络 IO**；后台定时循环须支持优雅停机。
  - 进程内监控/限流必须严格内存有界（固定环形窗、分片上限、路由模板归一化），且不调用引发 STW 的 `runtime.ReadMemStats`（改用 `runtime/metrics`）。
- **中间件顺序**（`common/gin/init/gin_init.go`）：`Recovery → AccessLog → CORS → TrafficGuard → Gzip → 路由鉴权`。日志统一走 `common/utils/logger` 并带分层前缀 `[API]/[APP]/[DOMAIN]/[MYSQL]/[REDIS]/[MIDDLEWARE]`。
- **注释规范**：简洁中文，保留英文技术词；公开符号用 GoDoc 风格。重点解释业务含义、零值语义、安全字段归属与设计原因，代码变更同步删改过期注释。

## Agent 工程纪律与工作区保护（最高优先级）

- **源码先行（零幻觉铁律）**：回答架构细节、故障行为、代码行号或验证结论前，必须先读取真实源码与命令输出；严禁凭记忆猜参数或把未实现演进方案说成已落地。
- **最小修改与工作区保护**：仅改当前任务涉及代码，不重构无关模块；任务前先看 `git status --short --branch`，默认保留所有本地改动；禁止未经允许执行 `git reset --hard`、`git checkout -- .`、`git restore .`。发现其他会话正在并发编辑同一工作区时，先停下来汇报，不混打半成品。
- **精准提交与保密**：只 `git add -- <本次任务文件>`，提交前核对 `git diff --cached --name-status`；绝不提交 `config/config.*.yaml`、`.env`、`.private/`、`.agents/` 与临时产物；仅在用户明确要求时 `commit` / `push` / 部署生产。
- **主分支协作**：任务改动在独立分支完成，通过 PR 合并到 `main`；必须通过 `release-guards.yml` 展开的全部 9 项检查，并基于最新主分支验证。个人仓库不要求额外审批人；防删除、防强推和无 bypass 规则继续保留。提交、推送和合并遵守用户当前授权范围。
- **Worktree 接力**：接手中断的 worktree 前检查 `git worktree list --porcelain`、`git status`、`git log --oneline -5`、`git diff --stat`；合并时优先保留当前工作区未提交改动。
- **证据优先**：改动后在对应模块运行真实 `go vet` / `go test` / `npm test` / `npm run build` 并如实汇报；环境阻塞时如实说明，不声称通过。

## 工程提效与接力

默认单人执行，按 [任务分级与预算](tools/engineering/README.md) 选择检查范围。日志先定位再按需读原文，监控 CI 时绑定提交和运行次数。仅在用户明确要求并行时划分独立写入范围，统一复核。预算提醒、摘要和本机接力均不替代真实检查。

## Agent 发布流程与强制门禁

完整操作标准见 [deploy/RELEASE_GUIDE.md](deploy/RELEASE_GUIDE.md)。核心铁律：
- **单一打包入口**：正式包仅通过 `deploy/build-release.ps1` 生成，消费 [build_frontend_candidate.mjs](deploy/build_frontend_candidate.mjs) 产出且已上传公网验收的同一份相对 base 前端候选，运行 `check-inputs → prepare → verify → check-package` 四步 [release_gate.py](deploy/release_gate.py) 与 [archive-release.py](deploy/archive-release.py) 解包复验；失败即停，绝不绕过。
- **同一份候选与真实证据**：源码/构建器、Vitest JSON、CDN 清单与回执、固定八位 hash 域、入口 HTML、发布包与线上验收按 SHA-256 绑定；保留历史失败记录不覆盖，区分“已激活 / 文件验收 / 性能验收”。
- **服务器安全与回退**：写操作持共用 `/run/yia-blog-deploy.lock`，先取新鲜只读基线并先备份；切换后核验进程二进制 SHA、`/ping` 与核心只读业务冒烟，任一失败自动原子回退；保留 7 天旧 CDN 部署与旧原站 release。

## Review Checklist

- [ ] 遵守 DDD 分层，无跨层调用；Handler/App 无领域权限判断；已列出 `Handler → App → Domain → Repo` 改动链
- [ ] DTO / DO / Model / Convert / Migration / Redis / `token_version` 已同步（如涉及）
- [ ] Handler 使用双值 `err.(common.Errno)` 安全断言；后台协程无锁内 IO、无名额泄漏、内存有界
- [ ] 涉及前端时已遵守 [FRONTEND_GUIDE.md](blog-web/FRONTEND_GUIDE.md)（四语、主题变量、触区、请求取消）
- [ ] 涉及新增首页公开 API / 配置 / Nginx / 协议时已同步 [RELEASE_GUIDE.md](deploy/RELEASE_GUIDE.md) 变更影响矩阵（含 `check_release_live.mjs`）
- [ ] 对应模块 `go vet` / `go test` / `npm test` / `npm run build` / `deploy` 测试全部通过，无调试代码与密钥残留

## 本地私有协作入口（可选）

每次会话读取本指南后，若本机存在 [.private/AI-协作入口.md](.private/AI-协作入口.md)，读取该入口并按当前任务加载其引用资料。个人规范与长期上下文只在本机私有目录维护；不存在该入口时继续遵守本指南。用户当前指令优先，历史记录不替代当前源码与验证证据。
