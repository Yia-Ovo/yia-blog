"""后台抓取调度器：启动预热、有界并发抓取与可优雅取消的周期刷新循环。"""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Sequence

import httpx

from app.cleaner import clean_quotes
from app.fetchers.base import QuoteFetcher
from app.models import RawQuote
from app.store import QuoteStore

logger = logging.getLogger(__name__)


class QuoteScheduler:
    """管理异步抓取生命周期，确保外部网络 IO 与磁盘落盘不阻塞 HTTP 请求。"""

    def __init__(
        self,
        *,
        store: QuoteStore,
        client: httpx.AsyncClient,
        fetchers: Sequence[QuoteFetcher],
        interval_seconds: int = 43200,
        max_concurrency: int = 3,
        auto_seed: bool = True,
    ) -> None:
        self._store = store
        self._client = client
        self._fetchers = tuple(fetchers)
        self._interval_seconds = max(10, interval_seconds)
        self._max_concurrency = max(1, max_concurrency)
        self._auto_seed = auto_seed

        self._stop_event = asyncio.Event()
        self._task: asyncio.Task[None] | None = None

    @property
    def is_running(self) -> bool:
        return self._task is not None and not self._task.done()

    def start(self) -> None:
        """在当前事件循环启动后台刷新任务（非阻塞）。"""
        if self.is_running:
            return
        self._stop_event.clear()
        self._task = asyncio.create_task(self._run_loop(), name="quote-refresh-loop")

    async def stop(self) -> None:
        """通知停止并取消后台任务，等待其干净退出。"""
        self._stop_event.set()
        task = self._task
        self._task = None
        if task is None:
            return
        if not task.done():
            task.cancel()
        try:
            await task
        except asyncio.CancelledError:
            pass

    async def refresh_once(self) -> int:
        """执行一轮有界并发抓取、清洗与原子入库，返回新增语录条数。"""
        if not self._fetchers:
            return 0

        semaphore = asyncio.Semaphore(self._max_concurrency)

        async def _run_fetcher(fetcher: QuoteFetcher) -> list[RawQuote]:
            async with semaphore:
                return await fetcher.fetch(self._client)

        results = await asyncio.gather(
            *(_run_fetcher(fetcher) for fetcher in self._fetchers),
            return_exceptions=True,
        )

        collected: list[RawQuote] = []
        for fetcher, result in zip(self._fetchers, results, strict=True):
            if isinstance(result, BaseException):
                if isinstance(result, asyncio.CancelledError):
                    raise result
                logger.warning("抓取插件 %s 执行异常: %s", fetcher.name, result)
                continue
            collected.extend(result)

        if not collected:
            return 0

        cleaned = clean_quotes(collected)
        if not cleaned:
            return 0

        # 将本地文件写入放到工作线程，避免 fsync 阻塞事件循环
        added = await asyncio.to_thread(self._store.merge_quotes, cleaned)
        logger.info(
            "语录刷新完成：抓取 %d 条，清洗后 %d 条，新增 %d 条，当前池总量 %d",
            len(collected),
            len(cleaned),
            added,
            self._store.count,
        )
        return added

    async def _run_loop(self) -> None:
        try:
            await self._safe_refresh_once()
            # 仅在冷启动（无历史文件）且首轮在线抓取仍为空时启用内置种子
            if self._auto_seed and not self._store.had_data_file and self._store.count == 0:
                await asyncio.to_thread(self._store.seed_defaults_if_cold_empty)

            while not self._stop_event.is_set():
                try:
                    await asyncio.wait_for(
                        self._stop_event.wait(),
                        timeout=self._interval_seconds,
                    )
                    break
                except TimeoutError:
                    await self._safe_refresh_once()
        except asyncio.CancelledError:
            logger.debug("语录后台刷新任务已取消")
            raise

    async def _safe_refresh_once(self) -> None:
        try:
            await self.refresh_once()
        except asyncio.CancelledError:
            raise
        except Exception as exc:
            logger.exception("语录后台刷新发生未预期异常: %s", exc)
