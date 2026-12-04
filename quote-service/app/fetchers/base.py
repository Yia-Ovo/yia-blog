"""语录抓取插件抽象基类。"""

from __future__ import annotations

from abc import ABC, abstractmethod

import httpx

from app.models import RawQuote


class QuoteFetcher(ABC):
    """抓取插件统一接口；实现类须自行处理外部网络异常以保证局部容错。"""

    name: str = "base"

    @abstractmethod
    async def fetch(self, client: httpx.AsyncClient) -> list[RawQuote]:
        """使用共享 AsyncClient 抓取一批原始语录。"""
        raise NotImplementedError
