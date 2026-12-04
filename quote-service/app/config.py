"""服务配置加载模块（从环境变量读取，保持安全默认值）。"""

from __future__ import annotations

import os
from dataclasses import dataclass
from pathlib import Path

_TRUE_VALUES = {"1", "true", "yes", "on"}
_FALSE_VALUES = {"0", "false", "no", "off"}


def _parse_bool(raw: str | None, default: bool) -> bool:
    if raw is None:
        return default
    normalized = raw.strip().lower()
    if normalized in _TRUE_VALUES:
        return True
    if normalized in _FALSE_VALUES:
        return False
    return default


def _parse_int(raw: str | None, default: int, minimum: int = 1) -> int:
    if raw is None or not raw.strip():
        return default
    try:
        value = int(raw.strip())
    except ValueError:
        return default
    return max(value, minimum)


def _parse_float(raw: str | None, default: float, minimum: float = 0.5) -> float:
    if raw is None or not raw.strip():
        return default
    try:
        value = float(raw.strip())
    except ValueError:
        return default
    return max(value, minimum)


@dataclass(frozen=True)
class Settings:
    """运行期不可变配置，避免多协程下配置漂移。"""

    host: str = "127.0.0.1"
    port: int = 8090
    data_file: Path = Path("data/quotes.json")
    refresh_interval_seconds: int = 43200
    internal_token: str = ""
    fetch_timeout_seconds: float = 8.0
    enable_live_fetch: bool = True

    @classmethod
    def from_env(cls) -> Settings:
        """从环境变量构建配置实例。"""
        host = (os.getenv("QUOTE_HOST") or "127.0.0.1").strip() or "127.0.0.1"
        port = _parse_int(os.getenv("QUOTE_PORT"), default=8090, minimum=1)
        data_file_raw = (os.getenv("QUOTE_DATA_FILE") or "data/quotes.json").strip()
        data_file = Path(data_file_raw or "data/quotes.json")
        refresh_interval = _parse_int(
            os.getenv("QUOTE_REFRESH_INTERVAL_SECONDS"),
            default=43200,
            minimum=10,
        )
        internal_token = (os.getenv("QUOTE_INTERNAL_TOKEN") or "").strip()
        fetch_timeout = _parse_float(
            os.getenv("QUOTE_FETCH_TIMEOUT_SECONDS"),
            default=8.0,
            minimum=0.5,
        )
        enable_live_fetch = _parse_bool(
            os.getenv("QUOTE_ENABLE_LIVE_FETCH"),
            default=True,
        )
        return cls(
            host=host,
            port=port,
            data_file=data_file,
            refresh_interval_seconds=refresh_interval,
            internal_token=internal_token,
            fetch_timeout_seconds=fetch_timeout,
            enable_live_fetch=enable_live_fetch,
        )
