# Yia-Blog 工程架构总览

本文件记录 `yia-blog` 仓库的模块拓扑、分层约束、核心数据流与自动化护栏，配合 [CLAUDE.md](CLAUDE.md)、[blog-web/FRONTEND_GUIDE.md](blog-web/FRONTEND_GUIDE.md) 与 [deploy/RELEASE_GUIDE.md](deploy/RELEASE_GUIDE.md) 共同作为工程基准。

---

## 1. 仓库模块拓扑

| 目录 | 技术栈 | 职责 | 自动化验证入口 |
| --- | --- | --- | --- |
| `blog-server/` | Go（Gin + GORM + MySQL + Redis） | 主后端 API、双 JWT 鉴权、内容治理、流量限流与监控、AI 多通道与实时流、Codex 桥接与项目双端互通控制面 | `go vet ./...`、`go test -count=1 ./...`（含 `archtest`） |
| `blog-web/` | React 19 + TypeScript + Vite | 公开博客（Journal/Studio 深浅主题、四语、每日外观与 CDN）、数据看板、管理员工作台与 AI 聊天/项目互通 UI | `npm test`、`npm run build`（含 `tsc --noEmit`） |
| `tools/project-link/` | Go（独立模块） | 本机 `yia-link` 守护进程、终端共享交互客户端（`yia-chat`）、受控联网 MCP、安全审批 Hook | `go vet ./...`、`go test -count=1 ./...` |
| `blog-server/tools/codex-sync/` | Python 3 | 本机 Codex 会话同步与分片附件桥接守护脚本 | `python -B -m unittest discover -s blog-server/tools/codex-sync -p "test_*.py"` |
| `quote-service/` | Python | 独立每日语录内部服务（由 `YIA_QUOTE_INTERNAL_TOKEN` 鉴权） | `pytest` |
| `deploy/` | PowerShell + Python + Node | 受控发布门禁（`build-release.ps1`、`release_gate.py`、`archive-release.py`、线上真机验收 `check_release_live.mjs`） | `python -B -m unittest discover -s deploy -p "test_*.py"`、`node --test deploy/test_release_live.mjs` |
| `tools/repo-guard/` | Python + PowerShell | 仓库结构守卫、500 行体量棘轮、Git 卫生检查与一键五端自检脚本（`check_all.ps1`） | `python -B tools/repo-guard/check_structure.py`、`tools/repo-guard/check_all.ps1` |

---

## 2. 后端 DDD 分层与自动化护栏

`blog-server/` 强制单向依赖，由 [arch_test.go](blog-server/archtest/arch_test.go) 在每次 `go test ./...` 中用 `go/parser` 静态校验：

```text
api/router ──▶ api/handler ──▶ app/service ──▶ domain/service ──▶ domain/repo (接口)
 (分组+鉴权)      (HTTP+DTO)      (编排/缓存)       (纯业务规则)             ▲
                                      │                                  │ 实现
                                      └──────────────────────────▶ infra/repo (MySQL/Redis/文件/HTTP/内存)
```

- **不可越界红线（零例外）**：
  - `domain/do`、`domain/repo`、`domain/service` 永不 import `api/*`、`app/*`、`infra/repo`、`gin`、`redis`。
  - `api/handler` 不直接 import `domain/service`、`infra/repo`、`gorm`、`redis`。
  - `infra/repo` 不反向依赖 `api/*`、`app/*`、`domain/service`。
- **历史耦合棘轮**：极少数早期文件的 `domain → infra/model`、`app/service → api/dto` 依赖由 `arch_test.go` 白名单锁定为**只减不增**。
- **手动 IOC**：全部仓储与服务在 `blog-server/ioc/container.go` 显式装配，中间件通过 `ioc.AppContainer` 访问仓储。

---

## 3. 核心安全与运行边界

- **双套 JWT Fail-Closed 鉴权**：用户（`Authorization`）与管理员（`Admin-Authorization`，超管叠加 `AdminSuperAuth`）完全隔离；逐层核验签名 → Redis 在线令牌 → 黑名单 → MySQL 状态 → `token_version`，Redis 异常直接拒绝。
- **流量监控与舱壁限流**：进程内严格内存有界环形窗 + 归一化路由模板，拒绝 `runtime.ReadMemStats`（改用 `runtime/metrics`）；长连接白名单仅限受控已知 SSE 端点，防止伪造请求头绕过限流。
- **AI 与双端互通安全**：
  - 服务端密钥仅走环境变量注入，从不入库或回传前端；
  - 网页 AI 采用端到端 SSE 实时吐字（带 `requestAnimationFrame` 平滑渲染与断流 2s 轮询回退）及多通道自动容灾；
  - 私有附件（Codex 原聊天）不走公开 CDN，存储于账号隔离 `os.Root` 目录；大图弹窗默认优先走 `1600px` 高清 `display` 预览 + 有界进程内 LRU 缓存，按需拉取原图或走 `256 KiB` 分片校验下载；
  - `tools/project-link` 审批 Hook 对未知或高风险写操作默认 Fail-Closed，只读查询与受控公开检索放行。

---

## 4. 质量门禁与日常自检

- **文件体量、命名与保密棘轮**（[check_structure.py](tools/repo-guard/check_structure.py)）：新增源码默认不超过 **500 行**；存量超标文件锁定在 [structure_baseline.json](tools/repo-guard/structure_baseline.json) 中只减不增；强制锁死 `api/router/*_router.go`、`domain/do/*_do.go`、`domain/service/*_domain_service.go`、`infra/model/*_model.go`、`convert/*_convert.go`、`blog-web/src/views/*View.tsx`、`blog-web/src/hooks/use*` 命名与目录边界；禁止空源码目录与敏感/缓存文件入库。
- **内容级密钥扫描**（[check_secrets.py](tools/repo-guard/check_secrets.py)）：在 `pre-commit`、`check_all.ps1` 与 CI 中扫描私钥块、云/AI/GitHub/AWS 密钥、JWT 及连接串/字面量硬编码凭据，发现即阻断且不回显明文。
- **本地提交前自动拦截**：通过 `git config core.hooksPath .githooks` 启用 [.githooks/pre-commit](.githooks/pre-commit)（耗时 `<0.3s`，提交前自动校验结构、暂存区保密与内容级密钥）。
- **本地一键全检**：在仓库根目录运行 `powershell -ExecutionPolicy Bypass -File tools/repo-guard/check_all.ps1`。
- **CI 护栏**（[.github/workflows/release-guards.yml](.github/workflows/release-guards.yml)）：并行执行发布合同（Linux + Windows）、前端构建与单测、后端 Go **`-race`** 竞态单测与 `archtest`、`repo-guard`（结构 + 内容级密钥扫描 + `codex-sync`）、以及 `tools/project-link` **`-race`** 竞态单测与构建。
