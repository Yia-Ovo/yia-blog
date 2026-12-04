"""语录清洗、URL 校验、确定性 ID 与保序去重测试。"""

from __future__ import annotations

import hashlib

from app.cleaner import (
    clean_quote,
    clean_quotes,
    compute_quote_id,
    deduplicate_quotes,
    sanitize_source_url,
)
from app.models import RawQuote


def test_strip_html_and_normalize_whitespace() -> None:
    raw = RawQuote(
        text="  <p>世上本没有路，<script>alert(1)</script>走的人多了，\n\t也便成了路。</p>  ",
        author="  <b>鲁迅</b>  ",
        source="  <i>故乡</i>　 ",
        source_url="https://zh.wikiquote.org/wiki/%E9%B2%81%E8%BF%85",
        category="LITERATURE",
        fetched_at="2026-12-04T08:00:00Z",
    )

    cleaned = clean_quote(raw)
    assert cleaned is not None
    assert cleaned.text == "世上本没有路， 走的人多了， 也便成了路。"
    assert cleaned.author == "鲁迅"
    assert cleaned.source == "故乡"
    assert cleaned.category == "literature"
    assert cleaned.lang == "zh-CN"
    assert cleaned.fetched_at == "2026-12-04T08:00:00Z"


def test_length_boundaries() -> None:
    too_short = RawQuote(text="短句五字啊")  # 5 chars
    min_valid = RawQuote(text="恰好六个字啊")  # 6 chars
    max_valid = RawQuote(text="字" * 180)
    too_long = RawQuote(text="字" * 181)

    assert clean_quote(too_short) is None
    assert clean_quote(min_valid) is not None
    assert clean_quote(max_valid) is not None
    assert clean_quote(too_long) is None


def test_source_url_validation() -> None:
    assert sanitize_source_url("https://example.com/path?a=1") == "https://example.com/path?a=1"
    assert sanitize_source_url("http://example.org:8080/quote") == "http://example.org:8080/quote"

    for invalid in (
        "",
        "javascript:alert(1)",
        "ftp://example.com/file",
        "/relative/path",
        "https://",
        "https://:8080/no-host",
        "https://example.com/has space",
        "data:text/html,hello",
    ):
        assert sanitize_source_url(invalid) == ""


def test_deterministic_id_matches_sha256_prefix() -> None:
    text = "千里之行，始于足下。"
    expected_id = hashlib.sha256(text.encode("utf-8")).hexdigest()[:16]

    cleaned = clean_quote(RawQuote(text=f"  {text}\n"))
    assert cleaned is not None
    assert cleaned.id == expected_id
    assert compute_quote_id(text) == expected_id


def test_deduplicate_preserves_first_seen_order() -> None:
    raw_list = [
        RawQuote(text="千里之行，始于足下。", author="老子", source="道德经"),
        RawQuote(text="人生如逆旅，我亦是行人。", author="苏轼", source="临江仙"),
        RawQuote(text="  千里之行，始于足下。  ", author="重复作者", source="重复来源"),
        RawQuote(text="不以物喜，不以己悲。", author="范仲淹", source="岳阳楼记"),
    ]

    cleaned = clean_quotes(raw_list, default_fetched_at="2026-12-04T08:00:00Z")
    assert [item.text for item in cleaned] == [
        "千里之行，始于足下。",
        "人生如逆旅，我亦是行人。",
        "不以物喜，不以己悲。",
    ]
    # 首次出现优先，保留原始作者信息
    assert cleaned[0].author == "老子"
    assert len(deduplicate_quotes([*cleaned, cleaned[0]])) == 3
