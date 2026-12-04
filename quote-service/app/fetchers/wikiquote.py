"""中文维基语录（Wikiquote）抓取与 HTML 解析插件。"""

from __future__ import annotations

import logging
import re
from collections.abc import Sequence
from urllib.parse import quote

import httpx
from bs4 import BeautifulSoup, NavigableString, Tag

from app.cleaner import MIN_TEXT_LENGTH, strip_html_and_normalize, utc_now_iso
from app.fetchers.base import QuoteFetcher
from app.models import RawQuote

logger = logging.getLogger(__name__)

WIKIQUOTE_API_URL = "https://zh.wikiquote.org/w/api.php"
WIKIQUOTE_PAGE_PREFIX = "https://zh.wikiquote.org/wiki/"

DEFAULT_WIKIQUOTE_PAGES: tuple[tuple[str, str], ...] = (
    ("鲁迅", "literature"),
    ("苏轼", "poetry"),
    ("老子", "philosophy"),
    ("庄子", "philosophy"),
)

# 命中这些章节标题后停止解析，避免将参考文献或外部链接误抓为语录。
_STOP_HEADINGS: tuple[str, ...] = (
    "外部链接",
    "外部連結",
    "参考资料",
    "參考資料",
    "参考文献",
    "參考文獻",
    "参考",
    "參考",
    "参见",
    "參見",
    "注释",
    "注釋",
    "衍生作品",
)

_BOOK_TITLE_RE = re.compile(r"《([^《》]{1,40})》")


def _make_soup(html_text: str) -> BeautifulSoup:
    """优先使用 lxml 解析器，环境缺失时自动回退内置 html.parser。"""
    try:
        return BeautifulSoup(html_text, "lxml")
    except Exception:
        return BeautifulSoup(html_text, "html.parser")


def _extract_primary_li_text(li: Tag) -> str:
    """仅提取 <li> 主干文本，剥离嵌套 <ul>/<ol>/<dl> 中的出处与注释子项。"""
    parts: list[str] = []
    for child in li.contents:
        if isinstance(child, Tag) and child.name in ("ul", "ol", "dl"):
            continue
        if isinstance(child, Tag):
            parts.append(child.get_text("", strip=False))
        elif isinstance(child, NavigableString):
            parts.append(str(child))
    return strip_html_and_normalize("".join(parts))


def _extract_nested_source(li: Tag, default_source: str) -> str:
    """尝试从嵌套子列表中提取《作品名》作为来源，否则使用默认来源。"""
    for nested in li.find_all(["ul", "dl"], recursive=False):
        nested_text = nested.get_text(" ", strip=True)
        match = _BOOK_TITLE_RE.search(nested_text)
        if match:
            return match.group(1).strip()
    return default_source


def parse_wikiquote_html(
    html_text: str,
    *,
    page: str,
    category: str,
    max_items: int = 8,
    fetched_at: str | None = None,
) -> list[RawQuote]:
    """从 MediaWiki parse API 返回的 HTML 片段中抽取干净语录。"""
    if not html_text or not html_text.strip():
        return []

    soup = _make_soup(html_text)
    container = soup.find("div", class_="mw-parser-output") or soup

    # 清除脚标引用、编辑按钮、目录与导航框等非正文节点
    for noise in container.select(
        "sup.reference, span.mw-editsection, script, style, table, div.toc, div.navbox"
    ):
        noise.decompose()

    source_url = f"{WIKIQUOTE_PAGE_PREFIX}{quote(page, safe='')}"
    default_source = f"维基语录 · {page}"
    timestamp = fetched_at or utc_now_iso()
    quotes: list[RawQuote] = []

    for child in container.children:
        if not isinstance(child, Tag):
            continue

        # 识别章节标题（兼容传统 <h2> 和新版 <div class="mw-heading">）
        is_heading = child.name in ("h2", "h3") or (
            child.name == "div" and "mw-heading" in (child.get("class") or [])
        )
        if is_heading:
            heading_text = child.get_text(" ", strip=True)
            if any(stop in heading_text for stop in _STOP_HEADINGS):
                break
            continue

        if child.name != "ul":
            continue

        for li in child.find_all("li", recursive=False):
            primary_text = _extract_primary_li_text(li)
            if len(primary_text) < MIN_TEXT_LENGTH:
                continue
            source = _extract_nested_source(li, default_source)
            quotes.append(
                RawQuote(
                    text=primary_text,
                    author=page,
                    source=source,
                    source_url=source_url,
                    category=category,
                    lang="zh-CN",
                    fetched_at=timestamp,
                )
            )
            if len(quotes) >= max_items:
                return quotes

    return quotes


class WikiquoteFetcher(QuoteFetcher):
    """通过中文维基语录 MediaWiki API 拉取公开文学与哲学条目并解析语录。"""

    name = "wikiquote"

    def __init__(
        self,
        *,
        pages: Sequence[tuple[str, str]] = DEFAULT_WIKIQUOTE_PAGES,
        max_per_page: int = 8,
    ) -> None:
        self._pages = tuple(pages)
        self._max_per_page = max(1, max_per_page)

    async def fetch(self, client: httpx.AsyncClient) -> list[RawQuote]:
        results: list[RawQuote] = []
        for page, category in self._pages:
            page_quotes = await self._fetch_page(client, page, category)
            results.extend(page_quotes)
        return results

    async def _fetch_page(
        self,
        client: httpx.AsyncClient,
        page: str,
        category: str,
    ) -> list[RawQuote]:
        params = {
            "action": "parse",
            "format": "json",
            "prop": "text",
            "redirects": "1",
            "page": page,
        }
        try:
            response = await client.get(WIKIQUOTE_API_URL, params=params)
            response.raise_for_status()
            payload = response.json()
        except (httpx.HTTPError, ValueError) as exc:
            logger.warning("Wikiquote 抓取失败 (page=%s): %s", page, exc)
            return []

        if not isinstance(payload, dict) or "error" in payload:
            logger.warning("Wikiquote 返回业务错误 (page=%s)", page)
            return []

        parse_obj = payload.get("parse")
        if not isinstance(parse_obj, dict):
            return []

        raw_text_field = parse_obj.get("text")
        if isinstance(raw_text_field, dict):
            html_text = raw_text_field.get("*")
        elif isinstance(raw_text_field, str):
            html_text = raw_text_field
        else:
            html_text = None

        if not isinstance(html_text, str) or not html_text.strip():
            return []

        return parse_wikiquote_html(
            html_text,
            page=page,
            category=category,
            max_items=self._max_per_page,
        )
