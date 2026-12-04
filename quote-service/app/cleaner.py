"""语录清洗、URL 安全校验、确定性 ID 生成与保序去重。"""

from __future__ import annotations

import hashlib
import html
import re
from collections.abc import Iterable
from datetime import datetime, timezone
from urllib.parse import urlsplit

from bs4 import BeautifulSoup

from app.models import QuoteCategory, QuoteItem, RawQuote

MIN_TEXT_LENGTH = 6
MAX_TEXT_LENGTH = 180
MAX_META_LENGTH = 80

_ALLOWED_CATEGORIES: set[str] = {"literature", "poetry", "philosophy", "general"}
_WHITESPACE_RE = re.compile(r"[\s　 ]+")
_CONTROL_OR_SPACE_RE = re.compile(r"[\x00-\x20\x7f]")


def utc_now_iso() -> str:
    """返回标准 UTC ISO8601 时间戳（秒级，Z 结尾）。"""
    return datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def strip_html_and_normalize(raw: str) -> str:
    """去除 HTML 标签与 script/style 内容，并将连续空白折叠为单个空格。"""
    if not raw:
        return ""
    if "<" not in raw and "&" not in raw:
        return _WHITESPACE_RE.sub(" ", raw).strip()
    soup = BeautifulSoup(raw, "html.parser")
    for tag in soup(["script", "style"]):
        tag.decompose()
    text = html.unescape(soup.get_text(separator=" "))
    return _WHITESPACE_RE.sub(" ", text).strip()


def sanitize_source_url(url: str) -> str:
    """仅放行合法的 http/https 且包含非空 netloc/hostname 的外链，其余清空。"""
    candidate = (url or "").strip()
    if not candidate or _CONTROL_OR_SPACE_RE.search(candidate):
        return ""
    try:
        parsed = urlsplit(candidate)
    except ValueError:
        return ""
    scheme = parsed.scheme.lower()
    if scheme not in ("http", "https"):
        return ""
    if not parsed.netloc or not parsed.hostname:
        return ""
    return candidate


def compute_quote_id(normalized_text: str) -> str:
    """基于规范化正文生成确定性 16 位 SHA-256 十六进制 ID。"""
    return hashlib.sha256(normalized_text.encode("utf-8")).hexdigest()[:16]


def normalize_category(category: str) -> QuoteCategory:
    """将未知分类收敛到受控白名单，默认回落 general。"""
    normalized = (category or "").strip().lower()
    if normalized in _ALLOWED_CATEGORIES:
        return normalized  # type: ignore[return-value]
    return "general"


def clean_quote(raw: RawQuote, default_fetched_at: str | None = None) -> QuoteItem | None:
    """清洗单条原始语录；不满足长度约束的条目返回 None。"""
    text = strip_html_and_normalize(raw.text)
    if len(text) < MIN_TEXT_LENGTH or len(text) > MAX_TEXT_LENGTH:
        return None

    author = strip_html_and_normalize(raw.author)[:MAX_META_LENGTH]
    source = strip_html_and_normalize(raw.source)[:MAX_META_LENGTH]
    source_url = sanitize_source_url(raw.source_url)
    category = normalize_category(raw.category)
    lang = (raw.lang or "").strip() or "zh-CN"
    fetched_at = (raw.fetched_at or "").strip() or default_fetched_at or utc_now_iso()

    return QuoteItem(
        id=compute_quote_id(text),
        text=text,
        author=author,
        source=source,
        source_url=source_url,
        category=category,
        lang=lang,
        fetched_at=fetched_at,
    )


def deduplicate_quotes(quotes: Iterable[QuoteItem]) -> list[QuoteItem]:
    """按 id 去重并严格保持首次出现顺序。"""
    seen: set[str] = set()
    result: list[QuoteItem] = []
    for item in quotes:
        if item.id in seen:
            continue
        seen.add(item.id)
        result.append(item)
    return result


def clean_quotes(
    raw_quotes: Iterable[RawQuote],
    default_fetched_at: str | None = None,
) -> list[QuoteItem]:
    """批量清洗并保序去重。"""
    timestamp = default_fetched_at or utc_now_iso()
    cleaned: list[QuoteItem] = []
    for raw in raw_quotes:
        item = clean_quote(raw, default_fetched_at=timestamp)
        if item is not None:
            cleaned.append(item)
    return deduplicate_quotes(cleaned)
