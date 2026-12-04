"""Pydantic v2 数据契约模型。"""

from __future__ import annotations

from typing import Literal

from pydantic import BaseModel, ConfigDict, Field

QuoteCategory = Literal["literature", "poetry", "philosophy", "general"]


class RawQuote(BaseModel):
    """抓取插件产出的原始语录，需经 cleaner 清洗后才能入库。"""

    model_config = ConfigDict(extra="ignore")

    text: str
    author: str = ""
    source: str = ""
    source_url: str = ""
    category: str = "general"
    lang: str = "zh-CN"
    fetched_at: str | None = None


class QuoteItem(BaseModel):
    """对外暴露及本地持久化的标准语录结构。"""

    model_config = ConfigDict(extra="ignore")

    id: str = Field(..., min_length=16, max_length=16)
    text: str
    author: str = ""
    source: str = ""
    source_url: str = ""
    category: QuoteCategory = "general"
    lang: str = "zh-CN"
    fetched_at: str


class HealthResponse(BaseModel):
    """GET /health 响应模型。"""

    status: str = "ok"
    count: int
    last_updated: str | None = None
