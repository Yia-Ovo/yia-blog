"""一言（Hitokoto）抓取插件：按文学、诗词、哲学分类低频礼貌抓取。"""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Sequence

import httpx

from app.cleaner import utc_now_iso
from app.fetchers.base import QuoteFetcher
from app.models import RawQuote

logger = logging.getLogger(__name__)

HITOKOTO_API_URL = "https://v1.hitokoto.cn/"
DEFAULT_HITOKOTO_CATEGORIES: tuple[tuple[str, str], ...] = (
    ("d", "literature"),
    ("i", "poetry"),
    ("k", "philosophy"),
)


class HitokotoFetcher(QuoteFetcher):
    """从 https://v1.hitokoto.cn/ 抓取文学(d)、诗词(i)、哲学(k)语录。"""

    name = "hitokoto"

    def __init__(
        self,
        *,
        categories: Sequence[tuple[str, str]] = DEFAULT_HITOKOTO_CATEGORIES,
        per_category: int = 2,
        request_delay_seconds: float = 0.1,
    ) -> None:
        self._categories = tuple(categories)
        self._per_category = max(1, per_category)
        self._request_delay_seconds = max(0.0, request_delay_seconds)

    async def fetch(self, client: httpx.AsyncClient) -> list[RawQuote]:
        results: list[RawQuote] = []
        total_requests = len(self._categories) * self._per_category
        request_index = 0

        for code, category in self._categories:
            for _ in range(self._per_category):
                request_index += 1
                item = await self._fetch_one(client, code, category)
                if item is not None:
                    results.append(item)
                if self._request_delay_seconds > 0 and request_index < total_requests:
                    await asyncio.sleep(self._request_delay_seconds)

        return results

    async def _fetch_one(
        self,
        client: httpx.AsyncClient,
        code: str,
        category: str,
    ) -> RawQuote | None:
        try:
            response = await client.get(HITOKOTO_API_URL, params={"c": code})
            response.raise_for_status()
            payload = response.json()
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("Hitokoto 抓取失败 (c=%s): %s", code, exc)
            return None

        if not isinstance(payload, dict):
            return None

        text = payload.get("hitokoto")
        if not isinstance(text, str) or not text.strip():
            return None

        author = payload.get("from_who")
        source = payload.get("from")
        uuid_val = payload.get("uuid")
        source_url = (
            f"https://hitokoto.cn/?uuid={uuid_val.strip()}"
            if isinstance(uuid_val, str) and uuid_val.strip()
            else "https://hitokoto.cn/"
        )

        return RawQuote(
            text=text,
            author=author if isinstance(author, str) else "",
            source=source if isinstance(source, str) and source.strip() else "一言",
            source_url=source_url,
            category=category,
            lang="zh-CN",
            fetched_at=utc_now_iso(),
        )
