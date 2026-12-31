# Yia Engineering V2.0 冻结验收记录

> **状态：APPROVED — EFFECTIVE（所有者已批准；自包含本记录的独立治理 PR 合并起生效）**
>
> 所有者：`Yia-Ovo`｜批准日期：2027-01-01｜批准记录：[approvals/V2.0-FREEZE-0001.json](approvals/V2.0-FREEZE-0001.json)
>
> 本记录为所有者批准的冻结验收记录。所有者同时明确：scope-guard 独立审批，暂不授权实现。本批准不授权创建 Tag、修改 Workflow/Ruleset/Hooks/CODEOWNERS 或必需审批人，也不授权执行生产操作；相关事项仍须另行申请授权。Memory V2 作为独立产品阶段按路线图推进，不因本冻结被阻止。
>
> 原草案日期：2026-12-31；批准并定稿：2027-01-01｜原审计完成：2026-12-31（GitHub API 只读快照时间 `2026-12-31T14:12:28Z`；本机审计索引时间 `2026-12-31T14:12:07Z`）

## 1. 验收结论

只读核验结果如下：

- 最终稳定基线为 `main` 的 `e34f24f2636f71a53cc6ac4329dccfa969e17d52`，Tree 为 `d54e2f849f28bcd1936030ec776d97aed288eb9c`；审计期间 GitHub `main` 未超出该基线。
- PR #6 已 Squash 合并为 `d68345a176d5e44a3c13afdf1de15697491f7cfe`（26 个改动文件）；PR #7 已合并为上述最终基线（2 个改动文件）；V2.0 合计 28 个改动文件。
- PR #7 的九项必需检查与合并后 main 的九项必需检查均在同一工作流第 1 次尝试中 `completed/success`。
- 最终 Windows native 合同：PR #7 与 main 均为 244 项测试、0 failure、0 error、0 skip、0 unexpected skip，安装器 5/5 通过。
- V2.0 发布清单覆盖基线全部 **1,471** 个公开受跟踪文件（24,070,044 字节），全部条目已计算 SHA-256；改动文件 28 个（新增 17、修改 11）。
- 最终修复证据包 `SHA256SUMS` 的 22 个文件已逐一复核，无缺失、无差异；首版修复证据包 63 个文件亦已复核无差异。
- 审计期间未修改公开源码、现有 Workflow、Ruleset 或其他工作树；未提交、未推送、未创建 PR/Tag、未重跑 CI、未执行生产操作。

本结论已由所有者于 2027-01-01 批准；四份冻结文件及批准记录随独立治理 PR 合并且九项必需 CI 全部成功后生效，最终 manifest SHA-256 见第 5 节与批准记录。scope-guard 仍未实现、未启用，本次批准明确未授权实现。

## 2. 原审计时点的最终稳定基线与工作区状态

| 项目 | 核实结果 |
| --- | --- |
| GitHub `refs/heads/main` | `e34f24f2636f71a53cc6ac4329dccfa969e17d52` |
| 本地 `origin/main` | `e34f24f2636f71a53cc6ac4329dccfa969e17d52` |
| 发布基线 Commit（完整） | `e34f24f2636f71a53cc6ac4329dccfa969e17d52` |
| Commit Tree（完整） | `d54e2f849f28bcd1936030ec776d97aed288eb9c` |
| 父提交 | `d68345a176d5e44a3c13afdf1de15697491f7cfe`（仅一个父提交） |
| 提交时间 | `2026-12-31T13:21:16Z`（北京时间 `2026-12-31T21:21:16+08:00`） |
| 提交主题 | `fix(ci): make Windows native state publication reliable (#7)` |
| 公开文件数 / 总字节 | 1,471 / 24,070,044 |
| 文件模式 | `100644` × 1,470；`100755` × 1（`.githooks/pre-commit`） |
| 子模块 / 符号链接 | 0 / 0 |
| 前一基线 | `83688884b404f79a6d6c49dd507b25d85ce9c060`，Tree `72e91b6b8b73c935ea2d58e5f521f20f3a79c475` |

核验方式：GitHub REST API 只读回读（main 引用与提交）、`git ls-remote origin refs/heads/main`、本地 Git 对象与 Tree 计算；审计脚本对 Tree 中全部 1,471 个 blob 计算了字节数与 SHA-256。

工作区与其它工作树：

- 主检出位于分支 `fix/windows-native-state-race`，HEAD `d353098824c19b21a43421509391737ccca57649`，工作区干净；其 Tree `d54e2f849f28bcd1936030ec776d97aed288eb9c` 与发布基线相同。
- 本地 `main` 分支引用仍停在 `83688884b404f79a6d6c49dd507b25d85ce9c060`（落后基线 2 个提交）。本次只读审计未更新、未切换该引用；冻结使用 `origin/main` 与 GitHub 实际引用，不使用过期本地引用。
- 另一工作树 `D:/develop/yia-blog-guardrails`：分支 `fix/code-standard-guards`，HEAD `32c7d52da6881a9c948a2a88834bd4f062a3fa65`，`git status --porcelain` 为 **41** 项未提交变更；审计仅记录快照，未修改该工作树。审计时状态清单 SHA-256 为 `7ebf1d15133a8ef7c1b7fa0eade465809cf7739583335cc16a0057c85c020b5f`。
- `git worktree list` 仅列主仓库与上述护栏工作树；未对 M 系列、护栏工作树或其他任务执行写操作。

GitHub Ruleset（审计时只读快照；未修改）：

- Ruleset：`main PR and verified CI safeguards`（ID `30882181`），目标 `branch`，`active`。
- 规则：禁止删除、禁止强推、要求 PR、严格要求最新基线、九项必需状态检查（来源 `integration_id=15368`）、要求解决必需讨论；允许合并方式 `merge` / `squash` / `rebase`。
- PR 参数：`required_approving_review_count = 0`、`require_code_owner_review = false`、`required_reviewers = []`；当前仓库没有 `CODEOWNERS`。这是本记录与变更控制的重要信任边界，详见第 7 节。

## 3. PR #6 与 PR #7 合并记录

以下字段来自 GitHub REST API 只读回读，并与合并证据快照核对：

| 项目 | PR #6 | PR #7 |
| --- | --- | --- |
| URL | https://github.com/Yia-Ovo/yia-blog/pull/6 | https://github.com/Yia-Ovo/yia-blog/pull/7 |
| 标题 | `feat(engineering): strengthen CI evidence and reviewed delivery recovery` | `fix(ci): make Windows native state publication reliable` |
| Base SHA | `83688884b404f79a6d6c49dd507b25d85ce9c060` | `d68345a176d5e44a3c13afdf1de15697491f7cfe` |
| Head 分支 / SHA | `feat/engineering-efficiency-v2` / `cef44748caea046549b393b31fd3df4dbfd8fa7d` | `fix/windows-native-state-race` / `d353098824c19b21a43421509391737ccca57649` |
| 状态 / merged | `closed` / `true` | `closed` / `true` |
| 合并提交（merge commit） | `d68345a176d5e44a3c13afdf1de15697491f7cfe` | `e34f24f2636f71a53cc6ac4329dccfa969e17d52` |
| 合并时间（UTC） | `2026-12-31T11:41:22Z` | `2026-12-31T13:21:16Z` |
| 合并提交 Tree | `d932eb9a86f7560a7e4c56abfafa4d11fcf70814` | `d54e2f849f28bcd1936030ec776d97aed288eb9c` |
| 相对 base 改动文件数 | 26 | 2 |
| 合并者 | `Yia-Ovo` | `Yia-Ovo` |

- PR #6 的合并后核验记录（`D:/.review-commit-prep/v2-merge-20261231-1937/merge-post-state.json`，SHA-256 `4b61baf9beb058aae4d7dae3b4653339f5fe2c1d9559b951fc13db3a538de64d`；`postmerge-verification.json`，SHA-256 `c170c6df17abf90e8839656b7c6375de0a5c69d7fbde390e1dc8e003ea8bb561`）确认 PR head Tree、合并 Tree、26 个文件路径集与全部 SHA-256 一致。
- PR #7 的合并与源文件核验记录为 `windows-native-state-race-final/pr-merged.json`（SHA-256 `85f7fa26a54e359dbc85c9e03350c65353ae56391ad6e2b596d1dd87a1e8094a`）与 `main-source-verification.json`（SHA-256 `814642c373743bcd1b0ff9f5c9273a9a41da506ab84fcb9009a5063cf7b30e3a`），后者记录两个源码文件在主/本地 SHA-256 一致且工作树干净。

## 4. 最终九项 CI 回执与 native 合同

### 4.1 最终工作流运行

| 项目 | PR #7 运行 | 合并后 main 运行 |
| --- | --- | --- |
| Workflow | `Release safeguards` | `Release safeguards` |
| Run ID / Attempt | [52971404031](https://github.com/Yia-Ovo/yia-blog/actions/runs/52971404031) / 1 | [52972126154](https://github.com/Yia-Ovo/yia-blog/actions/runs/52972126154) / 1 |
| 事件 | `pull_request` | `push` |
| head SHA | `d353098824c19b21a43421509391737ccca57649` | `e34f24f2636f71a53cc6ac4329dccfa969e17d52` |
| 状态 / 结论 | `completed` / `success` | `completed` / `success` |
| 时间（UTC，created → updated） | `13:16:13Z` → `13:19:39Z` | `13:21:19Z` → `13:24:34Z` |
| Jobs | 9 个，全部 `completed/success` | 9 个，全部 `completed/success` |

九项必需检查两次运行均成功：

| # | Required Check（与 Ruleset 名称一致） | PR #7 Job ID | main Job ID | 两次结论 |
| ---: | --- | ---: | ---: | --- |
| 1 | Release contract (ubuntu-latest) | 164008022156 | 164010421366 | success |
| 2 | Release contract (windows-latest) | 164008022116 | 164010421256 | success |
| 3 | Frontend build | 164008022246 | 164010421325 | success |
| 4 | Backend test and build | 164008022004 | 164010420902 | success |
| 5 | Repository structure guard and codex-sync tests | 164008022086 | 164010421364 | success |
| 6 | Project-link CLI test and build | 164008021983 | 164010421383 | success |
| 7 | Windows native IPC and launcher contracts | 164008021700 | 164010421495 | success |
| 8 | Quote service isolated tests | 164008022001 | 164010421267 | success |
| 9 | Nginx isolated rate-limit integration | 164008022312 | 164010421360 | success |

运行与 job 回读来源：GitHub Actions API `/actions/runs/{id}` 与 `/actions/runs/{id}/attempts/1/jobs`，以及冻结证据包中的 `pr-ci-final.json`（SHA-256 `54f96bf6d4d99670def943edbfebf001b83539a1a9e39fed4765be89e1c24942`）与 `main-ci-final.json`（SHA-256 `3a9e6d7dfd4a611c8ab5807097e4920aa09bfc959b86c038f782d4c6c066edf5`）。

### 4.2 CI 历史与最终结论的区别

| 时间（UTC） | 事件 | 结果 |
| --- | --- | --- |
| `10:29:15Z`–`10:32:42Z` | PR #6 的 `pull_request` Run `52948233462`（head `cef4474`） | 九项全部成功 |
| `11:41:22Z` | PR #6 Squash 合并为 `d68345a` | 合并完成 |
| `11:41:25Z`–`11:44:02Z` | PR #6 合并后 main 的 `push` Run `52958197204`（head `d68345a`） | 8/9 成功；`Windows native IPC and launcher contracts` 失败 |
| `13:16:13Z`–`13:19:39Z` | PR #7 的 `pull_request` Run `52971404031`（head `d353098`） | 九项全部成功 |
| `13:21:16Z` | PR #7 合并为 `e34f24f` | 合并完成 |
| `13:21:19Z`–`13:24:34Z` | 合并后 main 的 `push` Run `52972126154`（head `e34f24f`） | 九项全部成功（最终状态） |

- 失败根因、调查报告、修复与验证证据见 `windows-native-state-race-final/Final_Fix_Report.md`（SHA-256 `b5e79650eaae8c391a23246909d1d1ec019947d1e88f5b5227e305334ecbb8b4`）与历史报告 `Yia_Engineering_V2_Windows_CI_Incident.md`（SHA-256 `90b18c6bd26adf69b873f240bcdf8a76bce3412045cc27f98b6993d8a8b41360`）。
- **旧报告 `D:/.review-commit-prep/Yia_Engineering_V2_Final_Acceptance.md` 记载 `MERGED_MAIN_CI_FAILED`，它是 PR #7 之前的历史验收报告，已被本节最终状态取代。** 该文件 SHA-256 为 `f8e1ba17c6d9c3ea2cd0cad4ec7a9329fc3492d463a2b249c1ec5267855dca57`；保留原始记录但不得作为最终验收依据。

### 4.3 Windows native 合同与最终修复验证

最终冻结证据包（`.review-commit-prep/windows-native-state-race-final/`）中：

| 证据 | PR #7 | main |
| --- | --- | --- |
| `*-native-contract/results.json` SHA-256 | `4b6022bca8055ab93c2c4f86459caa2ce29c5b675e1cc969b392cf2e260c10f1` | `1860cfec715b8b9a92ba9dc81b6d0728352a265c01387cc3579db84c7518106f` |
| tests / failures / errors | 244 / 0 / 0 | 244 / 0 / 0 |
| skipped / unexpected_skips | 0 / 0 | 0 / 0 |
| passed / attempts | `true` / 1 | `true` / 1 |
| installer_exit / installer_checks | 0 / 5 | 0 / 5 |
| `tests.log` SHA-256 | `7a5699a30aab30a41ac12a05863e935a0cec7c5cb3beb5eea659ec8a73e3e36b` | `2aa7c59cc90b6db63522f059141c52001591ebf19589082ad9e5c345e8dd4c81` |
| `installer.log` SHA-256 | `923738db7541cbb49c80d7b355a24e5e8090c9661bcc2533154d2edd8b3902d7` | 同左 |
| `launcher-build.log` SHA-256 | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` | 同左 |

- 最终修复报告 `Final_Fix_Report.md`：SHA-256 `b5e79650eaae8c391a23246909d1d1ec019947d1e88f5b5227e305334ecbb8b4`。
- 最终证据清单 `SHA256SUMS`：SHA-256 `bb245fcec1ca92de98f7d506be674b8d4f4d4f9c3befd95cf42cb7e8d271ad0f`；声明 22 条，实际 22 个文件（不含清单自身），无缺失、无差异。
- 修复后定向测试 `targeted-11-tests.log`：11 项通过，SHA-256 `602f95d63a8042ee006b8fbeaf9c7a3079e8b1cf6b2e7d7e9ec03885f9c5a3dd`。
- 两个修改文件的最终 SHA-256：`blog-server/tools/codex-sync/stdio_native.py` 为 `af88e5e7955e7f0b05e8f4327b37a443798b0e8308c62667b12a01ceb942c9f4`；`blog-server/tools/codex-sync/test_desktop_proxy_integration.py` 为 `10899e74025006959d39511f23b840b2af16ad6ce2cbe8fcb44110d7b74e3674`；`main-source-verification.json` 确认 main 与本地一致。
- 首版修复证据清单 `Yia_Engineering_V2_Windows_CI_Fix_evidence/SHA256SUMS`：SHA-256 `46f2f6c7fb23dd65a7e10a1f62077c153e15db4bee0fa9a26914a9b18d24fd7e`；63 个文件已逐一复核无差异。首版报告 `Yia_Engineering_V2_Windows_CI_Fix_Report.md` 保留，SHA-256 `c7c3bfe6e5e5942e4e966ba7a57c8ce2fa257f514cb00fce53fbbed32f55c331`。

## 5. V2.0 范围与发布清单

- 改动文件 28 个：新增 17，修改 11；按 PR：PR #6 为 26 个，PR #7 为 2 个。
- 分组：工程提效与规范 7 个；CI 接入 1 个；受控交付自动化 18 个；Windows native 夹具修复 2 个。完整列表见 [范围冻结](ENGINEERING_V2_SCOPE_FREEZE.md) 3.5 节与 [发布清单](ENGINEERING_V2_RELEASE_MANIFEST.json) 的 `v2_changes`。
- 公开文件清单：1,471 个文件，24,070,044 字节，模式 1,470×`100644` + 1×`100755`，无子模块/符号链接。每个文件均给出 Git blob、模式、字节数与 SHA-256；哈希按发布基线 Commit 的 Git blob 原始字节计算（非工作区换行字节）。
- 最终清单 `ENGINEERING_V2_RELEASE_MANIFEST.json`：408,569 字节，SHA-256 `88fdde604e957d0df1f1da8afc34e902b9da46e2f3aaf4a873535ee3ed99f0a9`；`files` 1,471 条，`v2_changes` 28 条。清单自身不能内嵌自身哈希；最终值同时记录在 [批准记录](approvals/V2.0-FREEZE-0001.json) 与外部交付清单中。
- 清单与范围冻结将下列内容明确排除：M 系列、`fix/code-standard-guards` 的 41 项未提交变更、V2.1 新功能、生产操作、Tag/Ruleset/Workflow 改动，以及冻结记录自身与 scope-guard 实现。V2.0 交付期间没有生产部署、CDN 上传、生产 SSH、数据库迁移或业务前端改动。

## 6. 验收与证据 SHA-256 汇总

关键证据（除特别说明外，均保存在本机被 Git 忽略的 `.review-commit-prep/` 或 `D:/.review-commit-prep/` 评审区，不随公开提交）：

| 证据 | SHA-256 |
| --- | --- |
| 最终修复报告 `windows-native-state-race-final/Final_Fix_Report.md` | `b5e79650eaae8c391a23246909d1d1ec019947d1e88f5b5227e305334ecbb8b4` |
| 最终证据清单 `windows-native-state-race-final/SHA256SUMS` | `bb245fcec1ca92de98f7d506be674b8d4f4d4f9c3befd95cf42cb7e8d271ad0f` |
| `pr-merged.json` | `85f7fa26a54e359dbc85c9e03350c65353ae56391ad6e2b596d1dd87a1e8094a` |
| `pr-ci-final.json` | `54f96bf6d4d99670def943edbfebf001b83539a1a9e39fed4765be89e1c24942` |
| `main-ci-final.json`（最终） | `3a9e6d7dfd4a611c8ab5807097e4920aa09bfc959b86c038f782d4c6c066edf5` |
| `main-source-verification.json` | `814642c373743bcd1b0ff9f5c9273a9a41da506ab84fcb9009a5063cf7b30e3a` |
| `targeted-11-tests.log` | `602f95d63a8042ee006b8fbeaf9c7a3079e8b1cf6b2e7d7e9ec03885f9c5a3dd` |
| `pr-native-contract/results.json` | `4b6022bca8055ab93c2c4f86459caa2ce29c5b675e1cc969b392cf2e260c10f1` |
| `main-native-contract/results.json` | `1860cfec715b8b9a92ba9dc81b6d0728352a265c01387cc3579db84c7518106f` |
| `main-rules-premerge.json` / `main-rules-postmerge.json` | `b724eca6a7b6a9b3f3065f50bcd7ede350a4ae008dd6fdc09a89eff5f0800995`（两文件相同） |
| PR #6 远程验收 `remote-verification.json` | `733cd9007feea8aea208bf01b0ffad18a0d1ed17b1714c0a8acd62d8808a9382` |
| PR #6 合并记录 `merge-post-state.json` | `4b61baf9beb058aae4d7dae3b4653339f5fe2c1d9559b951fc13db3a538de64d` |
| PR #6 合并树/文件核对 `postmerge-verification.json` | `c170c6df17abf90e8839656b7c6375de0a5c69d7fbde390e1dc8e003ea8bb561` |
| PR #6 合并后失败 main 原始记录 `v2-merge-20261231-1937/main-ci-final.json` | `2926ef79bfc317ff782a74b6e03fe0759da19864ca2ee484d9e95ce163abcffd` |
| Windows CI 事故报告 | `90b18c6bd26adf69b873f240bcdf8a76bce3412045cc27f98b6993d8a8b41360` |
| 首版修复报告 | `c7c3bfe6e5e5942e4e966ba7a57c8ce2fa257f514cb00fce53fbbed32f55c331` |
| 首版修复证据清单（63 项） | `46f2f6c7fb23dd65a7e10a1f62077c153e15db4bee0fa9a26914a9b18d24fd7e` |
| 历史 `Yia_Engineering_V2_Final_Acceptance.md`（已被取代） | `f8e1ba17c6d9c3ea2cd0cad4ec7a9329fc3492d463a2b249c1ec5267855dca57` |
| 历史 `Yia_Engineering_V2_Remote_CI_Acceptance.md`（PR #6 阶段） | `4c54d621e1e7f4eecbc7955af34fbdc0af561f95de86a64020a109baedd53ec4` |

补充说明：

- 第 1 节与本节所引用的历史报告（如 PR #6 验收、事故调查、首版修复报告、旧最终验收）均为历史阶段证据，保留原样，不代表最终状态；最终状态以 PR #7 与合并后 main 的九项 CI、最终修复报告和最终证据包为准。
- 首版只读审计索引和 `github-live-verification.json` 快照原样保留；本次经用户授权修正仓库外草案及审计脚本。前轮 API 核验保留在同目录 `final-audit-check.json`；本轮实际强校验输出由 `D:/.review-commit-prep/Yia_Engineering_V2_Freeze_Correction_Report.md` 指明；其校验固定 attempt 1、九项名称、job/run/SHA 和 GitHub Actions 应用 ID 15368，新增离线反例测试 20 项通过。全部当前交付物哈希见外部 `DRAFT_SHA256SUMS`。旧草案与旧 30/30 记录已另行备份。
- 证据“存在且哈希匹配”验证的是本机快照；GitHub Actions 远端 artifact 有保留期限（当前 Workflow 为 7 天）。长期追溯依赖本机归档或另行批准的证据保管方式。

## 7. 已知限制与待核实事项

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

### 7.1 已知限制

- **已批准并定稿**：所有者于 2027-01-01 明确批准本记录及三份配套冻结文件；最终 manifest SHA-256 见第 5 节及批准记录。四份文件随独立治理 PR 合并后生效；scope-guard 未实现、未启用，本次批准明确未授权实现。
- **批准时点强校验为 30/31**：唯一失败项为 `main_repo_worktree_clean`，原因是不属于本冻结范围的未跟踪本地目录；其余 30 项通过。该结果完整保留在修正报告与失败审计记录中；所有者批准不将其改写为全部通过或“工作区干净”。
- **本轮统一定义**：以本节统一分类原文为准，A 覆盖必要安全、数据完整性、严重缺陷、发布门禁和工程基础设施恢复；B 为重大工程变更，先提交设计、影响分析和迁移方案并获用户明确批准；C 为一般功能和优化。原审批/测试/PR 证据与登记结构保留，不增设机制。
- **Memory V2 通路**：按本节 Phase -1 → 优先 Memory V2 → 后续 RAG/模型/专家视角/Agent 路线推进。Memory V2 是独立产品阶段，不自动归为冻结违规；只有修改冻结工程基础设施的部分按 B 类批准。本轮不实施研发，M 系列保持不动。
- **已合并 PR 的复核限制**：GitHub Actions run 的 `pull_requests` 列表在合并后可能为空，现有 `tools/engineering/watch_ci.py` 会返回 `invalid_response`。这不代表 CI 失败。本次仓库外审计通过显式 PR #7 的 head/分支/合并 SHA、指定 run/attempt、九项 jobs 与 Checks 应用来源交叉核验；本轮细节以最终修正报告指向的实际审计输出为准，旧 `final-audit-check.json` 保留为历史。未修改原工具，不放宽其未知关联时拒绝的行为。
- **审批强制力的边界**：审计时 Ruleset 要求九项必需检查、PR、最新基线与讨论解决，但 `required_approving_review_count = 0`、无 CODEOWNERS/必需审批人。Git 内的审批记录可被有写权限者修改，不能作为密码学证明；真正的强制力仍需依赖 GitHub 权限、所有者行为，或未来另行批准的 CODEOWNERS/必需审批人变更（本次未做）。
- **本地引用与检出状态**：本地 `main` 引用落后两个提交，当前检出分支不是 `main`；任何核验应以 GitHub 实际 `main` 与完整 SHA 为准。冻结文件随本次独立治理 PR 入库后，main HEAD 会前进，原始发布基线仍为 `e34f24f`。
- **未在本轮重跑 CI**：本次为只读审计，没有触发、重跑或写入任何 CI；所有 CI 结论来自已完成的 GitHub 最终运行及归档回执。若需新的运行，须另行获得明确授权。
- **本机测试差异**：本机 Windows 环境可能因权限跳过 symlink 测试；最终 PR #7 与 main 的 native 合同结果为 0 skip，验收以 CI 结果为准，不得把本机跳过误报为最终 CI 状态。
- **历史文档冲突**：旧最终验收报告仍记录合并后 CI 失败，且 PR #6 合并后确实出现过该失败；本记录不删除旧文件，而是标记其为历史/已取代，并要求以最终修复报告和最终九项 CI 为准。
- **证据与冻结记录分离**：`Final_Fix_Report.md`、`SHA256SUMS`、CI JSON 等在当前仓库中被忽略，不属于公开受跟踪文件，也不进入 1,471 文件发布清单；远端 artifact 有保留期限。冻结记录已由所有者批准随独立治理 PR 入库，本机证据仍由本机归档保留。
- **范围边界**：M 系列、代码规范护栏候选与未来 V2.1 内容不属于 V2.0；本次未修改它们，也未对其状态做超出只读观察的认证。

### 7.2 批准后的生效记录与仍待独立决定事项

- 所有者已于 2027-01-01 明确批准本记录及三份配套冻结文件（合计四份）；批准事实、批准来源与批准时草案 SHA-256 见 [批准记录](approvals/V2.0-FREEZE-0001.json)。
- 本文件已在所有者批准后定稿；治理 PR 编号、合并 Commit、合并后 main 的九项 CI Run/Attempt 属于合并时产生的 GitHub 记录，由 GitHub 与最终交付清单绑定；定稿提交时这些事实尚未发生，本文件不预填。
- 本次批准时强校验为 30/31（唯一失败项 `main_repo_worktree_clean`，详见 7.1）；所有者批准不改变该历史结果。
- scope-guard 独立审批，暂不授权实现；其实现、启用与接入现有 repo-guard 任务仍须另行明确批准。
- 创建 Tag、引入 CODEOWNERS/必需审批人、调整 Ruleset/Workflow/Hooks 均未获授权，须所有者另行明确决定。
- 后续 V2.1 与 Memory V2 产品研发按路线图和具体任务推进；修改冻结工程基础设施时按 B 类审批；本轮不触碰 M 系列与护栏工作树。

## 8. 批准签署与生效

本记录已由所有者于 2027-01-01 批准，随包含本记录的独立治理 PR 合并且九项必需检查成功后生效。合并与 CI 的运行事实由 GitHub 记录及最终交付绑定；本文件不在合并前预填尚未发生的事实。原始发布基线始终为 `e34f24f2636f71a53cc6ac4329dccfa969e17d52`。

| 项目 | 最终值 |
| --- | --- |
| 当前状态 | **APPROVED — EFFECTIVE（自包含本记录的独立治理 PR 合并起生效）** |
| 所有者（GitHub 登录名） | `Yia-Ovo` |
| 批准决定 | **批准**（Yia Engineering V2.0 按当前定向修正后的冻结草案正式冻结） |
| 批准条件/限制 | scope-guard 独立审批，暂不授权实现；不授权创建 Tag、修改 Workflow/Ruleset/Hooks/CODEOWNERS 或必需审批人、执行生产操作 |
| 批准日期与来源 | 2027-01-01；所有者在本仓库正式冻结交付会话中的明确指令（非 GitHub review、非密码学签名，详见批准记录） |
| 批准记录 | [approvals/V2.0-FREEZE-0001.json](approvals/V2.0-FREEZE-0001.json) |
| 批准时的核心校验结果 | **30/31**；唯一失败 `main_repo_worktree_clean`（未跟踪本地目录，不属于发布基线；不写成全部通过） |
| 冻结文件合并 PR | 本独立治理 PR；PR 编号与合并提交由 GitHub 实际记录绑定，不在定稿内容中预填未发生事实 |
| 合并 Commit（完整 SHA） | 由 GitHub 合并记录提供；不改变原始发布基线 `e34f24f2636f71a53cc6ac4329dccfa969e17d52` |
| 合并后 main 九项 CI Run/Attempt | 由 GitHub Actions 在合并提交上的 push 运行记录提供；本记录不在合并前预填 |
| 清单最终 SHA-256 | `88fdde604e957d0df1f1da8afc34e902b9da46e2f3aaf4a873535ee3ed99f0a9` |

本记录为所有者批准的最终版本；后续任何修改须按变更控制取得所有者批准，不得由执行者自行变更。
