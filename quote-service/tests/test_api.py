"""FastAPI HTTP 接口契约测试（/health、/daily、/random、401 鉴权、503 空池）。"""

from __future__ import annotations

import json
from pathlib import Path

from fastapi.testclient import TestClient

from app.config import Settings
from app.main import create_app


def _make_settings(tmp_path: Path, *, internal_token: str = "") -> Settings:
    return Settings(
        host="127.0.0.1",
        port=8090,
        data_file=tmp_path / "quotes.json",
        refresh_interval_seconds=43200,
        internal_token=internal_token,
        fetch_timeout_seconds=2.0,
        enable_live_fetch=False,
    )


def test_health_and_daily_determinism_and_random_exclude(tmp_path: Path) -> None:
    app = create_app(settings=_make_settings(tmp_path))

    with TestClient(app) as client:
        health = client.get("/health")
        assert health.status_code == 200
        health_body = health.json()
        assert health_body["status"] == "ok"
        assert health_body["count"] == 12
        assert isinstance(health_body["last_updated"], str)

        # 同一日期确定性返回完全一致的 QuoteItem
        first = client.get("/api/v1/quotes/daily", params={"date": "2026-12-04"})
        second = client.get("/api/v1/quotes/daily", params={"date": "2026-12-04"})
        assert first.status_code == 200
        assert second.status_code == 200
        quote_a = first.json()
        assert quote_a == second.json()
        assert set(quote_a.keys()) == {
            "id",
            "text",
            "author",
            "source",
            "source_url",
            "category",
            "lang",
            "fetched_at",
        }
        assert len(quote_a["id"]) == 16

        # 缺省 date 参数默认返回当天语录
        today_resp = client.get("/api/v1/quotes/daily")
        assert today_resp.status_code == 200

        # 非法日期格式返回 400
        for bad_date in ("2026-1-4", "2026-02-30", "not-a-date", ""):
            bad_resp = client.get("/api/v1/quotes/daily", params={"date": bad_date})
            assert bad_resp.status_code == 400

        # /random?exclude=<id> 在语录池 > 1 时始终避开指定 id
        excluded_id = quote_a["id"]
        for _ in range(25):
            rand_resp = client.get("/api/v1/quotes/random", params={"exclude": excluded_id})
            assert rand_resp.status_code == 200
            assert rand_resp.json()["id"] != excluded_id


def test_internal_token_auth_protects_quote_endpoints_only(tmp_path: Path) -> None:
    secret = "super-secret-internal-token"
    app = create_app(settings=_make_settings(tmp_path, internal_token=secret))

    with TestClient(app) as client:
        # /health 始终保持公开
        assert client.get("/health").status_code == 200

        # 缺少或错误的 X-Internal-Token 均返回 401
        assert client.get("/api/v1/quotes/daily", params={"date": "2026-12-04"}).status_code == 401
        assert (
            client.get(
                "/api/v1/quotes/daily",
                params={"date": "2026-12-04"},
                headers={"X-Internal-Token": "wrong-token"},
            ).status_code
            == 401
        )
        assert client.get("/api/v1/quotes/random").status_code == 401

        # 正确令牌放行
        ok_headers = {"X-Internal-Token": secret}
        assert (
            client.get(
                "/api/v1/quotes/daily",
                params={"date": "2026-12-04"},
                headers=ok_headers,
            ).status_code
            == 200
        )
        assert client.get("/api/v1/quotes/random", headers=ok_headers).status_code == 200


def test_empty_store_returns_503(tmp_path: Path) -> None:
    empty_file = tmp_path / "quotes.json"
    empty_file.write_text(
        json.dumps({"last_updated": None, "quotes": []}),
        encoding="utf-8",
    )
    app = create_app(settings=_make_settings(tmp_path))

    with TestClient(app) as client:
        health = client.get("/health")
        assert health.status_code == 200
        assert health.json() == {"status": "ok", "count": 0, "last_updated": None}

        assert client.get("/api/v1/quotes/daily", params={"date": "2026-12-04"}).status_code == 503
        assert client.get("/api/v1/quotes/random").status_code == 503
