# 生产每日一言服务

用于已有博客的受控升级。完整包包含 `quote-service/app/` 运行源码、`requirements.prod.txt` 与 `yia-blog-quote.service`，不含本机数据、venv、测试或凭据；原 `yia-blog.service` 模板不改动。

| 项目 | 位置 |
| --- | --- |
| 源码 | `/srv/yia-blog/current/quote-service` |
| 独立 venv | `/var/lib/yia-blog/quote-runtime/venv` |
| 持久语录池 | `/var/lib/yia-blog/quotes/quotes.json`，release 外 |
| 环境文件 | `/etc/yia-blog/quote-service.env`，root:root、0600，由 systemd 读取后注入 |
| 监听 | `127.0.0.1:8090`，不开放公网端口 |

发布前核对原服务、8090、Python 3.11+/venv、磁盘与实际内存；已有未知文件或链接先调查。备份生产配置、quote 单元及 Go drop-in、原启用状态与已有语录池，并使用部署锁。已有备份工具覆盖 `/etc/yia-blog/`；语录池须加入本次备份，不能假定旧 uploads 备份已包含它。

候选哈希核对后创建独立 venv，安装候选 `requirements.prod.txt` 并执行 `pip check`。固定的是直接依赖，传递依赖及 Linux 安装、运行需实际验收。既有 venv 不原地升级，依赖变化时另建版本化 venv，把运行路径纳入发布与回退。数据目录建议 yia-blog:yia-blog、0750；venv/源码由 root 持有且服务只读，不递归修改整个 `/var/lib/yia-blog`。

首次内部令牌在服务器生成并直接写受保护文件，不回显、不进入命令参数或 Git；已有令牌复用核对值。文件只需 `QUOTE_INTERNAL_TOKEN`、`YIA_QUOTE_INTERNAL_TOKEN` 两个变量，使用同一份内部令牌，不放入 CC/Gemini、JWT 或数据库凭据。单元要求文件存在且 token 非空。

Go 生产配置合并以下字段，保留其他配置；环境变量不会自动开启 `quote.enabled`：

```yaml
quote:
  enabled: true
  base_url: http://127.0.0.1:8090
  timeout: 2s
  cache_ttl: 10m
```

Go 使用 `YIA_QUOTE_INTERNAL_TOKEN`。在独立 Go drop-in（例如 `92-quote-provider.conf`）增加 `[Service]` 和 `EnvironmentFile=/etc/yia-blog/quote-service.env`，保留既有 Gemini drop-in。候选及内部服务健康后，由完整发布流程控制 Go 切换；配置、环境文件和单元的新指纹必须纳入本次批准计划。

`current` 已指向批准的含源码候选后，安装 quote 单元并 `daemon-reload`、启动、核验后启用随系统启动。单 worker 避免并发维护同一 JSON；仅语录目录可写。单元清除自身 HTTP/HTTPS/ALL_PROXY 变量，避免继承天气的 SOCKS 设置，保留系统代理与 TLS 校验。内存、CPU、Tasks 限制需实际资源验收，不能当作常驻内存保证。

验收：服务 active，实际仅监听回环8090；公开 `/health` 返回 ok/count>0。数量非零不等于实时采集成功，区分缓存、种子和真实来源。`/api/v1/quotes/*` 缺少或错误内部令牌须401，正确令牌仅在受控进程内使用。经Go/HTTPS核对daily稳定、random排除当前ID、ready/stale与文字来源；冷失败缓存可能保留30秒。最后复核首页、登录、AI，不发未授权消息或改密码。

失败时只恢复本轮绑定的旧release、Go配置/drop-in、quote单元与启用状态，daemon-reload后仅重启相关服务。旧release不含quote源码时，首次新增服务回退应停用；原有服务恢复旧路径。保留新增语录、AI与上传数据，不覆盖新数据；候选venv/release保留供诊断，不自动清理未知路径。
