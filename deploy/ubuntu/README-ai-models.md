# 独立 AI 模型配置

在现有后端配置的 `ai` 下添加 `models`，保留原默认、Sol、CC 和 Neon 通道。配置缺失时保持原行为；新列表不会替代默认通道和管理员权限。

```yaml
ai:
  # 现有 enabled、目录、账号及其他通道配置继续保留。
  models:
    - id: deepseek
      name: DeepSeek Flash
      enabled: true
      protocol: chat_completions
      base_url: https://api.deepseek.com
      model: deepseek-flash
      api_key_env: YIA_DEEPSEEK_API_KEY
```

DeepSeek 官方接口及当前型号来源：[官方接入文档](https://api-docs.deepseek.com/)。模型名是服务商的 API ID，注册 `id` 则是本项目选择模型时使用的稳定标识。`name` 是网页显示名称。协议支持 `responses`、`chat_completions`、`gemini`、`messages`，通常对应 `/responses`、`/chat/completions`、Gemini 原生接口及 `/v1/messages`。

DeepSeek 排在现有模型的自动故障切换末尾。先尝试用户当前所选模型，再按 Sol、CC、默认通道、Neon、DeepSeek 的顺序尝试其它已启用通道，跳过已尝试、未配置或处于冷却期的通道；手动选择 DeepSeek 时优先使用它。新增通道不会改变默认模型或已有聊天的选择。

密钥只从 `api_key_env` 指定的 `YIA_*_API_KEY` 环境变量读取，扩展通道不自动借用其他通道的密钥。不得在 `models` 条目内填写明文 `api_key`。无密钥、无效协议或地址、重复或保留模型 ID 会被跳过并记录不含凭据的诊断，既有模型继续工作。新增 ID 不能覆盖 `default`、`sol`、`cc`、`gemini`，也不能使用 `neon` 或 `codex`；注册总量由现有领域上限控制。

生产博客配置由 `/etc/yia-blog/config.prod.yaml` 加载。环境变量可放在 root 管理、权限 `0600` 的 `/etc/yia-blog/model-keys.env`；通过服务配置引用：

```ini
[Service]
EnvironmentFile=/etc/yia-blog/model-keys.env
```

系统服务管理器读取环境文件并传给博客进程，后端通过 `os.Getenv` 获取密钥；密钥不发送给前端或写入聊天记录。应在服务器终端或受控本机录入页输入，不把真实值放入命令参数、日志或 Git。

首次接入需发布支持 `ai.models` 的后端。仅保存环境文件及运行 `daemon-reload` 不会改变现有运行进程；发布并重启后才会加载新配置。已有网页需要刷新模型列表，随后可选择 DeepSeek Flash；云端终端使用 `yia-chat --model deepseek`。模型切换沿用同一聊天和原文训练存档。此配置不会修改本机 `--local` 引擎。
