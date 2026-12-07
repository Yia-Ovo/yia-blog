package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

type quoteHandlerProviderFake struct {
	fail bool
}

func (p *quoteHandlerProviderFake) FetchDaily(_ context.Context, date string) (*do.QuoteDO, error) {
	if p.fail {
		return nil, errors.New("upstream failed")
	}
	return &do.QuoteDO{
		ID:        "daily-" + date,
		Text:      "Make it work, make it right, make it fast.",
		Author:    "Kent Beck",
		Source:    "Notes",
		SourceURL: "https://example.com/daily",
		Category:  "engineering",
		Lang:      "en",
		FetchedAt: time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC),
	}, nil
}

func (p *quoteHandlerProviderFake) FetchRandom(_ context.Context, _ string) (*do.QuoteDO, error) {
	if p.fail {
		return nil, errors.New("upstream failed")
	}
	return &do.QuoteDO{
		ID:        "rand-001",
		Text:      "Clear is better than clever.",
		Author:    "Rob Pike",
		Lang:      "en",
		FetchedAt: time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC),
	}, nil
}

type quoteEnvelope struct {
	Code   int            `json:"code"`
	Msg    string         `json:"msg"`
	ErrMsg string         `json:"err_msg"`
	Data   *dto.QuoteResp `json:"data"`
}

func newQuoteTestEngine(app *service.QuoteAppService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	h := NewQuoteHandler(app)
	engine.GET("/quote/daily", h.Daily)
	engine.GET("/quote/random", h.Random)
	return engine
}

func decodeQuoteEnvelope(t *testing.T, rec *httptest.ResponseRecorder) quoteEnvelope {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200 envelope, got %d body=%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("expected Cache-Control private, no-store, got %q", got)
	}
	var env quoteEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal envelope failed: %v body=%s", err, rec.Body.String())
	}
	return env
}

func quoteEnvelopeDataObject(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Data == nil {
		t.Fatalf("expected data object, got err=%v body=%s", err, rec.Body.String())
	}
	return env.Data
}

func assertQuoteObjectKeys(t *testing.T, object map[string]any, keys ...string) {
	t.Helper()
	if len(object) != len(keys) {
		t.Fatalf("unexpected JSON keys: got %v want %v", object, keys)
	}
	for _, key := range keys {
		if _, ok := object[key]; !ok {
			t.Fatalf("missing JSON key %q in %v", key, object)
		}
	}
}

func TestQuoteHandlerDailyAndRandomSuccessEnvelope(t *testing.T) {
	app := service.NewQuoteAppService(domainservice.NewQuoteDomainService(), &quoteHandlerProviderFake{}, true, 10*time.Minute)
	engine := newQuoteTestEngine(app)

	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/quote/daily?date=2026-12-04", nil))
	dailyEnv := decodeQuoteEnvelope(t, rec)
	if dailyEnv.Code != 200 || dailyEnv.Data == nil || dailyEnv.Data.Status != consts.QuoteReady || dailyEnv.Data.Stale || dailyEnv.Data.Quote == nil {
		t.Fatalf("unexpected daily envelope: %+v", dailyEnv)
	}
	if dailyEnv.Data.Quote.ID != "daily-2026-12-04" || dailyEnv.Data.Quote.Author != "Kent Beck" {
		t.Fatalf("unexpected daily quote payload: %+v", dailyEnv.Data.Quote)
	}
	// 直接核对 JSON 字段，避免应用结果被误序列化为大写字段或泄露内部抓取时间。
	dailyData := quoteEnvelopeDataObject(t, rec)
	assertQuoteObjectKeys(t, dailyData, "status", "stale", "quote")
	dailyQuote, ok := dailyData["quote"].(map[string]any)
	if !ok {
		t.Fatalf("expected quote object, got %v", dailyData["quote"])
	}
	assertQuoteObjectKeys(t, dailyQuote, "id", "text", "author", "source", "source_url", "category", "lang")

	rec = httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/quote/random?exclude=daily-2026-12-04", nil))
	randomEnv := decodeQuoteEnvelope(t, rec)
	if randomEnv.Code != 200 || randomEnv.Data == nil || randomEnv.Data.Status != consts.QuoteReady || randomEnv.Data.Quote == nil {
		t.Fatalf("unexpected random envelope: %+v", randomEnv)
	}
	if randomEnv.Data.Quote.ID != "rand-001" || randomEnv.Data.Quote.Author != "Rob Pike" {
		t.Fatalf("unexpected random quote payload: %+v", randomEnv.Data.Quote)
	}
	randomData := quoteEnvelopeDataObject(t, rec)
	assertQuoteObjectKeys(t, randomData, "status", "stale", "quote")
	randomQuote, ok := randomData["quote"].(map[string]any)
	if !ok {
		t.Fatalf("expected quote object, got %v", randomData["quote"])
	}
	assertQuoteObjectKeys(t, randomQuote, "id", "text", "author", "lang")
}

func TestQuoteHandlerParamValidation(t *testing.T) {
	app := service.NewQuoteAppService(domainservice.NewQuoteDomainService(), &quoteHandlerProviderFake{}, true, 10*time.Minute)
	engine := newQuoteTestEngine(app)

	targets := []string{
		"/quote/daily?date=not-a-date",
		"/quote/daily?date=2026-12-04-too-long-value",
		"/quote/random?exclude=" + strings.Repeat("a", 65),
	}
	for _, target := range targets {
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		env := decodeQuoteEnvelope(t, rec)
		if env.Code != 400 {
			t.Fatalf("%s: expected param error code 400, got %+v", target, env)
		}
	}
}

func TestQuoteHandlerDisabledAndUpstreamFailureDegrade(t *testing.T) {
	disabledEngine := newQuoteTestEngine(
		service.NewQuoteAppService(domainservice.NewQuoteDomainService(), nil, false, 10*time.Minute),
	)
	for _, target := range []string{"/quote/daily", "/quote/random"} {
		rec := httptest.NewRecorder()
		disabledEngine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		env := decodeQuoteEnvelope(t, rec)
		if env.Code != 200 || env.Data == nil || env.Data.Status != consts.QuoteUnavailable || env.Data.Reason != consts.QuoteReasonDisabled {
			t.Fatalf("%s disabled mismatch: %+v", target, env)
		}
		data := quoteEnvelopeDataObject(t, rec)
		assertQuoteObjectKeys(t, data, "status", "stale", "quote", "reason")
		if data["quote"] != nil {
			t.Fatalf("disabled quote must remain null, got %v", data["quote"])
		}
	}

	failingEngine := newQuoteTestEngine(
		service.NewQuoteAppService(domainservice.NewQuoteDomainService(), &quoteHandlerProviderFake{fail: true}, true, 10*time.Minute),
	)
	for _, target := range []string{"/quote/daily", "/quote/random"} {
		rec := httptest.NewRecorder()
		failingEngine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		env := decodeQuoteEnvelope(t, rec)
		if env.Code != 200 || env.Data == nil || env.Data.Status != consts.QuoteUnavailable || env.Data.Reason != consts.QuoteReasonUnavailable {
			t.Fatalf("%s upstream failure mismatch: %+v", target, env)
		}
		data := quoteEnvelopeDataObject(t, rec)
		assertQuoteObjectKeys(t, data, "status", "stale", "quote", "reason")
		if data["quote"] != nil {
			t.Fatalf("failed quote must remain null, got %v", data["quote"])
		}
	}
}
