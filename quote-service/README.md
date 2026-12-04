# quote-service

`yia-blog` 的独立 Python 每日名言抓取与查询微服务。定时从多个公开来源抓取中文文学、诗词与哲学语录，清洗去重后以原子 JSON 文件持久化，并通过 HTTP API 对外提供每日固定名言与随机名言查询。

## 环境准备

需要 Python 3.11+。在 `quote-service/` 目录执行：

```bash
# 1. 创建并激活虚拟环境（Windows PowerShell）
python -m venv .venv
.\.venv\Scripts\Activate.ps1

# Linux / macOS:
# python3 -m venv .venv
# source .venv/bin/activate

# 2. 安装依赖
pip install -r requirements.txt
```

## 启动服务

默认监听 `127.0.0.1:8090`：

```bash
uvicorn app.main:app --host 127.0.0.1 --port 8090
```

或使用模块入口（读取 `QUOTE_HOST` / `QUOTE_PORT`）：

```bash
python -m app.main
```

运行单元测试：

```bash
pytest -v
```

## 环境变量

| 变量名 | 默认值 | 说明 |
| --- | --- | --- |
| `QUOTE_HOST` | `127.0.0.1` | 绑定监听地址 |
| `QUOTE_PORT` | `8090` | 绑定监听端口 |
| `QUOTE_DATA_FILE` | `data/quotes.json` | 语录 JSON 存储路径（支持相对或绝对路径） |
| `QUOTE_REFRESH_INTERVAL_SECONDS` | `43200` | 后台定时刷新间隔（秒，默认 12 小时） |
| `QUOTE_INTERNAL_TOKEN` | `""` | 可选内部鉴权令牌；非空时 `/api/v1/quotes/*` 要求请求头 `X-Internal-Token` 匹配 |
| `QUOTE_FETCH_TIMEOUT_SECONDS` | `8.0` | 单次外部抓取请求超时（秒） |
| `QUOTE_ENABLE_LIVE_FETCH` | `true` | 是否启用启动预热与后台定时外部抓取（`true`/`false`） |

## API 接口

### 1. 健康检查（始终公开）

`GET /health`

```json
{
  "status": "ok",
  "count": 24,
  "last_updated": "2026-12-04T08:00:00Z"
}
```

### 2. 每日名言（按自然日确定性返回）

`GET /api/v1/quotes/daily?date=2026-12-04`

- `date` 可选，格式严格为 `YYYY-MM-DD`，不传默认取当天日期。
- 日期格式非法返回 `400`；语录池为空返回 `503`。

### 3. 随机名言

`GET /api/v1/quotes/random?exclude=<id>`

- `exclude` 可选，当语录池大于 1 条时尽量避开该 `id`。
- 语录池为空返回 `503`。

### QuoteItem 响应结构

```json
{
  "id": "a1b2c3d4e5f60718",
  "text": "世上本没有路，走的人多了，也便成了路。",
  "author": "鲁迅",
  "source": "故乡",
  "source_url": "https://zh.wikiquote.org/wiki/%E9%B2%81%E8%BF%85",
  "category": "literature",
  "lang": "zh-CN",
  "fetched_at": "2026-12-04T08:00:00Z"
}
```

### 内部鉴权

当 `QUOTE_INTERNAL_TOKEN` 非空时，调用 `/api/v1/quotes/*` 需携带请求头：

```text
X-Internal-Token: <your-token>
```

校验失败或缺失返回 `401`；`/health` 不受鉴权限制。

## 扩展新的抓取插件（Fetcher）

1. 在 `app/fetchers/` 下新建模块，继承 `app.fetchers.base.QuoteFetcher`：

```python
import httpx

from app.fetchers.base import QuoteFetcher
from app.models import RawQuote


class MyCustomFetcher(QuoteFetcher):
    name = "my_custom"

    async def fetch(self, client: httpx.AsyncClient) -> list[RawQuote]:
        resp = await client.get("https://example.com/quotes.json")
        resp.raise_for_status()
        # 解析为 RawQuote 列表；异常在内部捕获并返回已获取部分，避免影响其他插件
        return [
            RawQuote(
                text="示例名言内容",
                author="作者",
                source="来源作品",
                source_url="https://example.com/quotes",
                category="literature",
                lang="zh-CN",
            )
        ]
```

2. 在 `app/fetchers/__init__.py` 的 `default_fetchers()` 中注册该插件实例即可自动参与启动预热与定时刷新，清洗、URL 校验与去重由 `app/cleaner.py` 统一处理。
