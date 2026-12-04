"""语录仓储原子持久化、每日确定性选择、随机排除与冷启动种子测试。"""

from __future__ import annotations

import json
from datetime import date
from pathlib import Path

from app.cleaner import clean_quotes
from app.models import RawQuote
from app.store import SEED_RAW_QUOTES, QuoteStore


def _sample_quotes():
    return clean_quotes(
        [
            RawQuote(text="千里之行，始于足下。", author="老子", source="道德经", category="philosophy"),
            RawQuote(text="人生如逆旅，我亦是行人。", author="苏轼", source="临江仙", category="poetry"),
            RawQuote(text="不以物喜，不以己悲。", author="范仲淹", source="岳阳楼记", category="literature"),
        ],
        default_fetched_at="2026-12-04T08:00:00Z",
    )


def test_atomic_persistence_and_reload(tmp_path: Path) -> None:
    data_file = tmp_path / "nested" / "quotes.json"
    store = QuoteStore(data_file)
    assert store.load_from_disk() is False
    assert store.had_data_file is False

    added = store.merge_quotes(_sample_quotes())
    assert added == 3
    assert data_file.exists()

    # 不应遗留任何临时文件
    leftovers = [p for p in data_file.parent.iterdir() if p.suffix == ".tmp"]
    assert leftovers == []

    # 再次合并相同语录应幂等去重
    assert store.merge_quotes(_sample_quotes()) == 0

    reloaded = QuoteStore(data_file)
    assert reloaded.load_from_disk() is True
    assert reloaded.had_data_file is True
    count, last_updated = reloaded.stats()
    assert count == 3
    assert last_updated is not None


def test_daily_selection_is_deterministic_by_ordinal(tmp_path: Path) -> None:
    store = QuoteStore(tmp_path / "quotes.json")
    items = _sample_quotes()
    store.replace_quotes(items, persist=False)

    target = date(2026, 12, 4)
    expected = items[target.toordinal() % len(items)]
    assert store.get_daily(target) == expected
    assert store.get_daily(target) == expected

    # 连续三天应覆盖不同索引
    picked_ids = {
        store.get_daily(date(2026, 12, 4)).id,
        store.get_daily(date(2026, 12, 5)).id,
        store.get_daily(date(2026, 12, 6)).id,
    }
    assert len(picked_ids) == 3


def test_random_selection_avoids_excluded_id(tmp_path: Path) -> None:
    store = QuoteStore(tmp_path / "quotes.json")
    assert store.get_random() is None

    items = _sample_quotes()
    store.replace_quotes([items[0]], persist=False)
    # 仅 1 条时即使 exclude 匹配也应返回唯一条目
    assert store.get_random(exclude=items[0].id) == items[0]

    store.replace_quotes(items, persist=False)
    for _ in range(30):
        chosen = store.get_random(exclude=items[0].id)
        assert chosen is not None
        assert chosen.id != items[0].id


def test_cold_start_seed_only_when_file_missing_and_empty(tmp_path: Path) -> None:
    assert len(SEED_RAW_QUOTES) == 12

    # 场景 1：数据文件不存在且池为空 -> 写入 12 条种子
    cold_file = tmp_path / "cold.json"
    cold_store = QuoteStore(cold_file)
    assert cold_store.load_from_disk() is False
    seeded = cold_store.seed_defaults_if_cold_empty()
    assert seeded == 12
    assert cold_store.count == 12
    assert cold_file.exists()

    # 场景 2：数据文件已存在（即使为空列表）-> 不触发冷启动种子
    existing_empty = tmp_path / "existing_empty.json"
    existing_empty.write_text(
        json.dumps({"last_updated": None, "quotes": []}),
        encoding="utf-8",
    )
    existing_store = QuoteStore(existing_empty)
    assert existing_store.load_from_disk() is True
    assert existing_store.seed_defaults_if_cold_empty() == 0
    assert existing_store.count == 0
