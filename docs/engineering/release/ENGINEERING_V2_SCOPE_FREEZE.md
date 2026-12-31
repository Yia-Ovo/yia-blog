# Yia Engineering V2.0 范围冻结

> **状态：APPROVED — EFFECTIVE（所有者已批准；自包含本文件的独立治理 PR 合并起生效）**
>
> 所有者：`Yia-Ovo`｜批准日期：2027-01-01｜批准记录：[approvals/V2.0-FREEZE-0001.json](approvals/V2.0-FREEZE-0001.json)
>
> 本文件为所有者批准的正式冻结记录。所有者同时明确：scope-guard 独立审批，暂不授权实现。本批准不授权创建 Tag、修改 Workflow/Ruleset/Hooks/CODEOWNERS 或必需审批人，也不授权执行生产操作；相关事项仍须另行申请授权。Memory V2 作为独立产品阶段按路线图推进，不因本冻结被阻止。
>
> 原草案日期：2026-12-31；批准并定稿：2027-01-01

## 1. 目的与适用范围

本文件冻结 Yia Engineering V2.0 的发布内容：一个不可变的发布基线、该基线的公开文件清单与 SHA-256 语义、V2.0 的功能范围、明确排除项，以及冻结生效后的变更边界。

- 仓库：`Yia-Ovo/yia-blog`
- 发布分支：`main`
- 发布基线：`e34f24f2636f71a53cc6ac4329dccfa969e17d52`
- 配套文件：
  - [变更控制](ENGINEERING_V2_CHANGE_CONTROL.md)
  - [发布清单](ENGINEERING_V2_RELEASE_MANIFEST.json)
  - [冻结验收记录](ENGINEERING_V2_FREEZE_ACCEPTANCE.md)

本文件只冻结 V2.0 的发布内容与边界，不授予任何执行者（包括 AI Agent）修改仓库、调整 Workflow、改动 Ruleset、创建 Tag 或执行生产操作的权限。

## 2. 最终稳定基线

| 项目 | 值 |
| --- | --- |
| 仓库 | `Yia-Ovo/yia-blog` |
| 分支 | `main` |
| 发布基线 Commit（完整 SHA） | `e34f24f2636f71a53cc6ac4329dccfa969e17d52` |
| Commit Tree（完整 SHA） | `d54e2f849f28bcd1936030ec776d97aed288eb9c` |
| 父提交 | `d68345a176d5e44a3c13afdf1de15697491f7cfe`（仅一个父提交） |
| 提交时间（UTC） | `2026-12-31T13:21:16Z` |
| 提交主题 | `fix(ci): make Windows native state publication reliable (#7)` |
| 前一基线 Commit | `83688884b404f79a6d6c49dd507b25d85ce9c060` |
| 前一基线 Tree | `72e91b6b8b73c935ea2d58e5f521f20f3a79c475` |
| 公开受跟踪文件数 | 1,471 |
| 公开文件 Git blob 字节总数 | 24,070,044 |
| 文件模式 | 1,470 个 `100644`；1 个 `100755`（`.githooks/pre-commit`） |
| 子模块 / 符号链接 | 0 / 0 |

核验来源为 GitHub REST API、`git ls-remote origin refs/heads/main` 与本地 Git 对象交叉核对；审计期间 `main` 未超出上述基线。GitHub 的 `refs/heads/main`、合并提交的 Tree、本地 `origin/main` 以及 `e34f24f` 的对象 SHA 一致。

注意：本机当前检出的分支是 `fix/windows-native-state-race`（`d353098824c19b21a43421509391737ccca57649`），其 Tree 与 `e34f24f` 相同且工作区干净；本地 `main` 分支引用仍为 `83688884b404f79a6d6c49dd507b25d85ce9c060`。本次只读审计未更新本地 `main`、未切换分支。冻结与后续核验必须以完整 Commit SHA 和 `origin/main` / GitHub 引用为准，不能使用缩写或过期的本地 `main`。

## 3. V2.0 功能范围

相对前一基线 `83688884b404f79a6d6c49dd507b25d85ce9c060`，V2.0 共改动 **28 个公开文件**：新增 17 个、修改 11 个，由 PR #6（26 个文件）与 PR #7（2 个文件）组成。

### 3.1 工程提效工具与仓库规范（7 个文件）

- `tools/engineering/assist.py`：任务分级与软预算、限量日志摘要，以及本机接力辅助。
- `tools/engineering/watch_ci.py`：跟踪确定的 CI 运行，核对 GitHub Actions 来源、运行/attempt、SHA、PR 关联与九项检查。
- `tools/engineering/check_local_login.py`：使用本机套接字、临时测试密钥与合成数据检查本机登录助手、SSH 认证、探测脚本传输和 SFTP 续传；不接触生产服务器。
- `tools/engineering/test_engineering.py` 与 `tools/engineering/README.md`：工程工具的离线测试与使用说明。
- `CLAUDE.md`：补充单人默认、预算、接力与 CI 证据约束。
- `.gitignore`：逐文件放行新增工程工具与测试，保持私有与证据目录忽略规则。

### 3.2 CI 接入（1 个文件）

- `.github/workflows/release-guards.yml`：在既有 `Repository structure guard and codex-sync tests` 任务中增加“Test engineering tools offline”步骤，执行工程工具离线测试。
- 未新增 Required Check，未改变九项必需检查的名称或来源；仍由同一 Ruleset 要求九项检查。

### 3.3 受控交付与部署自动化（18 个文件）

- 交付编排与证据：`deploy/delivery.py`、`delivery_evidence.py`、`delivery_probe.py`、`delivery_recovery.py`、`delivery_session.py`、`delivery_watch.py`。
- 部署计划与传输：`deploy/deployment_cli.py`、`deployment_plan.py`、`deployment_remote.py`、`deployment_sftp.py`、`deployment_stream.py`、`deployment_transport.py`。
- 发布说明与测试：`deploy/RELEASE_GUIDE.md`、`deploy/test_build_release.py`、`test_delivery.py`、`test_delivery_automation.py`、`test_delivery_safety.py`、`test_deployment_sftp.py`。
- 能力范围包括：变更分类、上传前独立快照核对、审批前核对归档来源、受控续传与发布会话/监听、只读基线探测、计划审批和异常证据保留；上传适配器由已有登录助手加载。
- **本轮没有生产部署、CDN 上传、数据库迁移、生产 SSH 操作、回滚或业务前端改动。**

### 3.4 Windows native 测试夹具状态发布竞态修复（2 个文件）

- `blog-server/tools/codex-sync/stdio_native.py`：`atomic_json` 对 Windows `WinError 5/32` 共享冲突最多尝试 8 次，尝试间最多等待 7 次、每次 25ms；持续失败时尽力清理 `.tmp` 并原样抛出异常。
- `blog-server/tools/codex-sync/test_desktop_proxy_integration.py`：fake backend 在发送 `initialize` 成功响应前完成 `child_pid` 状态发布，发布失败时清理本次启动的 child 并保留原始异常；新增 6 项回归测试，覆盖精确重试次数/等待次数、持续占用、非共享错误、临时文件清理、发布顺序与 child 清理。
- 该修复针对测试夹具与状态原子发布，不改变 Handler、App、Domain、Repo 业务分层调用链；Broker 注册文件写入复用更新后的 `atomic_json`。
- 最终 PR 与 main 的 Windows native 合同均为 244 项测试、0 failure、0 error、0 skip、0 unexpected skip，安装器 5/5 通过。

### 3.5 文件清单（28 个改动文件）

| 分组 | 数量 | 文件 |
| --- | ---: | --- |
| 工程提效与规范 | 7 | `.gitignore`、`CLAUDE.md`、`tools/engineering/README.md`、`tools/engineering/assist.py`、`tools/engineering/check_local_login.py`、`tools/engineering/test_engineering.py`、`tools/engineering/watch_ci.py` |
| CI 接入 | 1 | `.github/workflows/release-guards.yml` |
| 受控交付自动化 | 18 | `deploy/RELEASE_GUIDE.md`、`deploy/delivery.py`、`deploy/delivery_evidence.py`、`deploy/delivery_probe.py`、`deploy/delivery_recovery.py`、`deploy/delivery_session.py`、`deploy/delivery_watch.py`、`deploy/deployment_cli.py`、`deploy/deployment_plan.py`、`deploy/deployment_remote.py`、`deploy/deployment_sftp.py`、`deploy/deployment_stream.py`、`deploy/deployment_transport.py`、`deploy/test_build_release.py`、`deploy/test_delivery.py`、`deploy/test_delivery_automation.py`、`deploy/test_delivery_safety.py`、`deploy/test_deployment_sftp.py` |
| Windows native 夹具修复 | 2 | `blog-server/tools/codex-sync/stdio_native.py`、`blog-server/tools/codex-sync/test_desktop_proxy_integration.py` |

每个改动文件的 Git 改动状态、所属 PR、分组、基线 blob、字节数、SHA-256，以及修改前版本的 blob/SHA-256，均记录在 [发布清单](ENGINEERING_V2_RELEASE_MANIFEST.json) 的 `v2_changes`。全部 1,471 个公开文件在 `files` 中逐项列出。

### 3.6 明确不属于 V2.0 的内容

- **M 系列**：本轮工作树保持不动。Memory V2 属于后续优先产品研发阶段，不纳入 V2.0 原始工程交付，但也不因冻结而被禁止；修改冻结工程基础设施时按 B 类审批。
- **代码规范/格式护栏候选**：独立 worktree `D:/develop/yia-blog-guardrails`（分支 `fix/code-standard-guards`，HEAD `32c7d52da6881a9c948a2a88834bd4f062a3fa65`）保留的 41 项未提交变更不属于 V2.0；本次审计未修改该 worktree。
- **后续版本**：C 类一般功能和优化纳入后续规划，不扩大 V2.0 范围；Memory V2 按独立产品路线优先推进，不自动被此工程冻结条款转为 C/V2.1。
- **生产操作**：生产部署、CDN 上传、生产 SSH、数据库迁移与回滚不属于 V2.0 交付内容，本轮也未执行。
- **冻结记录自身与护栏实现**：四份冻结文件的定稿、入库，以及 scope-guard 的实现/启用，是发布基线之后另行审批的治理变更，不属于 V2.0 功能范围；当前 scope-guard **未实现、未启用**。
- **其他分支与非公开文件**：其他分支（如 AI 交互类修复分支）不属于 V2.0；`.review-commit-prep/`、`.private/`、`.tmp/` 等被忽略的本机证据/私有目录不是公开受跟踪文件。

## 4. 公开文件清单与 SHA-256 语义

[发布清单](ENGINEERING_V2_RELEASE_MANIFEST.json) 是 V2.0 公开文件清单的权威记录，包含：

- `release_baseline` 与 `previous_baseline`：完整 Commit、Tree、父子关系、提交时间与主题。
- `file_inventory`：受跟踪文件数 1,471、总字节数、模式分布与哈希语义。
- `files`：按路径排序的全部 1,471 个公开文件，每项含 `path`、`mode`、`blob`（Git 对象 ID）、`bytes`、`sha256`。
- `v2_changes`：相对前一基线的 28 个改动文件，含状态、PR、分组、基线与修改前版本的 SHA-256/blob/字节数。
- `v2_change_groups`：四个功能分组的说明与文件路径。

哈希语义：

1. 每个 `sha256` 是对发布基线提交 `e34f24f2636f71a53cc6ac4329dccfa969e17d52` 中对应 Git blob 的**原始字节**计算的 SHA-256（可用 `git cat-file blob <blob>` 复现），不是对工作区检出文件计算。这样可以避免 CRLF/LF 转换、换行符或其他检出配置导致的差异。
2. `bytes` 是该 Git blob 的字节数；`mode` 是该树条目的 Git 模式。清单覆盖该提交的全部受跟踪文件，基线中没有子模块和符号链接。
3. `manifest` 自身无法嵌入自己的 SHA-256；其 SHA-256 记录在 [冻结验收记录](ENGINEERING_V2_FREEZE_ACCEPTANCE.md) 与外部评审哈希清单中。正式生效时，以所有者批准后的最终定稿 manifest 版本及其 SHA-256 为准。
4. 清单不包含被 `.gitignore` 忽略的本机证据目录（包括 `.review-commit-prep/`）；这些目录不能作为公开发布文件，也不能替代 Git 中的冻结记录。

## 5. 验收依据摘要

完整证据、SHA-256 与限制见 [冻结验收记录](ENGINEERING_V2_FREEZE_ACCEPTANCE.md)。关键事实：

- PR #6（head `cef44748caea046549b393b31fd3df4dbfd8fa7d`）Squash 合并为 `d68345a176d5e44a3c13afdf1de15697491f7cfe`，含 26 个文件；PR #6 的远程验收 Run `52948233462` 九项全部成功。
- PR #6 合并后 main 的 Run `52958197204` 中 Windows native 合同失败（8/9），定位为测试夹具状态发布竞态；PR #7（head `d353098824c19b21a43421509391737ccca57649`）修复并合并为 `e34f24f2636f71a53cc6ac4329dccfa969e17d52`。
- PR #7 的 Run `52971404031`（`pull_request`、attempt 1）九项全部 `completed/success`；合并后 main 的 Run `52972126154`（`push`、attempt 1）九项全部 `completed/success`。
- 最终修复报告 SHA-256 为 `b5e79650eaae8c391a23246909d1d1ec019947d1e88f5b5227e305334ecbb8b4`；最终证据清单 SHA-256 为 `bb245fcec1ca92de98f7d506be674b8d4f4d4f9c3befd95cf42cb7e8d271ad0f`，其列出的 22 个文件已逐一校验无差异。
- 旧报告 `D:/.review-commit-prep/Yia_Engineering_V2_Final_Acceptance.md`（SHA-256 `f8e1ba17c6d9c3ea2cd0cad4ec7a9329fc3492d463a2b249c1ec5267855dca57`）记载的是 PR #7 之前的 `MERGED_MAIN_CI_FAILED` 状态，已被最终修复报告与最终 PR/main 九项 CI 取代；它仅保留为历史证据，不作为最终验收依据。
- 最终修复证据保存在仓库内被忽略的 `D:/develop/yia-blog/.review-commit-prep/windows-native-state-race-final/`；批准前的冻结草案和修订证据保存在仓库外 `D:/.review-commit-prep/`。本机证据未作为发布文件提交；所有者批准的四份最终冻结文件及批准记录随独立治理 PR 入库，不改变上述修复证据与原始发布基线。

## 6. 冻结边界与修订

### 统一变更分类（本轮批准的定向修正口径）

A 类：必要缺陷和安全修复

- 安全漏洞
- 数据完整性问题
- 严重功能缺陷
- 发布门禁阻断
- 工程基础设施失效

允许走独立紧急修复流程，但必须保留审批、测试和 PR 证据。

B 类：重大工程变更

- 架构调整
- 公共接口变化
- 核心依赖调整
- 跨模块重构
- 发布体系和工程基础设施的重大变化

必须先提交设计方案、影响分析和迁移方案，获得用户明确批准后实施。

C 类：一般功能和优化

- 新功能
- 性能优化
- 用户体验改进
- 非必要重构
- 一般技术改进

纳入后续版本规划，不得借此扩大 V2.0 范围。

冻结生效后：

- 1,471 个文件清单用于原始交付追溯，不等于禁止整个项目后续发展。对 V2.0 冻结工程交付范围的变更按统一 A/B/C 定义及既有审批处理；Memory V2 独立产品研发不自动构成冻结违规，修改冻结工程基础设施时按 B 类审批。
- A 类包括必要缺陷、安全修复、发布门禁阻断及工程基础设施失效恢复；B 类为重大工程变更，须设计方案、影响分析和迁移方案及用户明确批准；C 类为一般功能和优化。任何修订保留原始 `e34f24f` 发布记录。
- C 类一般功能和优化进入后续版本规划，不扩大 V2.0 范围；既有敏感路径批准要求保留。Memory V2 的独立产品路线不自动被归为冻结违规或 C/V2.1。
- A/B 的所有者事前批准须先经独立登记 PR 镜像到 main，后续实现 PR 仅消费基线中已有的批准；简短留言不免除登记。仅新增批准记录的登记 PR 单独校验记录，不授予同一 PR 实现权限，详见变更控制。
- 任何执行者都不得通过修改冻结文件、清单或审批记录来追溯“合法化”范围扩大；冻结记录只能记录已批准的事实，不能替代所有者批准。
- 把四份冻结文件引入仓库本身，是发布基线之后的治理变更，须所有者明确批准、走正常 PR 与九项 CI；它不会改变 `e34f24f` 仍是 V2.0 发布基线的事实。合并后 main HEAD 会前进，因此后续检查必须区分“发布基线”与“当前 main HEAD”。

### 统一后续路线与 Memory V2 边界

Engineering V2.0 冻结的是当前工程交付基线，不是冻结整个 Yia 项目的后续发展。

Phase -1：
完成博客收尾、架构审计、安全护栏和代码定版。各项完成状态以相应验收为准，本文件不把路线安排当作已完成证明。

Memory V2：
作为优先研发阶段，建设：

- 个人知识档案库
- 持续任务记忆
- 记忆检索
- 记忆更新
- 记忆生命周期管理

后续 RAG、模型接入、专家视角和 Agent 能力按路线图推进。

Memory V2 属于独立产品研发阶段，不应自动视为 V2.0 冻结违规，也不自动将整个阶段划为 B 类或 C 类/V2.1。
如果实施过程中必须修改被冻结的工程基础设施，则按 B 类重大工程变更审批。
不得因为 V2.0 冻结而阻止 Memory V2 正常研发。

本轮只修正冻结文档，不启动 Memory V2 研发，不修改 M 系列工作树；后续研发按路线图和用户具体任务推进。

## 7. AI Agent 约束

- 在未获得明确授权时，对仓库与本冻结记录保持只读；不得自动开始修复、扩大范围、修改 Workflow/Ruleset 或执行生产操作。
- 不得自行决定 A/B/C 之外的“灰区”变更；分类不明确时停下请求所有者确认，不把 B 类架构一概送入 C。
- 不得自行批准、伪造审批、代替所有者签署审批记录，不得绕过 PR、Ruleset、九项必需检查或任何门禁。
- 不得以修改范围冻结、清单、验收记录或审批记录的方式使自己的越界修改看起来合规。
- 不得触碰不属于当前任务的 worktree、M 系列或 `fix/code-standard-guards` 的 41 项未提交变更。
- 必须使用完整 Commit/Tree SHA、真实命令输出和可复核证据；不得仅凭记忆或历史报告下结论；验证失败必须保留证据并报告。
- 任何自动化或 AI 行为都不替代所有者批准；本冻结记录不授予 Agent 额外权限。

## 8. 批准、生效与后续事项

- 2027-01-01，仓库所有者 `Yia-Ovo` 明确批准本文件及配套清单、变更控制与验收记录正式冻结；批准来源、批准范围与相关决定记录在 [approvals/V2.0-FREEZE-0001.json](approvals/V2.0-FREEZE-0001.json)。
- 本文件随包含本文件的独立治理 PR 合并后生效；该治理合并只使 main HEAD 前进，不改变 `e34f24f2636f71a53cc6ac4329dccfa969e17d52` 为 V2.0 原始发布基线。
- 所有者明确：scope-guard 独立审批，**暂不授权实现**。本次批准不授权创建 Tag、修改 Workflow/Ruleset/Hooks/CODEOWNERS 或必需审批人，也不授权执行生产操作或实施 Memory V2。
- 后续 V2.1 范围、Memory V2 的具体研发任务及代码规范/格式护栏按各自路线或具体任务另行确定；Memory V2 不得因 V2.0 冻结而被阻止，实施中修改冻结工程基础设施时按 B 类审批。
