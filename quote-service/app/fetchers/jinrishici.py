"""今日诗词（Jinrishici）抓取插件。"""

from __future__ import annotations

import asyncio
import logging

import httpx

from app.cleaner import utc_now_iso
from app.fetchers.base import QuoteFetcher
from app.models import RawQuote

logger = logging.getLogger(__name__)

JINRISHICI_API_URL = "https://v1.jinrishici.com/all.json"


class JinrishiciFetcher(QuoteFetcher):
    """从 https://v1.jinrishici.com/all.json 抓取中文古诗词名句。"""

    name = "jinrishici"

    def __init__(
        self,
        *,
        batch_size: int = 3,
        request_delay_seconds: float = 0.1,
    ) -> None:
        self._batch_size = max(1, batch_size)
        self._request_delay_seconds = max(0.0, request_delay_seconds)

    async def fetch(self, client: httpx.AsyncClient) -> list[RawQuote]:
        results: list[RawQuote] = []
        for idx in range(self._batch_size):
            item = await self._fetch_one(client)
            if item is not None:
                results.append(item)
            if self._request_delay_seconds > 0 and idx + 1 < self._batch_size:
                await asyncio.sleep(self._request_delay_seconds)
        return results

    async def _fetch_one(self, client: httpx.AsyncClient) -> RawQuote | None:
        try:
            response = await client.get(JINRISHICI_API_URL)
            response.raise_for_status()
            payload = response.json()
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("今日诗词抓取失败: %s", exc)
            return None

        if not isinstance(payload, dict):
            return None

        content = payload.get("content")
        if not isinstance(content, str) or not content.strip():
            return None

        author = payload.get("author")
        origin = payload.get("origin")

        return RawQuote(
            text=content,
            author=author if isinstance(author, str) else "",
            source=origin if isinstance(origin, str) and origin.strip() else "今日诗词",
            source_url="https://www.jinrishici.com/",
            category="poetry",
            lang="zh-CN",
            fetched_at=utc_now_iso(),
        )
