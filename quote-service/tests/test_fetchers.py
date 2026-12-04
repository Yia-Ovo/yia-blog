"""抓取插件（Hitokoto / Jinrishici / Wikiquote）与调度器单元测试（全 Mock 传输）。"""

from __future__ import annotations

import asyncio
import json
from pathlib import Path

import httpx

from app.cleaner import clean_quotes
from app.fetchers.hitokoto import HitokotoFetcher
from app.fetchers.jinrishici import JinrishiciFetcher
from app.fetchers.wikiquote import WikiquoteFetcher
from app.scheduler import QuoteScheduler
from app.store import QuoteStore


def test_hitokoto_fetcher_success_and_partial_error() -> None:
    def handler(request: httpx.Request) -> httpx.Response:
        code = request.url.params.get("c")
        if code == "d":
            return httpx.Response(
                200,
                json={
                    "uuid": "abc-123",
                    "hitokoto": "凡是过去，皆为序章。",
                    "from": "暴风雨",
                    "from_who": "莎士比亚",
                },
            )
        if code == "i":
            return httpx.Response(500, text="upstream error")
        if code == "k":
            return httpx.Response(
                200,
                json={
                    "uuid": "def-456",
                    "hitokoto": "未经审视的人生不值得过。",
                    "from": "申辩篇",
                    "from_who": "苏格拉底",
                },
            )
        return httpx.Response(404)

    async def _run():
        transport = httpx.MockTransport(handler)
        async with httpx.AsyncClient(transport=transport) as client:
            fetcher = HitokotoFetcher(per_category=1, request_delay_seconds=0.0)
            return await fetcher.fetch(client)

    raw_quotes = asyncio.run(_run())
    cleaned = clean_quotes(raw_quotes)
    assert len(cleaned) == 2
    assert cleaned[0].category == "literature"
    assert cleaned[0].source_url == "https://hitokoto.cn/?uuid=abc-123"
    assert cleaned[1].category == "philosophy"
    assert cleaned[1].author == "苏格拉底"


def test_jinrishici_fetcher_success_and_error() -> None:
    calls = {"n": 0}

    def handler(request: httpx.Request) -> httpx.Response:
        calls["n"] += 1
        if calls["n"] == 1:
            return httpx.Response(
                200,
                json={
                    "content": "海内存知己，天涯若比邻。",
                    "origin": "送杜少府之任蜀州",
                    "author": "王勃",
                },
            )
        return httpx.Response(503, text="busy")

    async def _run():
        transport = httpx.MockTransport(handler)
        async with httpx.AsyncClient(transport=transport) as client:
            fetcher = JinrishiciFetcher(batch_size=2, request_delay_seconds=0.0)
            return await fetcher.fetch(client)

    raw_quotes = asyncio.run(_run())
    cleaned = clean_quotes(raw_quotes)
    assert len(cleaned) == 1
    assert cleaned[0].text == "海内存知己，天涯若比邻。"
    assert cleaned[0].author == "王勃"
    assert cleaned[0].source == "送杜少府之任蜀州"
    assert cleaned[0].category == "poetry"
    assert cleaned[0].source_url == "https://www.jinrishici.com/"


def test_wikiquote_fetcher_html_parsing() -> None:
    sample_html = """
    <div class="mw-parser-output">
      <div class="toc">目录</div>
      <h2><span class="mw-headline">语录</span><span class="mw-editsection">[编辑]</span></h2>
      <ul>
        <li>
          其实地上本没有路，走的人多了，也便成了路。<sup class="reference">[1]</sup>
          <ul>
            <li>出自《故乡》</li>
          </ul>
        </li>
        <li>
          横眉冷对千夫指，俯首甘为孺子牛。
          <ul>
            <li>出自《自嘲》</li>
          </ul>
        </li>
        <li>太短</li>
      </ul>
      <h2><span class="mw-headline">外部链接</span></h2>
      <ul>
        <li>不应该被抓进来的外部链接说明文本</li>
      </ul>
    </div>
    """

    def handler(request: httpx.Request) -> httpx.Response:
        page = request.url.params.get("page")
        if page == "鲁迅":
            return httpx.Response(
                200,
                json={"parse": {"title": "鲁迅", "text": {"*": sample_html}}},
            )
        return httpx.Response(200, json={"error": {"code": "missingtitle"}})

    async def _run():
        transport = httpx.MockTransport(handler)
        async with httpx.AsyncClient(transport=transport) as client:
            fetcher = WikiquoteFetcher(
                pages=(("鲁迅", "literature"), ("不存在条目", "general")),
                max_per_page=5,
            )
            return await fetcher.fetch(client)

    raw_quotes = asyncio.run(_run())
    cleaned = clean_quotes(raw_quotes)
    assert len(cleaned) == 2
    assert cleaned[0].text == "其实地上本没有路，走的人多了，也便成了路。"
    assert cleaned[0].author == "鲁迅"
    assert cleaned[0].source == "故乡"
    assert cleaned[0].source_url.startswith("https://zh.wikiquote.org/wiki/")
    assert cleaned[0].category == "literature"
    assert cleaned[1].source == "自嘲"


def test_scheduler_warmup_and_cold_fallback_seed(tmp_path: Path) -> None:
    def failing_handler(request: httpx.Request) -> httpx.Response:
        raise httpx.ConnectError("offline", request=request)

    async def _run() -> QuoteStore:
        store = QuoteStore(tmp_path / "quotes.json")
        store.load_from_disk()
        transport = httpx.MockTransport(failing_handler)
        async with httpx.AsyncClient(transport=transport) as client:
            scheduler = QuoteScheduler(
                store=store,
                client=client,
                fetchers=[
                    HitokotoFetcher(per_category=1, request_delay_seconds=0.0),
                    JinrishiciFetcher(batch_size=1, request_delay_seconds=0.0),
                ],
                interval_seconds=3600,
                auto_seed=True,
            )
            scheduler.start()
            # 等待首轮预热失败后自动写入冷启动种子
            for _ in range(50):
                if store.count > 0:
                    break
                await asyncio.sleep(0.02)
            await scheduler.stop()
            assert not scheduler.is_running
        return store

    store = asyncio.run(_run())
    assert store.count == 12
    persisted = json.loads((tmp_path / "quotes.json").read_text(encoding="utf-8"))
    assert len(persisted["quotes"]) == 12
