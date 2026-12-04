"""FastAPI 应用入口、生命周期管理与路由定义。"""

from __future__ import annotations

import hmac
import logging
import re
from collections.abc import AsyncIterator, Sequence
from contextlib import asynccontextmanager
from datetime import date

import httpx
import uvicorn
from fastapi import Depends, FastAPI, Header, HTTPException, Query, status

from app.config import Settings
from app.fetchers import QuoteFetcher, default_fetchers
from app.models import HealthResponse, QuoteItem
from app.scheduler import QuoteScheduler
from app.store import QuoteStore

logger = logging.getLogger(__name__)

_STRICT_DATE_RE = re.compile(r"^\d{4}-\d{2}-\d{2}$")
_USER_AGENT = "yia-blog-quote-service/0.1 (+https://github.com/yia-blog)"


def _parse_strict_date(raw_date: str | None) -> date:
    """严格校验 YYYY-MM-DD 日期格式；缺省返回当天日期，非法格式抛出 400。"""
    if raw_date is None:
        return date.today()
    if not _STRICT_DATE_RE.match(raw_date):
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Invalid date format, expected YYYY-MM-DD",
        )
    try:
        return date.fromisoformat(raw_date)
    except ValueError as exc:
        raise HTTPException(
            status_code=status.HTTP_400_BAD_REQUEST,
            detail="Invalid calendar date",
        ) from exc


def create_app(
    *,
    settings: Settings | None = None,
    store: QuoteStore | None = None,
    fetchers: Sequence[QuoteFetcher] | None = None,
    auto_seed: bool = True,
) -> FastAPI:
    """构建 FastAPI 实例，支持在测试中注入自定义配置、仓储与抓取器。"""
    resolved_settings = settings or Settings.from_env()
    resolved_store = store or QuoteStore(resolved_settings.data_file)
    resolved_fetchers = tuple(fetchers) if fetchers is not None else tuple(default_fetchers())

    @asynccontextmanager
    async def lifespan(application: FastAPI) -> AsyncIterator[None]:
        resolved_store.load_from_disk()
        client = httpx.AsyncClient(
            timeout=httpx.Timeout(resolved_settings.fetch_timeout_seconds),
            follow_redirects=True,
            headers={"User-Agent": _USER_AGENT},
        )
        scheduler: QuoteScheduler | None = None

        application.state.settings = resolved_settings
        application.state.store = resolved_store
        application.state.http_client = client
        application.state.scheduler = None

        try:
            if resolved_settings.enable_live_fetch:
                scheduler = QuoteScheduler(
                    store=resolved_store,
                    client=client,
                    fetchers=resolved_fetchers,
                    interval_seconds=resolved_settings.refresh_interval_seconds,
                    auto_seed=auto_seed,
                )
                application.state.scheduler = scheduler
                scheduler.start()
            elif auto_seed:
                resolved_store.seed_defaults_if_cold_empty()
            yield
        finally:
            if scheduler is not None:
                await scheduler.stop()
            await client.aclose()

    application = FastAPI(
        title="yia-blog quote-service",
        version="0.1.0",
        lifespan=lifespan,
    )

    def verify_internal_token(
        x_internal_token: str | None = Header(default=None, alias="X-Internal-Token"),
    ) -> None:
        """若配置了 QUOTE_INTERNAL_TOKEN，则使用常量时间比对校验内部调用令牌。"""
        expected = resolved_settings.internal_token
        if not expected:
            return
        if x_internal_token is None or not hmac.compare_digest(
            x_internal_token.encode("utf-8"),
            expected.encode("utf-8"),
        ):
            raise HTTPException(
                status_code=status.HTTP_401_UNAUTHORIZED,
                detail="Unauthorized",
            )

    @application.get("/health", response_model=HealthResponse)
    async def health() -> HealthResponse:
        count, last_updated = resolved_store.stats()
        return HealthResponse(status="ok", count=count, last_updated=last_updated)

    @application.get(
        "/api/v1/quotes/daily",
        response_model=QuoteItem,
        dependencies=[Depends(verify_internal_token)],
    )
    async def get_daily_quote(
        date_param: str | None = Query(default=None, alias="date"),
    ) -> QuoteItem:
        target_date = _parse_strict_date(date_param)
        item = resolved_store.get_daily(target_date)
        if item is None:
            raise HTTPException(
                status_code=status.HTTP_503_SERVICE_UNAVAILABLE,
                detail="Quote pool is empty",
            )
        return item

    @application.get(
        "/api/v1/quotes/random",
        response_model=QuoteItem,
        dependencies=[Depends(verify_internal_token)],
    )
    async def get_random_quote(
        exclude: str | None = Query(default=None),
    ) -> QuoteItem:
        item = resolved_store.get_random(exclude=exclude)
        if item is None:
            raise HTTPException(
                status_code=status.HTTP_503_SERVICE_UNAVAILABLE,
                detail="Quote pool is empty",
            )
        return item

    return application


app = create_app()


def main() -> None:
    """命令行启动入口，默认绑定 127.0.0.1:8090。"""
    settings = Settings.from_env()
    uvicorn.run(
        "app.main:app",
        host=settings.host,
        port=settings.port,
    )


if __name__ == "__main__":
    main()
