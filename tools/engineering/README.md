# 工程提效 V2.0 · 首批工具

所有命令从仓库根执行。仅使用 Python 标准库。在线查询另需可用的 GitHub CLI，上传适配器由已有登录助手加载。任何本地输出都不能替代远程必需检查或正式发布证明。

## WP01 和 WP02 · 任务与预算

默认一名执行者。只有用户明确要求并行时才拆分，预先划定互不重叠的写入路径，最终由一人核对完整差异、工作树和测试。一个模块内相互依赖的改动串行处理。发现同一工作区有并发写入时停下核对。

| 范围 | 判断方式 | 建议 Token 上限 |
| --- | --- | ---: |
| small | 定位问题、单点修改 | 4,000 |
| module | 单模块代码与回归测试 | 12,000 |
| cross | 跨模块、权限、发布或回滚 | 24,000 |

这些是可覆盖的软预算。只使用客户端已报告的用量，不推算账单。达到 80% 时优先整理摘要，达到上限时准备接力。验证失败必须保留证据，预算不能成为跳过验证的理由。

```powershell
python -B tools/engineering/assist.py plan module --used 9600 --limit 12000
```

## WP03 · 限量阅读日志

```powershell
python -B tools/engineering/assist.py log .tmp/tests.log --sample 8
```

按最多 64 KiB 一段流式扫描。仅输出信号计数、起始行号、总字节和文件 SHA-256，不回显原文。默认展示前 8 个信号，最多 30 个。超长行分段计数，跨段关键词可能漏报。排错时在本机按行查看上下文，最终以原命令退出码和原始证据为准。

## WP04 · 跟踪一次确定的 CI 运行

```powershell
python -B tools/engineering/watch_ci.py --snapshot .tmp/run.json --run $runId --sha $head --attempt 1
python -B tools/engineering/watch_ci.py --repo $ownerRepo --run $runId --sha $head --attempt 1 --interval 30 --timeout 1800
```

快照使用 `gh run view` 的 JSON 字段 `databaseId,headSha,workflowName,attempt,status,conclusion,jobs`。在线模式限定 `Yia-Ovo/yia-blog`，读取指定 run 及 attempt 对应的 jobs，逐个核对 GitHub Actions 应用、check-run ID、SHA、结论并复读运行状态。PR 检查可加 `--pr $prNumber` 指定预期编号，`--sha` 传实际受检 SHA。工具另查当前 PR 头提交，记录受检提交对应头提交还是合并预览，关联不明或头提交变化时停止。状态变化才输出，不触发工作流、重跑或改分支规则。仅接受 Release safeguards、完整提交 SHA、run ID、attempt 及全部九个名称，缺失、重复、跳过均不判绿。返回 0 表示九项通过，1 表示检查失败或身份异常，2 表示仍在等待、超时、输入或访问异常。网络、权限、限额和 CLI 缺失分别诊断。离线快照未证明远程来源和当前分支保护状态。

## WP05 和 WP06 · 部署传输

见 [部署规范](../../deploy/RELEASE_GUIDE.md#sftp-v2)。默认离线生成，未接入适配器的助手不会收到 SFTP 任务。保持既有四道门禁、备份、部署锁、原子切换和回滚。

## WP07 · 本机接力

```powershell
python -B tools/engineering/assist.py handoff cross --wp WP05 --result passed --next review --evidence .tmp/tests.log
python -B tools/engineering/assist.py resume $recordName --evidence .tmp/tests.log
```

用返回路径中的文件名作为 `$recordName`。首次写入前核验 Git 忽略规则，只在本机私有目录创建唯一 JSON。保存工作包、人工报告结果、下一步、预算、HEAD、分支和 Git 状态指纹、可选证据 SHA。接力时复核状态与证据。状态指纹描述文件名与 Git 状态，无法判断同一脏文件内容是否变化，仍须重读差异和源码。记录不保存原始日志、路径列表、凭据或私人对话。

## 离线回归

```powershell
python -B -m unittest discover -s tools/engineering -p "test_*.py"
python -B -m unittest discover -s deploy -p "test_*.py"
node --test deploy/test_release_live.mjs
```

## 可选的本机登录联调

在具备经过审阅的本机登录助手及其私有指纹配置的环境，从仓库根目录执行 `python -B tools/engineering/check_local_login.py`。使用本机套接字、临时测试密钥和合成文件，拒绝外部地址。核对错误主机密钥拒绝、登录助手 HTTP 处理、SSH 认证、探测脚本传输和 SFTP 续传。无需输入生产账户信息。没有执行目标机脚本或验证生产环境。
