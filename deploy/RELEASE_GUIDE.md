# Agent 开发与发布规范

本规范定义 `yia-blog` 的开发收口、受控构建、发布门禁、生产切换、线上验收与回滚标准。核心原则只有两条：**用确定性证据替代口头断言（防 AI 幻觉）**、**构建一次并验证同一份字节（Build Once, Verify Same Bytes）**。

本文件为**长期不变式手册（Evergreen Runbook）**，不写入某一次发布的临时状态或聊天进度；单次发布证据归档于 `.review-commit-prep/<run-id>/`，滚动验收记录维护在 `.private/05-部署运维/验收记录/`。

---

## 1. 职责分层与控制面权威

| 层次 | 职责 | 仓库入口 | 当前强制级别 |
| --- | --- | --- | --- |
| 项目约定 | DDD 分层、安全边界、必跑命令 | [CLAUDE.md](../CLAUDE.md)、[FRONTEND_GUIDE.md](../blog-web/FRONTEND_GUIDE.md) | 规范 + Review |
| 候选构建 | 运行真实前端测试与相对 `base=./` 生产构建，冻结并校验源码/产物 SHA | [build_frontend_candidate.mjs](build_frontend_candidate.mjs) | **代码强制** |
| 统一门禁 | 离线核验源码证明、真实 Vitest JSON、CDN 清单与公网验收回执 | [release_gate.py](release_gate.py) | **代码强制** |
| 后端候选构建 | 冻结公开源码，在副本运行 vet/完整测试并编译三个静态 Linux 二进制，逐步核对源码/工具/日志 SHA | [build_backend_candidate.py](build_backend_candidate.py)、[backend_evidence.py](backend_evidence.py) | **代码强制** |
| 正式打包 | 强制调用四步 Gate，消费同份后端候选二进制，归档前后复核前后端字节 | [build-release.ps1](build-release.ps1)、[archive-release.py](archive-release.py) | **代码强制** |
| 线上验收 | 匿名真实 Chrome 验收首页 HTML、JS/CSS 哈希、原生缓存事件与 FCP/LCP | [check_release_live.mjs](check_release_live.mjs) | **代码强制** |
| Agent Hook | 在本端工具调用前做极简本地防呆（防漏参数/防误删工作区） | [agent_release_hook.py](agent_release_hook.py) | 辅助防呆（非权威） |
| 持续集成 | 双 OS 运行 Gate/打包合同测试、无浏览器线上检查器测试与前后端构建 | [release-guards.yml](../.github/workflows/release-guards.yml) | CI 验证（分支保护另配） |

**控制面边界**：发布工具统一收口在 `deploy/`，不把发布门禁或缓存验收规则塞入业务 `Handler → App → Domain → Repo`。Hook 仅作轻量本地防呆，真正的发布权威在 `release_gate.py`、`build-release.ps1`、`archive-release.py`、服务器端 `flock` 及远程 CI。

---

## 2. 发布前准备：冻结工作区与变更影响矩阵

### 2.1 工作区冻结与前后端对称校验
1. **停止并发编辑**：开始正式候选构建前，确认本机所有编辑器与其他 Agent 会话已停止改动工作区；`build_frontend_candidate.mjs` 与 `release_gate.py` 会交叉校验全部前端源码 SHA，任何并发写入都会触发 `Source changed during validation` / `BUILD_SOURCE_CHANGED` 中止。
2. **优先基于干净 Commit 发布**：正式发布应尽量先完成精准 `git commit`，避免 dirty 工作区造成“前端构建快照与后端编译源码不一致”或“已提交脚本依赖未提交文件”的前后端撕裂（Split-Brain Release）。
3. **后端对称必跑项**（在 `blog-server/` 执行，正式打包前必须全部为 0 告警/0 失败）：
   ```powershell
   cd blog-server
   go vet ./...
   go test -count=1 ./...
   ```
   若本次涉及配套组件，同步在 `tools/project-link/` 跑 `go vet ./...` + `go test -count=1 ./...`，以及 `python -m unittest discover -s deploy -p "test_*.py"` 与受影响的 `blog-server/tools/codex-sync` 单测。
4. **Windows 执行环境约定**：当系统策略禁用 `.ps1` 包装脚本时，前端命令使用 `npm.cmd` / `npx.cmd`（或由 Node 直接调 `npm-cli.js`），正式打包通过 `powershell -NoProfile -ExecutionPolicy Bypass -File deploy/build-release.ps1 ...` 显式传参调用。

### 2.2 变更影响与契约核对矩阵（Change Impact Matrix）

发布前按本次改动目录逐项核对，避免遗漏关联契约：

| 改动范围 | 发布前必核对契约 | 生产侧动作 / 顺序 |
| --- | --- | --- |
| 新增首页匿名公开 GET API | **必须同步更新** [check_release_live.mjs](check_release_live.mjs) 的 `API_PUBLIC` 白名单及 [test_release_live.mjs](test_release_live.mjs) | 否则线上浏览器验收会被 `Fetch.requestPaused` 拦截判失败 |
| `blog-server/config/` 或环境变量 | 核对生产 `/etc/yia-blog/config.prod.yaml` 缺失新字段时的零值/默认行为；同步更新模板 | 若改生产配置，先备份并记录前后 SHA，禁止改旧 plan 哈希伪装未变 |
| `middleware/` 或长连接/大文件接口 | 核对生产 `/etc/yia-blog/nginx-domain.conf` 的 `X-Real-IP`、超时、`client_max_body_size`、`Upgrade`/`proxy_buffering off` | 仅只读基线核验确认；如需改 Nginx，先 `nginx -t` 并平滑重载 |
| `blog-server/migrations/` | 明确是否向前/向后兼容及不可自动回滚边界；不自动执行迁移或自动选主所有者 | 先审 SQL 并由人工明确确认执行时机与备份点 |
| `quote-service/` | 独立运行目录与 venv 依赖核对 | 切换 `current` 后需额外核验/重启 `yia-blog-quote.service` |
| `tools/project-link/` 或 `codex-sync/` | 核对客户端与服务端 HTTP/WS 协议兼容（如能力位、事件名） | **先发向后兼容的服务端，再重建/重启本机 `yia-link.exe` 或 `bridge.py`** |
| 云端聊天、模型选择与原文历史接口 | 核对 `/admin/ai/chat/*`、`/device/ai/chat/*` 与 `/study/history` 的鉴权、固定请求幂等及原文分页；设备 SSE 使用独立有界流池 | 先发布服务端，再启用新版终端云端入口；旧服务端返回 404 时不得把失败当已切模型或改投电脑队列 |
| `/device/ai/chat/events` | 核对 `text/event-stream`、`Cache-Control: no-store`、禁 Gzip、`X-Accel-Buffering: no`，及配对撤销后的长连接周期复核 | Nginx 此路径须 `proxy_buffering off`、禁止代理缓存并保留长连接超时；正式域配置先只读核对，必要修改经备份与 `nginx -t` 后重载 |

---

## 3. 受控前端候选构建、CDN 上传与逐文件公网验收

### 3.1 受控候选构建（Build Once）
为本次发布创建独立运行目录（输出目录已存在时拒绝覆盖，**保留所有历史失败记录**）：

```powershell
New-Item -ItemType Directory -Force -Path .review-commit-prep/<run-id> | Out-Null
node deploy/build_frontend_candidate.mjs `
  --output-dir .review-commit-prep/<run-id>/frontend-candidate `
  --public-cdn-origin https://yia-static-pilot.pages.dev
```

受控生产器在 `blog-web/` 内执行真实 Vitest（`--maxWorkers=2 --testTimeout=15000 --reporter=json`）与相对 `base=./` 生产构建，导出 `frontend/`、`cdn-upload/`、`cdn-manifest.json`、`frontend-tests.json` 与 `schema=2` 的 `build-proof.json`：
- 仅导出允许的公开静态资源（JS/MJS/CSS/字体及 catalog 公开画作）；严禁包含主站 `index.html`、管理员接口、附件、密钥或 `.private/`。
- 测试、构建、导出前后均校验全部源码与生产器自身 SHA，并将 `release_gate.py`、`release_common.py`、`release_evidence.py`、`release_assets.py` 四个门禁文件纳入候选源码证明；构建成功时仍显式标为 `cdn_uploaded=false / site_deployed=false`。
- 门禁只执行已经读取并校验的同一份辅助模块源码，入口回执记录四个文件的 SHA。工具源码变化或辅助文件证明缺失时必须生成新候选，不能修改旧证明的哈希来复用旧包。
- 普通 `npm run build` 仅用于本机开发检查，**不能替代**带 `build-proof.json` 的受控候选。

### 3.2 Cloudflare Pages 上传与固定八位 Hash 域
将**同一份** `cdn-upload/` 上传至 Cloudflare Pages（`yia-static-pilot`）预览分支并获取平台返回的唯一八位 hash 部署域（例如 `https://<8hex>.yia-static-pilot.pages.dev`）：

```powershell
npx.cmd -y wrangler@4.173.1 whoami
npx.cmd -y wrangler@4.173.1 pages deploy .review-commit-prep/<run-id>/frontend-candidate/cdn-upload `
  --project-name=yia-static-pilot --branch=release-<YYYYMMDD> --commit-dirty=true
```

- 禁止使用会随后续部署漂移的稳定别名（`yia-static-pilot.pages.dev` 或分支别名）作为正式入口域；旧页面懒加载模块依赖唯一八位 hash 域保持不变。

### 3.3 公网逐文件 CDN 验收（不以本机构建替代公网检查）
对实际八位 hash 域执行匿名公网逐文件验收，输出不可覆写的 `cdn-acceptance-<8hex>.json`：
- 核对清单内每个公开资源的 HTTP 200、解码后字节长度与 SHA-256、真实 MIME、`Access-Control-Allow-Origin: *`、`Timing-Allow-Origin: *` 及缓存头（八位哈希版本资产须为精确 7 天 `public, max-age=604800, immutable`，画作等非版本路径为 `public, max-age=0, must-revalidate`）。
- 额外探测不存在的 `.js` 与 `.mjs` 路径，验证返回**真实 HTTP 404**（内容与本地 `404.html` 一致，且 `Cache-Control` 含 `no-store`，绝不能返回 HTTP 200 的 SPA HTML）。
- 任何源码改动后必须重新生成新候选、重新上传并取得新回执，禁止拿旧回执套用新包。

验收使用统一只读入口，固定域、清单和已上传目录必须属于同一份候选；输出已存在时拒绝覆盖，无自动重试：

```powershell
python -B deploy/verify_cdn_acceptance.py `
  --manifest .review-commit-prep/<run-id>/frontend-candidate/cdn-manifest.json `
  --upload-dir .review-commit-prep/<run-id>/frontend-candidate/cdn-upload `
  --origin https://<8hex>.yia-static-pilot.pages.dev `
  --output .review-commit-prep/<run-id>/cdn-acceptance-<8hex>.json
```

该命令逐文件校验本机输入、匿名公网 MIME/字节/CORS/TAO/缓存和 JS/MJS 缺失资源的真实404，最后由独立 Gate 再核验回执，不上传文件或连接生产后端。

---

## 4. 正式打包：单一入口与四步 Gate

正式发布包统一由 [build-release.ps1](build-release.ps1) 生成，直接消费已通过公网验收的同一份相对 base 前端目录，**打包期间不再重新执行前端构建**：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File deploy/build-release.ps1 `
  -FrontendBuildDir .review-commit-prep/<run-id>/frontend-candidate/frontend `
  -FrontendBuildProof .review-commit-prep/<run-id>/frontend-candidate/build-proof.json `
  -CdnManifest .review-commit-prep/<run-id>/frontend-candidate/cdn-manifest.json `
  -CdnAcceptance .review-commit-prep/<run-id>/cdn-acceptance-<8hex>.json `
  -PublicCdnOrigin https://<8hex>.yia-static-pilot.pages.dev `
  -BackendModuleCache <已准备的依赖缓存绝对路径> `
  -OutputRoot .review-commit-prep/<run-id>/releases
```

脚本按顺序调用 [release_gate.py](release_gate.py) 离线校验真实文件（不联网、不读凭据、不改源目录）：
1. **`check-inputs`**：核对 `build-proof.json`（含真实源码、生产器、Vitest JSON、相对 base 配置）、`cdn-manifest.json`、`cdn-acceptance.json` 与固定八位 hash 域；不通过则在创建发布目录和编译后端前立即中止。
2. **`prepare`**：将当前构建 HTML 的入口 JS/CSS/modulepreload 统一固定到已验收的八位 CDN 域，生成 `index.html` 与 `entry-receipt.json`。
3. **`verify`**：重新解析固定入口 HTML 及传递模块依赖图（含 `.mjs` worker），拒绝混域、回退原站 `/assets/`、未验收别名或输入篡改。
4. **`check-package`**：后端候选通过后，复制其同一份 `blog-server`、`bootstrap-admin`、`devcheck` 静态二进制与冻结迁移，再在归档前复检发布包实际 `public/` 目录与 `SOURCE.json`。

后端候选由 [build_backend_candidate.py](build_backend_candidate.py) 在独立公开源码副本中运行 `go vet`、完整 `go test -json` 与三份静态 `linux/amd64` 构建；每项前后复核原源码、副本和生产器自身，不复制真实 YAML、日志、上传文件或记忆。`backend-build-proof.json` 绑定源码、工具、命令日志、精确 skip 与二进制 SHA；Windows 普通测试不能宣称执行了 Linux race。打包消费相同候选并写入 `BACKEND-BUILD.json`，`SOURCE.json` 绑定证明 SHA，归档再独立核验三份二进制。

依赖必须预先准备；候选默认离线且禁止改模块版本，缓存缺失直接失败。`BackendGoExecutable`、`BackendCacheRoot`、`BackendTempRoot`、`BackendModuleCache`、`BackendAllowedSkips` 均为明确的本机路径参数。未识别的 skip 拒绝通过，外部 Sol/Redis opt-in 与 Windows 符号链接用例只按精确身份及原因记录。额外 skip 文件不得用来隐去未验证的行为。

最后由 [archive-release.py](archive-release.py) 生成规范化权限的 PAX `.tar.gz` 归档，并在归档前后**解包核验 tar 内全部成员字节 SHA-256** 与 `SHA256SUMS`、`SOURCE.json`、`FRONTEND-GATE.json` 一致。任何一步失败立即停止，严禁绕过 Gate 或手工拼包。

---

## 5. 服务器发布、互斥锁与自动回退

### 5.1 零明文凭据与新鲜基线
- 生产 SSH 认证通过本机临时登录助手（如 `server-login.py`）由用户在浏览器输入密码，**密码不写入磁盘、不进入对话上下文**；会话结束后立即写入 `STOP-SERVER-SESSION` 优雅关闭并核对状态为 `closed`。
- 任何写操作前必须先跑只读基线核验，实时采集：当前 `/srv/yia-blog/current` 目标与二进制/HTML SHA、`yia-blog.service` 进程信息、MySQL/Redis 状态、磁盘余量、Nginx 关键特性（`X-Real-IP` / `Upgrade` / `proxy_buffering off`）及受保护文件哈希。

### 5.2 发布前备份、上传与持锁原子切换
1. **发布前备份**：先触发 `systemctl start yia-blog-backup.service` 并确认生成新备份目录且 `success.json` 中 `status == "BACKUP_OK"`。
2. **上传并核验归档**：上传本次已验证的同一份 `.tar.gz`，在服务器重新计算 SHA-256 与本机归档哈希逐字比对，不一致立即中止。
3. **持共用发布锁切换（`/run/yia-blog-deploy.lock`）**：
   - 核对当前 `current` 与受保护文件哈希未发生漂移；
   - 安全解包到 `/srv/yia-blog/releases/<release-name>`（拦截路径穿越与非普通文件），逐行复验 `SHA256SUMS` 与入口 `index.html` SHA；
   - 合并保留上一版本的 `public/assets`（兼容未刷新旧页面），并确认合并后 `index.html` 字节未变；
   - 原子替换 `/srv/yia-blog/current` 软链并 `systemctl restart yia-blog.service`。

<a id="sftp-v2"></a>
#### SFTP 整包传输与显式续传

默认 `queue` 兼容原有助手。使用 `sftp` 时，基线、备份、持锁传输与切换共四个队列动作。归档字节经过独立 SFTP 通道，脚本和回执仍走原受控队列。新旧工具哈希不同，旧 bundle 不可混用。离线渲染示例：

```powershell
python -B deploy/deployment_cli.py deploy --run-dir $run --plan $plan --transport sftp --output-dir $freshBundle
python -B deploy/deployment_cli.py deploy --run-dir $run --plan $plan --transport resume --output-dir $newResumeBundle
```

第二条仅用于确认中断且仍有部分文件时，必须保留首次执行证据。使用同一份未过期计划、新输出目录并重新审阅，复核原备份回执。绝不自动续传或回退另一种传输方式。已完成归档、计划漂移或回执失效时停止，先核对服务器状态。独立回滚继续使用原队列。

**登录助手接入。** [delivery_session.py](delivery_session.py) 按本机固定的文件 SHA 加载私有登录助手，保留原有主机密钥、认证、白名单和脚本 SHA 核对。原助手不写入仓库。发布会话将适配器指纹写入 ready 状态，stream 动作使用同一 SSHClient 的 SFTP 通道。未接入的旧助手继续使用 queue。

两条路径共用原有结果大小、只读标记、job 身份、脚本哈希与会话回执核对。适配器只复用已认证的 Paramiko SSHClient。远端需 Python 3、Linux flock、同一文件系统的暂存目录与归档目录。控制通道持锁，重新检查基线和备份，返回暂存长度和前缀 SHA。客户端校验前缀后以 256 KiB 块流水写入，关闭通道并核实长度和本机 SHA 后通知远端。远端重新核对基线、备份及整包 SHA，刷盘后以不覆盖方式发布归档。目标存在、链接异常、字节不符、超时均停止。回执增加 `offset`、`sent_bytes` 和 `elapsed_ms`。确认归档不代表服务已切换。

执行依旧需要单独授权、`--execute`、已审阅 `--bundle-dir`、已登录 `--session-dir` 和渲染时完全一致的 `--transport`。传输会占用共用锁，适配器默认时限 420 秒，远程等待确认最多 600 秒。失联后先查原始回执和实际远端状态，不凭本地超时断定失败或自动重发。会话结束仍按 5.1 关闭。

### 5.3 切换后三级本地冒烟与自动回滚
切换重启后在**释放发布锁前**完成本地验证：
1. **进程与指纹**：`yia-blog.service` 处于 `active (running)`，且 `/proc/<MainPID>/exe` 指向新 release 二进制且 SHA-256 一致；
2. **存活探测**：`GET http://127.0.0.1:8081/ping` 返回 HTTP 200；
3. **只读业务冒烟**：验证核心只读接口返回 HTTP 200 且业务 `code == 200`（如 `/api/blog/v1/traffic/summary`、`/api/blog/v1/article/listArticle`、`/api/blog/v1/category/listCategory?pageNum=1&pageSize=20`）。

**自动回滚**：以上任一项失败，立即在同一把发布锁内把 `/srv/yia-blog/current` 原子切回切换前基线 release、重启 `yia-blog.service`、验证 `/ping` 恢复并返回非 0，保留现场日志，**绝不擅自删除运行数据或回滚数据库**。

### 5.4 旧版本保留与磁盘生命周期
- 旧 CDN 八位 hash 部署与旧原站 release 按 **7 天支持窗口**保留（禁止在支持期内手工删除当前或回退基线部署）。
- 定期盘点 `/srv/yia-blog/releases/`、`/root/*.tar.gz` 与合并后的 `public/assets/` 体积，避免低容量 VPS 磁盘被历史包与滚雪球式旧资产打满；清理须单独确认，严禁删除当前 `current` 与上一可回退基线。

---

## 6. 线上验收与如实汇报标准

上线后**分别**核验并如实记录三类独立状态（三者不互相替代）：
1. **运行版本与公网接口**：
   - 实测 `https://sryia.cn/` 的响应正文 SHA-256 与 Gate 入口一致、`Cache-Control: no-cache`、`Content-Type: text/html`；
   - 实测核心公开接口正常（如 `/api/blog/v1/traffic/summary` 返回 `no-store` 与健康状态）、管理员接口匿名访问被拒绝（如 `/api/blog/v1/admin/traffic/metrics` 拦截）；
   - 本次涉及的新增交互、登录权限与写入路径按必要范围验收（匿名检查不替代管理员页面实点）。
2. **真实浏览器首页与刷新验收**：
   ```powershell
   node deploy/check_release_live.mjs `
     --entry-dir .review-commit-prep/<run-id>/releases/<release-name>-entry `
     --output-dir .review-commit-prep/<run-id>/live-check `
     --pairs 3 --max-fcp-ms 5000 --max-lcp-ms 8000 `
     --playwright-module <绝对路径> --browser-executable <绝对路径>
   ```
   - 匿名读取首页及 `API_PUBLIC` 允许的公开接口，在 `390×844` 与 `1366×900` 各跑 3 对首次+普通刷新，验证 HTML 哈希、加载 JS/CSS 哈希、原生 CDP 缓存事件/真实 304（`transferSize=0` 单独不算缓存命中）及 FCP/LCP。
   - 仅当 `passed`、`measurements_valid`、`cacheReuseVerified`、`budget_assessed`、`budget_passed` 全部为 `true` 时，方可宣称本范围性能验收通过；出现任何网络异常、样本缺失或无头浏览器未上报指标时，保留原报告为 `LIVE_RELEASE_UNCONFIRMED`，**绝不筛选重跑覆盖失败记录**。
   - 5000/8000 ms 为明显回退警戒线而非最终体验目标；Chrome 手机视口不等于实体 Safari 真机验收。

---

## 7. CI 覆盖、证据与剩余工具链工作

### 7.1 源码验证矩阵

[release-guards.yml](../.github/workflows/release-guards.yml) 保留原有检查名称，并分别定义以下验证。CI 只验证源码；不持有生产凭据、不上传 CDN、不连接服务器或部署。新增定义的远程执行结果必须以对应提交的 Actions 回执为准。

| 检查 | 平台 | 覆盖范围 |
| --- | --- | --- |
| Release contract | Ubuntu / Windows | Gate、Hook、打包合同；合成备份与 Nginx 预检；不允许 skipped |
| Frontend build | Ubuntu | Node 线上检查器合同、前端全部单测、类型检查及构建 |
| Backend test and build | Ubuntu | 主后端全部 `go test -race`、`go vet`、`go build`，包含 DDD 架构测试 |
| Repository guard | Ubuntu | 结构、密钥、守卫与 CI runner 测试；Codex 五模块及额外 Bridge/Export |
| Project-link CLI | Ubuntu | CLI 全部 `go test -race`、`go vet` 与构建 |
| Windows native IPC and launcher | Windows | 原生 IPC/Job、完整 Bridge/Export、系统 C# 编译器构建 Launcher、Launcher 生命周期、安装合同 |
| Quote service | Ubuntu | 独立临时 venv，生产依赖固定版本＋测试 constraints；`pip check` 与全部 pytest，Mock 来源和临时数据 |
| Nginx rate-limit integration | Ubuntu / Docker | 明确准备固定 digest 的官方测试镜像，再在 `network none`、无宿主端口的临时容器中检查真实模板 |

Ubuntu 的 `test_backup.py`、`test_nginx_preflight.py` 和 `test_nginx_rate_limit.py` 是公开测试源码。备份和预检只使用 Mock/合成文件；Docker 限流检查不隐式拉镜像、不操作真实服务。其他本机运维材料仍不进入 Git。

### 7.2 统一执行与跳过边界

[tools/ci/run_checks.py](../tools/ci/run_checks.py) 对每次执行保留 `tests.log` 和 `results.json`，原生任务另保留编译/安装日志，pytest 保留 JUnit XML。输出目录已存在时拒绝覆盖，失败不自动重试；Actions 在成功或失败时均上传日志。

- Windows 原生任务使用短临时根（不超过 64 UTF-16 units），避免测试目录消耗 Windows 附件路径预算；测试失败后不改变业务代码来伪造成功。
- Skip 必须匹配具体平台、测试完整 ID 和原因。Linux 仅放行明确的 Windows 专用用例；Windows 仅允许既有的 symlink 权限限制用例。新增或原因变化的 skip 直接失败；Windows 原生 IPC、Launcher、junction 用例必须被收集并执行，缺失原生用例也会失败。安装合同还须返回完整的 5 项检查结果。
- Quote 在 runner 临时 venv 中安装 `requirements.prod.txt`、`requirements.test.txt`，由 `constraints.test.txt` 固定解析版本；不改开发者环境。pytest 必须实际收集并执行，零测试、errors/failures/skips 均失败。来源与持久化数据仅用 Mock/临时目录。
- Docker 集成任务独立于普通单测，镜像在 workflow 中明确准备；镜像缺失、Docker 不可用、模板语法或行为错误都应返回失败，不降为静默 skip。
- 远程分支保护、必需检查与环境审批需由有权限者在 GitHub 单独确认。定义 workflow 不等于启用了保护；匿名 API 的 401 不能作为保护已生效的证据。

### 7.3 受控工具入口与远程治理边界

- **后端构建证明**：独立使用 `python -B deploy/build_backend_candidate.py build --repo-root <公开源码根> --output-dir <新候选目录> --module-cache <已有缓存>`；`verify` 重新核对来源、完整测试日志、候选二进制及可选发布包。可消费干净 Commit、临时 worktree 或当前公开源码，冻结机制不替代用户的提交授权。
- **部署与独立回滚**：[deployment_cli.py](deployment_cli.py) 使用参数化计划和运行目录，默认只离线校验/生成可审閱脚本；显式 `--execute` 才向已连接的受控会话提交。部署和回滚分别绑定新鲜来源、目标、受保护配置和二进制 SHA，不能把离线生成说成已上线。计划中不包含密码或Key。
- 部署 CLI 的 `RELEASE_ACTIVATED` 仅表示 Go 进程、存活和核心只读接口验收；当前不负责语录服务切换。涉及 `quote-service/` 运行源码或依赖变化时，仍须按变更矩阵与 `deploy/ubuntu/README-quote.md` 独立准备依赖、重启、健康检查和回退，不能假定更改 `current` 软链就更新了已运行的语录进程。
- **配置只读预检**：在 `blog-server/` 内运行 `go run ./cmd/devcheck -config-only -json -config <配置路径>`，只检查生产监听、pprof、连接字段、JWT、CORS、时长和扩展模型配置，不连接数据库/Redis/模型或创建日志目录，不打印配置值和密钥。正常 `devcheck` 仍保留原有只读连接冒烟，两种模式结果分别说明。
- **远程治理与 PR 协作**：`main` 通过 PR 合并，必须通过第 7.1 节全部 9 项检查并基于最新主分支验证；个人仓库不要求额外审批人，保留防删除、防强推和无 bypass。规则须由有权限账号配置并回读确认，必需检查绑定真实 GitHub Actions 来源和精确检查名称。本机安装工具、新增 workflow 和旧提交绿灯不能替代当前提交的远程回执；任务分支的提交、推送和合并遵守用户当前授权范围。
- **M 系列业务修复**：记忆保存、隔离、原文检索及恢复另立任务，工程 CI 扩面和等价拆分不改变其业务规则或存储格式。

## 8. 本机持续交付

入口为 [delivery.py](delivery.py)。仅由本机显式发起，GitHub Actions 继续负责九项检查。合并 main 不会启动 CDN 上传或服务器切换。每次运行保存在仓库内 `.review-commit-prep/delivery/<run>/`，包含原始日志和分步回执。不要把这些目录上传到公开仓库。

### 8.1 检查影响范围

```powershell
python -B deploy/delivery.py inspect
python -B deploy/delivery.py inspect --base $lastDeployedCommit
```

省略基线仅分析当前工作区相对 HEAD 的差异。发布时传入最后一次实际部署的完整提交 SHA，必须在本地历史中且是 HEAD 的祖先。浅克隆缺少该提交时先补齐历史。工具同时统计已提交、暂存、未暂存和未跟踪的公开文件。重命名按旧路径及新路径分别判断。工程、文档、CI 改动返回 no_deployment，应用改动返回 candidate，迁移、配置、语录服务、独立客户端和未知范围进入 manual_review。人工复核项走本指南原有流程。

### 8.2 生成交付包

准备干净的 main、已登录的 Wrangler、可用的 gh（公开仓库也可指定 `--public` 匿名读取）、前端锁定依赖、Node、PowerShell 7、Python 3.11+、Go 和已有模块缓存。核对 GitHub 仓库和目标提交。此步骤会向公网发布静态文件，须取得单独授权。

```powershell
python -B deploy/delivery.py prepare --run $runId --base $lastDeployedCommit --repo $ownerRepo --ci-run $runNumber --attempt 1 --module-cache $moduleCache --publish-cdn
```

省略 `--ci-run` 时按当前 main 提交查找唯一的 release-guards.yml push 运行。指定时使用 Actions URL 的数字 run ID，重跑须指定正确的 `--attempt`。两种方式都在构建前和上传前复核远端 main、工作流路径、同一 run 和 attempt 及九项检查，分别保存 `ci.json` 和 `ci-before-upload.json`。构建期间 main 前进或 CI 重跑时停止，不上传。暂存区和工作区分别检查，即使两处差异相互抵消也会阻止构建。

只接受 `Yia-Ovo/yia-blog`。两个 CI 回执分别记录九项任务的名称、ID、SHA、run ID、attempt、GitHub Actions 应用 ID、状态和结论。逐项交叉核对 attempt 的 jobs 与 check-runs，重跑部分任务、混入旧 attempt、来源不符或两次证据不一致时停止。

前端只构建一次。对照构建证明、测试证据和清单，核对待上传目录的完整路径集合、类型、长度和 SHA-256。拒绝多余目录、链接、硬链接及内容变化。Wrangler 只读取独立快照，上传前复核原目录与快照，上传后复核快照，再逐文件验收唯一固定域。打包后及载入审批材料时，核对归档 SHA、包内提交、空的源码状态、CI 证据、固定域及本轮前端、入口、CDN 和后端证明摘要。缺少新证据的旧自动化运行不能直接沿用。输出 prepare.json 和本地 release-notes.txt。发布说明来自提交标题，分享前人工复核。此时生产服务仍未切换。

### 8.3 已有独立会话的兼容流程

按第 5 节由已有登录助手获取新鲜基线，按 deployment_plan.py 生成严格计划，绑定 prepare.json 指向的归档。助手登录和计划准备仍独立进行。先离线渲染，核对计划、目标与脚本。仅在用户授权该包和清单上线后才运行 execute，两个审批值须来自已审阅的 render.json。

```powershell
python -B deploy/delivery.py render --run $runId --plan $absolutePlan
python -B deploy/delivery.py execute --run $runId --plan $absolutePlan --session $sessionDir --approve-sha $archiveSha --approve-manifest $manifestSha --playwright $playwrightModule --browser $browserExecutable
```

默认走现有队列，已接入适配器后可在两步同时指定 `--transport sftp`。独立续传和回滚遵照第 5 节。登录结束后关闭助手。工具不会自动重试或覆盖失败。出现 started 但未生成成功回执时先读分步日志和远端状态。若已有 activated.json 而没有成功的 execute.json，服务已切换，公网验收尚未确认，禁止盲目重复部署。切换阶段的健康检查失败由原受控脚本执行回退，公网性能验收失败单独记录。

### 8.4 在本机监听 main

[delivery_watch.py](delivery_watch.py) 在当前终端轮询，Ctrl+C 停止。不会注册计划任务、拉取远端代码、切换分支或自动更新上线基线。没有启动监听器时，推送只运行原有 CI。默认通过已登录的 gh 读取 GitHub；公开仓库可追加 `--public`，直接匿名请求 GitHub API。默认间隔 300 秒。省略 `--watch` 时只检查一次，待运行返回 2，CI 阻断返回 1。

```powershell
python -B deploy/delivery_watch.py --repo $ownerRepo --base $lastDeployedCommit --watch
```

按仓库、已上线基线、main SHA、run ID 和 attempt 去重，在 `.review-commit-prep/delivery/events/` 保存建议。只接受 main 的指定工作流 push 事件，按本次 attempt 逐项检查九个任务。比较结果为空、达到 300 个文件上限、基线不在祖先链或触及特殊模块时转人工核对。事件文件不能替代发布前的本地差异和远端 CI 复核。网络错误或身份异常会停止本次运行，默认不自动重试。

如已明确批准某个完整提交的 CDN 上传，可使用一次性命令。当前远端还在已上线基线时等待，目标提交出现且 CI 通过后才启动第 8.2 节流程。远端出现其他提交、本地 main 未同步或工作区有改动都会停止。不要在开发分支运行，也不要预授权未来未知提交。

```powershell
python -B deploy/delivery_watch.py --repo $ownerRepo --base $lastDeployedCommit --watch --prepare-head $approvedCommit --publish-cdn --module-cache $moduleCache --run $runId
```

### 8.5 从只读登录到人工审批

以下流程替代 8.3 的手工计划和会话。只在授权连接目标机后运行。登录助手来自本机可信的 server-login.py，必须先独立审阅脚本、依赖、目标主机和可信主机密钥。默认从已忽略的 `.private/delivery-helper.json` 读取 path 和 sha256 两个字段。也可显式指定 `--helper` 绝对路径和 `--helper-sha`。文件发生变化时停止，重新审阅后再固定新指纹。不要传入账户密码、令牌或登录页链接。

```powershell
python -B deploy/delivery.py login --run $runId
```

终端 A 启动仅监听 127.0.0.1 的登录页，有效 10 分钟。登录成功后关闭页面监听，通过同一 SSH 会话只读核对 current、进程、服务、磁盘和受保护文件。依赖目标机已有的 yia-blog、mysql、redis-server、nginx 服务和 /etc/yia-blog 下的 Nginx 配置。配置特征只返回布尔值，不能证明运行中配置与文件完全一致。自动核验本地归档证明，生成 plan.json、reviewed/ 和 render.json，输出目标版本、Nginx 特征、两项 SHA 和有效期。在此等待期间不执行备份、传输或切换。

检查目标机、旧版与新版、配置特征、计划和渲染脚本。只读探测与持锁复核使用相同的可选配置范围，包括语录服务单元、`quote-service.env`、`92-quote-provider.conf` 和三份 Nginx 配置。文件存在时必须声明指纹，新增、缺失或变化都会阻止继续。此检查不负责重启语录服务。

若不批准，在当前运行目录的 session 下创建空的 STOP-SERVER-SESSION，检查 server-session-state.json 为 closed。基线有效期 30 分钟。超时、不匹配或会话中断时保留原记录，先核查实际状态。

仅经用户批准后在终端 B 使用同一个运行编号和已核对的两个完整 SHA。不要自动把未审阅的输出接到 execute。省略 plan 和 session 时绑定本次登录生成的计划和会话，使用 SFTP。未确认、指纹不符、计划内容变化或浏览器路径缺失均不能启动切换。

```powershell
python -B deploy/delivery.py execute --run $runId --approve-sha $archiveSha --approve-manifest $manifestSha --playwright $playwrightModule --browser $browserExecutable
```

会话仅接受本次审阅清单中的精确任务及顺序。完成或失败后关闭连接并复核 closed。线上浏览器验收与服务激活分别记录，按 8.3 处理异常。下次监听的基线需人工核对实际已上线的提交，不能用最新推送代替。

### 8.6 内置会话被拒或传输中断后的人工恢复

审批、计划、运行环境等预检失败只记录独立的 `preflight-rejected-*.json`，不消耗执行标记。内置会话会请求关闭并核验 closed 和未认证状态。独立外部会话由其所有者关闭。并发执行者不能接管已有锁。遇到未释放的锁、缺失的回执、已排入切换任务或状态不明时停止并人工核查。

只有原计划未过期，且原会话已关闭、预检被拒而未入队，或前两步已成功且第三步有可核对的中断证据时，才可在**重新取得连接许可**后另开尝试。首次来源是 `initial`，以后使用上次的尝试编号。新编号须唯一。新会话只读复核基线和原计划，续传还要核对目标不存在、备份成功回执、部分文件长度和前缀。不会延长原 30 分钟时限。

```powershell
python -B deploy/delivery.py login --run $runId --recover-from initial --attempt-id retry-1
```

在 `attempts/retry-1/` 审阅全新清单与脚本。确认归档 SHA、清单 SHA、传输方式及剩余有效期。以下命令仅在取得本次独立执行批准后使用。续传模式在共用锁内复核原备份，不再次备份，只发送余量。失败保留原始证据，禁止自动重试、自动换传输方式或复用旧审批。

```powershell
python -B deploy/delivery.py execute --run $runId --attempt-id retry-1 --approve-sha $archiveSha --approve-manifest $newManifestSha --playwright $playwrightModule --browser $browserExecutable
```
