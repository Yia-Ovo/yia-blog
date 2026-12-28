# Yia Project Link 终端入口

`yia-chat` 是 `yia-link chat` 的启动入口。已配置训练主题（`YIA_LINK_STUDY` 或 `--study`）时，它打开与手机、网页共用的云端聊天，不要求本机 daemon 在线。

```text
yia-chat --model sol
yia-chat --model cc
yia-chat --model neon
yia-chat --cloud
yia-chat --cloud --conversation <聊天编号>
yia-chat --local
```

`--model` 接受服务器注册的模型 ID，`neon` 对应 `gemini`。模型选择用于同一聊天的后续消息；每条回答显示实际回答模型。没有训练主题且未选择云端模式时，保留原本的本机 daemon 附着行为。`--local` 始终保留原工具执行、审批和 uncertain 核对流程。

云端聊天使用原有设备配对连接（`YIA_LINK_SERVER`、`YIA_LINK_TOKEN`、`YIA_LINK_STATE_DIR`），不会将设备凭据保存进聊天或输出。`--link-id` 可选择已有项目来源；自动选择优先当前工作区。普通 `--cloud` 聊天不会隐式加入训练主题。

聊天内使用 `/model` 查看选择，`/model sol` 或 `/model 1` 切换模型，`/models` 查看注册模型，`/exit` 只关闭当前窗口。终端排版固定为与网页一致的冰青语义色，明确题目行首的圈数字以易读「第 N 题」显示；原文记录保持不变。终端优先订阅同一聊天的实时正文与状态；断流时自动退回只读查询，补齐最终原文并避免重印已显示正文。手机、网页的新消息同样出现在当前窗口。

每条终端提问在联网前保存完整原文和固定请求编号。网络断开或回执丢失后，使用 `/check` 只读核对；没有确认完成前，禁止发新提问或切模型。`/retry` 仅由用户显式执行，提交原请求编号、原文和原模型，由服务端幂等核对，不创建另一个提问。不要删除待核对文件来解除门禁。

电脑关闭后，手机须使用独立可用的云端模型继续；本机 Codex/CC 的可用性不能代替云端通道验收。Codex App、VS Code、PowerShell、Git Bash 和 Windows Terminal 的终端均可运行此入口，普通聊天框输入命令名称需要另行接入项目工具。
