# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) and Codex when working in this repository.

## 项目简介

`yia-blog` —— 基于 Go（Gin + GORM + MySQL + Redis）与 React 19 + TypeScript + Vite 的全栈博客与个人工作台，后端采用严格的 DDD 分层与**用户 / 管理员双套 JWT 鉴权**。

- **所有 Go 命令必须在 `blog-server/` 目录执行**（`go.mod` 所在目录），不要在仓库根目录执行。
- **前端命令在 `blog-web/` 执行**：`npm ci --ignore-scripts`、`npm test`、`npm run build`（含 TypeScript 检查）、`npm run dev`。保留 `package-lock.json`，不提交 `node_modules`、`dist`、`.env.local`。前端权限提示不能替代后端领域规则。

## 前端设计与交互规范

前端共享规范见 [blog-web/FRONTEND_GUIDE.md](blog-web/FRONTEND_GUIDE.md)。修改 `blog-web/` 的页面、组件、样式或交互前必须读取该规范，沿用用户确认的设计基线，尤其是首页主题差异、AI 固定窗口与共用页脚、滚动条显隐及已移除入口。新用户需求明确改变基线时，同步更新规范与变更记录；保留其他已确认效果。

## 常用命令与运行约束

```bash
cd blog-server
go run .                              # 启动（默认读取 config/config.<APP_ENV>.yaml，APP_ENV 默认 dev）
go run . -c config/config.dev.yaml    # 指定配置文件启动
go build -o blog-server.exe .         # 编译二进制
go test ./...                         # 运行全部测试
go test ./common/utils/jwt/ -run TestXxx -v
go vet ./...                          # 静态检查（保持零告警）
```

- 开发监听 **`:8081`**，API 基础路径 **`/api/blog/v1`**，健康检查 `GET /ping`（仅服务存活检查）。
- **配置与密钥**：`config/config.*.yaml` 已被 `.gitignore`，启动前须由 `config.example.yaml` 复制填写本机配置（缺失会 panic）；AI 模型与 worker 密钥通过 `YIA_AI_API_KEY`、`YIA_GEMINI_API_KEY`、`YIA_CC_API_KEY`、`YIA_AI_WORKER_KEY` 注入，CC 与 Neon 使用独立通道和模型键。本地配置由 `go-yaml` 加载；`ETCD_ADDR` 分支代码虽有保留但未完成生产热更新联调，**不可宣称已具备可靠热更新**。
- **pprof**：默认关闭；仅在显式 `dev`/`local`/`test` 环境、回环 IP 监听且 `server.enable_pprof=true` 时挂载 `/debug/pprof/`，只允许本机直接请求。
- **数据库与文件存储（无 AutoMigrate）**：MySQL 6 张业务表（`user`/`admin`/`category`/`article`/`comment`/`comment_like`）及角色治理表（`system_ownership`/`admin_role_audit`）由 `blog-server/migrations/` 与 `.private/05-部署运维/数据库记录/` 手工 SQL 维护；新角色迁移不自动执行或选择所有者。时间列为 `create_at`/`update_at`，**不内嵌 `gorm.Model`**。AI 状态/导入/工作区/桥接队列与资讯快照采用受控本地 JSON 文件仓储（`临时文件 + fsync + rename` 原子写），不建 MySQL 表。

## 架构与 DDD 分层硬约束（提交门槛）

严格单向依赖（外层依赖内层，内层永不 import 外层）：

```
api/handler ─▶ app/service ─▶ domain/service ─▶ domain/repo (接口)
   (HTTP)       (编排与缓存)     (纯业务规则)             ▲
                    │                                    │ 实现
                    └────────────▶ infra/repo (MySQL / Redis / 文件 / HTTP)
```

- **`api/handler`**：只处理 HTTP（绑定 DTO、从鉴权 Context 取身份、包 `context.WithTimeout`、调用 App、写响应）。**禁止**做资源归属、角色限制或状态流转判断。
- **`api/router`**：路由分组与鉴权中间件绑定，唯一依赖 `*ioc.Container`。
- **`app/service`**：用例编排、签发 JWT、Redis/Cache-Aside 读写与失效、并发控制与后台协程调度。**禁止**实现领域权限不变量；新增用例使用独立 `Command`（不直接耦合 `api/dto`）。
- **`domain/service`**：承载所有核心业务规则（资源归属、操作者/目标关系、角色限制、状态流转、密码校验、白名单权限）。不碰 Redis、不碰 HTTP、不碰磁盘。
- **`domain/repo` & `infra/repo`**：仓储接口与 MySQL/Redis/文件/外部 HTTP 实现。重要权限写操作应在 SQL 条件中再次约束（如 `WHERE id = ? AND user_id = ?` 防并发窗口），但不能用 SQL 条件替代 Domain 规则。
- **手动 IOC**：所有依赖在 `ioc/container.go` 的 `NewContainer` 手动装配；中间件通过全局 `ioc.AppContainer` 访问仓储。

**分层判据**：如果绕过当前 Handler/AppService 从其他入口（测试、任务、未来 RPC）调用仍必须遵守某条规则，它就属于 `domain`。编码或给方案前，先明确列出 `Handler -> App -> Domain -> Repo` 各层改动，完成后反向检查 import 与调用链。

```go
// 错误：app 层实现领域权限不变量
func (s *AdminAppService) ensureCanManageAdmin(...) error { ... }
// 正确：domain 层执行角色/身份规则，app 层只编排后续缓存清理
func (s *AdminDomainService) UpdateAdminStatus(ctx context.Context, operatorID, targetID uint64, status int) error { ... }
```

## 核心工程约定

- **三层数据模型**：`infra/model.*Model`（GORM 表或私有文件结构）↔ `domain/do.*DO` ↔ `api/dto.*`，通过 `common/utils/convert/` 显式转换。新增字段须同步三层与转换函数；需要区分“未传”与“显式 0”时使用指针字段。
- **统一响应与错误处理**：`common.Errno` 为值类型，用 `.WithMsg()`/`.WithErr()` 链式返回副本（不修改包级共享变量）；错误码按领域分段（11xxx–16xxx，`Code==200` 成功）。`response.WriteResp` 统一写 **HTTP 200** JSON 信封 `{code, msg, err_msg, data}`（图片、`/ping` 等非 JSON 接口除外）。Handler 必须使用**双值安全类型断言** `errno, ok := err.(common.Errno)`，断言失败回退 `common.ServerErr`，避免单值断言 panic。
- **双 JWT 鉴权（Fail-Closed）**：用户（`Authorization` / `custom_secret`）与管理员（`Admin-Authorization` / `admin_secret`，超管叠加 `AdminSuperAuth`）完全隔离。中间件逐层校验：① 签名 → ② Redis 在线令牌 → ③ Redis 黑名单 → ④ MySQL 账号存在且启用 → ⑤ `token_version` 一致。Redis 异常直接 `Abort` 拒绝（安全优先）；登出拉黑并清在线令牌；改密/强退原子 `token_version + 1`。JWT Claims 仅含 `id` + `token_version`。
- **缓存与并发红线**：
  - Cache-Aside（先更新 DB 再删缓存）位于 `app/service`；空值短 TTL 防穿透；Redis key 使用 `common/consts` 固定前缀，日志中 Token 须 `MaskToken` 脱敏。
  - 后台异步协程（AI 生成、资讯刷新、天气回源）必须基于 `context.Background()` 派生独立超时（不复用 HTTP 请求 `ctx`），用 `defer` 确保释放锁与 `channel` 名额；**严禁在持锁期间执行网络 IO**；后台定时循环须提供优雅停机。
- **中间件顺序**（`common/gin/init/gin_init.go`）：`Recovery → AccessLog → CORS → Gzip → 路由鉴权`。日志统一走基于 zap 的 `common/utils/logger` 并带分层前缀 `[API]/[APP]/[DOMAIN]/[MYSQL]/[REDIS]/[MIDDLEWARE]`。
- **注释规范**：简洁中文，保留英文技术词；公开符号用 GoDoc 风格。重点解释业务含义、零值语义、安全字段归属（防 Mass Assignment）与设计原因，不逐字复述代码；代码变更同步删改过期注释。

## 开发原则与工作区保护（最高优先级）

- **最小修改原则**：仅修改当前任务涉及代码，不重构已有实现，不修改无关文件；除非用户明确要求，不改动 API、错误码、数据库结构、Redis Key、JWT Claims。
- **工作区保护**：任务前先看 `git status --short --branch`，默认保留所有本地改动；禁止未经允许执行 `git reset --hard`、`git checkout -- .`。
- **精准提交**：只 `git add -- <本次任务文件>`，提交前检查 `git diff --cached --name-status`；绝不提交 `config/config.*.yaml`、`.env`、`.private/` 与临时文件；仅在用户明确要求时提交或推送。
- **Worktree 接力**：接手中断的 worktree 前，先检查 `git worktree list --porcelain`、`git status`、`git log --oneline -5`、`git diff --stat`；合并时优先保留当前工作区未提交改动。
- **验证如实汇报**：改动后在 `blog-server/` 跑相关 `go test` / `go vet ./...` / 编译；若被本机环境阻塞，如实说明，不得声称通过。

## Agent 发布流程与强制检查

发布规范见 [deploy/RELEASE_GUIDE.md](deploy/RELEASE_GUIDE.md)。`CLAUDE.md` 规定共享要求，`deploy/release_gate.py` 执行文件与证据检查，Hook 只辅助调用，CI 独立验证；不得以模型判断或一份 `passed.json` 代替实际检查。

- **单一打包入口**：正式发布包通过 `deploy/build-release.ps1` 生成，提供 `FrontendBuildDir/FrontendBuildProof/CdnManifest/CdnAcceptance/PublicCdnOrigin`；使用 [受控候选构建器](deploy/build_frontend_candidate.mjs) 记录真实测试、源码与产物证明，再完成上传和 CDN 实际验收。打包直接消费同一份相对 base 前端，不再构建改变字节。必须使用八位 hash 固定部署域，运行 `check-inputs → prepare → verify → check-package`，四步均提供 `--build-proof`。检查失败即停止，不另写临时打包命令绕过；普通本机开发构建仍按前端规范执行。
- **同一份候选**：源码/构建器、真实 Vitest 结果、显式相对 base/CDN 配置、CDN 清单与回执、入口 HTML、发布包和后续验收须按 SHA 绑定；上传和发布已验证的同一份产物，不能重建后沿用旧报告。历史冻结证明只证明其冻结输入，不代表当前工作区。JS/CSS 必须属于同一已验收的固定部署域；画作 CDN 使用有效显式构建配置。归档前后核对 `SHA256SUMS`、`SOURCE.json`、`FRONTEND-GATE.json` 和实际 tar 内容。
- **发布不变量**：核对 HTML 重新校验、版本资源缓存及真实 404 `no-store`；按支持窗口保留旧 CDN 部署和原站资源。服务器写操作持共用发布锁，重新取得新鲜基线；配置变化须纳入备份及回退条件，禁止改旧 plan 的 SHA 守卫伪装一致。
- **完成标准**：先明确任务范围与验收，再隔离开发、独立 Review、自动检查和受控发布；上线后核对实际入口、资源、功能及首屏/刷新。网络失败是未确认，成功上线不等于性能验收通过；保留失败证据及回退记录。
- **授权和边界**：在本机先完成可审核结果；生产操作遵守用户本轮及已持续授权，缺少必要授权时再明确询问，不重复已获批准的步骤。Hook 须按各 Agent 的真实配置与事件接入并验证触发，文件存在不代表生效；CI 文件不代表远程分支/环境保护已启用。保护 dirty 工作区、其他端 Hook 和未上线改动，不因发布流程建设顺带提交、推送或部署。

## Review Checklist

- [ ] 遵守 DDD 分层，无跨层调用；Handler/App 无领域权限判断
- [ ] 已明确列出 `Handler -> App -> Domain -> Repo` 改动链
- [ ] DTO / DO / Model / Convert / Migration / Redis / `token_version` 已同步（如涉及）
- [ ] Handler 使用双值 `err.(common.Errno)` 安全断言；后台协程无锁内 IO 与名额泄漏
- [ ] `go vet ./...`、`go test ./...`、编译通过，无调试代码

## 本地私有协作规范（按需加载，不进公开 Git）

当本机存在 `.private/AI-面试与文档协作规范.md` 时，凡涉及**模拟面试、求职与转岗接续、三端共享消息、交付讲解深度、Review 记录/面试素材沉淀、以及代码跳转链接格式**，均按该私有规范执行。
