"""语录内存快照与原子 JSON 文件持久化仓储。"""

from __future__ import annotations

import json
import logging
import os
import random
import tempfile
import threading
from collections.abc import Iterable
from datetime import date
from pathlib import Path

from app.cleaner import clean_quotes, deduplicate_quotes, sanitize_source_url, utc_now_iso
from app.models import QuoteItem, RawQuote

logger = logging.getLogger(__name__)

# 本地语录池最大容量，防止高频刷新导致内存和磁盘文件无界增长。
MAX_POOL_SIZE = 2000

# 仅在冷启动（数据文件不存在且在线抓取为空）时启用的 12 条内置精选语录。
SEED_RAW_QUOTES: tuple[RawQuote, ...] = (
    RawQuote(
        text="世上本没有路，走的人多了，也便成了路。",
        author="鲁迅",
        source="故乡",
        source_url="",
        category="literature",
        lang="zh-CN",
    ),
    RawQuote(
        text="人生如逆旅，我亦是行人。",
        author="苏轼",
        source="临江仙·送钱穆父",
        source_url="",
        category="poetry",
        lang="zh-CN",
    ),
    RawQuote(
        text="千里之行，始于足下。",
        author="老子",
        source="道德经",
        source_url="",
        category="philosophy",
        lang="zh-CN",
    ),
    RawQuote(
        text="吾生也有涯，而知也无涯。",
        author="庄子",
        source="庄子·养生主",
        source_url="",
        category="philosophy",
        lang="zh-CN",
    ),
    RawQuote(
        text="长风破浪会有时，直挂云帆济沧海。",
        author="李白",
        source="行路难·其一",
        source_url="",
        category="poetry",
        lang="zh-CN",
    ),
    RawQuote(
        text="博学之，审问之，慎思之，明辨之，笃行之。",
        author="子思",
        source="礼记·中庸",
        source_url="",
        category="philosophy",
        lang="zh-CN",
    ),
    RawQuote(
        text="回首向来萧瑟处，归去，也无风雨也无晴。",
        author="苏轼",
        source="定风波·莫听穿林打叶声",
        source_url="",
        category="poetry",
        lang="zh-CN",
    ),
    RawQuote(
        text="知之者不如好之者，好之者不如乐之者。",
        author="孔子",
        source="论语·雍也",
        source_url="",
        category="philosophy",
        lang="zh-CN",
    ),
    RawQuote(
        text="生活明朗，万物可爱，人间值得，未来可期。",
        author="季羡林",
        source="散文随笔",
        source_url="",
        category="literature",
        lang="zh-CN",
    ),
    RawQuote(
        text="不以物喜，不以己悲。",
        author="范仲淹",
        source="岳阳楼记",
        source_url="",
        category="literature",
        lang="zh-CN",
    ),
    RawQuote(
        text="纸上得来终觉浅，绝知此事要躬行。",
        author="陆游",
        source="冬夜读书示子聿",
        source_url="",
        category="poetry",
        lang="zh-CN",
    ),
    RawQuote(
        text="心之所向，素履以往，生如逆旅，一苇以航。",
        author="七堇年",
        source="尘曲",
        source_url="",
        category="literature",
        lang="zh-CN",
    ),
)


class QuoteStore:
    """线程/协程安全的语录快照存储。

    锁分层不变量：
    - `_state_lock` 仅包裹极短的内存引用读写，保证 HTTP 读取不被磁盘 fsync 阻塞。
    - `_write_lock` 仅串行化本地合并与原子落盘，绝不在持锁期间执行任何网络 IO。
    """

    def __init__(self, data_file: Path) -> None:
        self._data_file = Path(data_file)
        self._state_lock = threading.Lock()
        self._write_lock = threading.Lock()
        self._quotes: tuple[QuoteItem, ...] = ()
        self._last_updated: str | None = None
        self._loaded_from_existing_file: bool = False

    @property
    def data_file(self) -> Path:
        return self._data_file

    @property
    def had_data_file(self) -> bool:
        """标记启动加载时本地数据文件是否已存在。"""
        return self._loaded_from_existing_file

    def snapshot(self) -> tuple[tuple[QuoteItem, ...], str | None]:
        """返回不可变语录元组快照及最后更新时间。"""
        with self._state_lock:
            return self._quotes, self._last_updated

    def stats(self) -> tuple[int, str | None]:
        """返回当前语录数量与最后更新时间。"""
        quotes, last_updated = self.snapshot()
        return len(quotes), last_updated

    @property
    def count(self) -> int:
        with self._state_lock:
            return len(self._quotes)

    def load_from_disk(self) -> bool:
        """若本地 JSON 文件存在则加载到内存；返回文件是否存在。"""
        with self._write_lock:
            if not self._data_file.exists():
                self._loaded_from_existing_file = False
                return False

            self._loaded_from_existing_file = True
            try:
                raw_text = self._data_file.read_text(encoding="utf-8")
                payload = json.loads(raw_text)
            except (OSError, ValueError) as exc:
                logger.warning("读取语录文件失败 (%s): %s", self._data_file, exc)
                return True

            raw_items: list[object] = []
            last_updated: str | None = None
            if isinstance(payload, dict):
                maybe_items = payload.get("quotes")
                if isinstance(maybe_items, list):
                    raw_items = maybe_items
                maybe_updated = payload.get("last_updated")
                if isinstance(maybe_updated, str) and maybe_updated.strip():
                    last_updated = maybe_updated.strip()
            elif isinstance(payload, list):
                raw_items = payload

            parsed_quotes: list[QuoteItem] = []
            for entry in raw_items:
                if not isinstance(entry, dict):
                    continue
                try:
                    item = QuoteItem.model_validate(entry)
                    safe_url = sanitize_source_url(item.source_url)
                    if safe_url != item.source_url:
                        item = item.model_copy(update={"source_url": safe_url})
                    parsed_quotes.append(item)
                except Exception:
                    continue

            deduped = tuple(deduplicate_quotes(parsed_quotes)[-MAX_POOL_SIZE:])
            with self._state_lock:
                self._quotes = deduped
                self._last_updated = last_updated
            return True

    def merge_quotes(
        self,
        incoming: Iterable[QuoteItem],
        *,
        persist: bool = True,
    ) -> int:
        """将新语录去重合并入快照并原子落盘，返回新增条数。"""
        incoming_list = list(incoming)
        if not incoming_list:
            return 0

        with self._write_lock:
            with self._state_lock:
                current = self._quotes
                current_updated = self._last_updated

            merged_all = deduplicate_quotes([*current, *incoming_list])
            added = len(merged_all) - len(current)
            merged = merged_all[-MAX_POOL_SIZE:]
            if added == 0 and current_updated is not None and len(merged) == len(current):
                return 0
            now = utc_now_iso()
            next_updated = now if (added > 0 or current_updated is None) else current_updated

            if persist:
                self._atomic_write(merged, next_updated)

            with self._state_lock:
                self._quotes = tuple(merged)
                self._last_updated = next_updated
            return added

    def replace_quotes(
        self,
        quotes: Iterable[QuoteItem],
        *,
        persist: bool = True,
        last_updated: str | None = None,
    ) -> int:
        """替换当前快照并原子落盘（主要用于测试或重建）。"""
        deduped = deduplicate_quotes(quotes)
        updated = last_updated if last_updated is not None else (utc_now_iso() if deduped else None)

        with self._write_lock:
            if persist:
                self._atomic_write(deduped, updated)
            with self._state_lock:
                self._quotes = tuple(deduped)
                self._last_updated = updated
            return len(deduped)

    def seed_defaults_if_cold_empty(self, *, persist: bool = True) -> int:
        """仅在冷启动无历史文件且当前语录池为空时写入内置种子。"""
        with self._write_lock:
            if self._loaded_from_existing_file:
                return 0
            with self._state_lock:
                if self._quotes:
                    return 0

            now = utc_now_iso()
            seeded = clean_quotes(SEED_RAW_QUOTES, default_fetched_at=now)
            if persist:
                self._atomic_write(seeded, now)
            with self._state_lock:
                self._quotes = tuple(seeded)
                self._last_updated = now
            logger.info("冷启动无本地语录且抓取为空，已写入 %d 条内置精选语录", len(seeded))
            return len(seeded)

    def get_daily(self, target_date: date) -> QuoteItem | None:
        """按自然日确定性返回当日语录（date.toordinal() % len）。"""
        quotes, _ = self.snapshot()
        if not quotes:
            return None
        return quotes[target_date.toordinal() % len(quotes)]

    def get_random(self, exclude: str | None = None) -> QuoteItem | None:
        """随机返回一条语录；语录池大于 1 条时避开 exclude 指定的 id。"""
        quotes, _ = self.snapshot()
        if not quotes:
            return None
        if exclude and len(quotes) > 1:
            candidates = [item for item in quotes if item.id != exclude]
            if candidates:
                return random.choice(candidates)
        return random.choice(quotes)

    def _atomic_write(self, quotes: list[QuoteItem], last_updated: str | None) -> None:
        """同目录临时文件 + flush + fsync + os.replace 原子写入，防止断电/崩溃半写损坏。"""
        parent = self._data_file.parent
        parent.mkdir(parents=True, exist_ok=True)
        payload = {
            "last_updated": last_updated,
            "quotes": [item.model_dump() for item in quotes],
        }
        serialized = json.dumps(payload, ensure_ascii=False, indent=2)

        tmp_path: Path | None = None
        try:
            with tempfile.NamedTemporaryFile(
                mode="w",
                encoding="utf-8",
                dir=parent,
                prefix=".quotes_",
                suffix=".tmp",
                delete=False,
            ) as tmp_file:
                tmp_path = Path(tmp_file.name)
                tmp_file.write(serialized)
                tmp_file.flush()
                os.fsync(tmp_file.fileno())
            # Windows 要求在 os.replace 前关闭临时文件句柄
            os.replace(tmp_path, self._data_file)
            tmp_path = None
        finally:
            if tmp_path is not None:
                try:
                    tmp_path.unlink(missing_ok=True)
                except OSError:
                    pass
