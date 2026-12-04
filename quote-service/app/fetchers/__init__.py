"""抓取插件注册出口。"""

from __future__ import annotations

from app.fetchers.base import QuoteFetcher
from app.fetchers.hitokoto import HitokotoFetcher
from app.fetchers.jinrishici import JinrishiciFetcher
from app.fetchers.wikiquote import WikiquoteFetcher


def default_fetchers() -> list[QuoteFetcher]:
    """返回默认启用的全部语录抓取插件。"""
    return [
        HitokotoFetcher(),
        JinrishiciFetcher(),
        WikiquoteFetcher(),
    ]


__all__ = [
    "QuoteFetcher",
    "HitokotoFetcher",
    "JinrishiciFetcher",
    "WikiquoteFetcher",
    "default_fetchers",
]
