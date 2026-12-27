package middleware

import (
	"blog-server/common/consts"
	infraRepo "blog-server/infra/repo"
	"blog-server/ioc"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestTrafficMiddlewareEnforcesBulkheadRateLimitAndRecordsMetrics(t *testing.T) {
	gin.SetMode(gin.TestMode)
	monitor := infraRepo.NewTrafficMemoryRepo(1)
	guard := infraRepo.NewTrafficGuardMemoryRepo(1, 10, 2)

	block := make(chan struct{})
	entered := make(chan struct{}, 1)
	engine := gin.New()
	engine.Use(TrafficMiddlewareWith(monitor, guard))
	engine.GET("/slow", func(c *gin.Context) {
		entered <- struct{}{}
		<-block
		c.String(http.StatusOK, "ok")
	})
	engine.GET("/fast", func(c *gin.Context) {
		c.String(http.StatusOK, "ok")
	})
	engine.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})

	// 1. 舱壁测试：1 个慢请求占用唯一并发名额时，第 2 个请求立即快速失败并记录 Shed。
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/slow", nil)
		req.RemoteAddr = "198.51.100.1:1234"
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("first slow request failed: %d", w.Code)
		}
	}()
	<-entered

	shedResp := httptest.NewRecorder()
	shedReq := httptest.NewRequest(http.MethodGet, "/fast", nil)
	shedReq.RemoteAddr = "198.51.100.2:1234"
	engine.ServeHTTP(shedResp, shedReq)
	if shedResp.Code != http.StatusTooManyRequests || !strings.Contains(shedResp.Body.String(), `"code":429`) || shedResp.Header().Get("Retry-After") == "" || shedResp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected bulkhead 429 envelope, got status=%d body=%s", shedResp.Code, shedResp.Body.String())
	}

	// /ping 不受舱壁阻塞。
	pingResp := httptest.NewRecorder()
	engine.ServeHTTP(pingResp, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if pingResp.Code != http.StatusOK {
		t.Fatalf("ping should bypass bulkhead, got %d", pingResp.Code)
	}

	close(block)
	wg.Wait()

	// 2. IP 令牌桶测试（burst=2）：同一 IP 第 3 次触发限流。
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/fast", nil)
		req.RemoteAddr = "198.51.100.9:5555"
		engine.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("burst request %d failed: %d", i, w.Code)
		}
	}
	limitedResp := httptest.NewRecorder()
	limitedReq := httptest.NewRequest(http.MethodGet, "/fast", nil)
	limitedReq.RemoteAddr = "198.51.100.9:5555"
	engine.ServeHTTP(limitedResp, limitedReq)
	if limitedResp.Code != http.StatusTooManyRequests || !strings.Contains(limitedResp.Body.String(), `"code":429`) || limitedResp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected rate limit 429 envelope, got %s", limitedResp.Body.String())
	}

	snap := monitor.Snapshot(time.Now())
	if snap.InFlight != 0 || snap.TotalShed != 1 || snap.TotalRateLimited != 1 || snap.TotalRequests != 5 {
		t.Fatalf("unexpected traffic snapshot: inFlight=%d shed=%d limited=%d total=%d", snap.InFlight, snap.TotalShed, snap.TotalRateLimited, snap.TotalRequests)
	}
}

func TestTrafficMiddlewareRejectsForgedStreamHeadersOnOrdinaryRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, header := range []string{"Accept", "Upgrade"} {
		t.Run(header, func(t *testing.T) {
			monitor := infraRepo.NewTrafficMemoryRepo(1)
			guard := infraRepo.NewTrafficGuardMemoryRepo(1, 1, 1)
			release, ok := guard.AcquireInFlight()
			if !ok {
				t.Fatal("could not occupy bulkhead")
			}
			defer release()
			called := false
			engine := gin.New()
			engine.Use(TrafficMiddlewareWith(monitor, guard))
			engine.GET("/api/blog/v1/article/listArticle", func(c *gin.Context) { called = true; c.String(http.StatusOK, "ok") })
			req := httptest.NewRequest(http.MethodGet, "/api/blog/v1/article/listArticle", nil)
			if header == "Accept" {
				req.Header.Set(header, "text/event-stream")
			} else {
				req.Header.Set(header, "websocket")
				req.Header.Set("Connection", "Upgrade")
			}
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, req)
			if called || w.Code != http.StatusTooManyRequests || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("forged header bypassed bulkhead: called=%v status=%d body=%s", called, w.Code, w.Body.String())
			}
		})
	}
}

func TestTrafficMiddlewareStreamRoutesStillEnforceIPRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	monitor := infraRepo.NewTrafficMemoryRepo(1)
	guard := infraRepo.NewTrafficGuardMemoryRepo(1, 0.001, 1)
	engine := gin.New()
	engine.Use(TrafficMiddlewareWith(monitor, guard))
	engine.GET("/api/blog/v1/admin/ai/events", func(c *gin.Context) { c.String(http.StatusOK, "event: ready\n\n") })
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		req := httptest.NewRequest(http.MethodGet, "/api/blog/v1/admin/ai/events", nil)
		req.RemoteAddr = "198.51.100.10:5555"
		req.Header.Set("Accept", "text/event-stream")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("request %d: status=%d want=%d", i, w.Code, want)
		}
	}
}

func TestTrafficMiddlewareStreamPoolIsBoundedAndSeparate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	monitor := infraRepo.NewTrafficMemoryRepo(1)
	guard := infraRepo.NewTrafficGuardMemoryRepo(1, 1000, 1000)
	engine := gin.New()
	engine.Use(TrafficMiddlewareWith(monitor, guard))
	assertTrafficStreamPool(t, engine)
}

func TestTrafficMiddlewareProductionWrapperSharesStreamPool(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previous := ioc.AppContainer
	ioc.AppContainer = &ioc.Container{TrafficMonitor: infraRepo.NewTrafficMemoryRepo(1), TrafficGuard: infraRepo.NewTrafficGuardMemoryRepo(1, 1000, 1000)}
	defer func() { ioc.AppContainer = previous }()
	engine := gin.New()
	engine.Use(TrafficMiddleware())
	assertTrafficStreamPool(t, engine)
}

func assertTrafficStreamPool(t *testing.T, engine *gin.Engine) {
	t.Helper()
	blocked := make(chan struct{})
	entered := make(chan struct{}, consts.TrafficDefaultMaxStreams)
	engine.GET("/api/blog/v1/admin/ai/link/events", func(c *gin.Context) { entered <- struct{}{}; <-blocked; c.String(http.StatusOK, "done") })
	engine.GET("/api/blog/v1/device/ai/chat/events", func(c *gin.Context) { entered <- struct{}{}; <-blocked; c.String(http.StatusOK, "done") })
	engine.GET("/ordinary", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	var wg sync.WaitGroup
	defer func() { close(blocked); wg.Wait() }()
	for i := 0; i < consts.TrafficDefaultMaxStreams; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			w := httptest.NewRecorder()
			path := "/api/blog/v1/admin/ai/link/events"
			if index%2 != 0 {
				path = "/api/blog/v1/device/ai/chat/events"
			}
			engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		}(i)
	}
	for i := 0; i < consts.TrafficDefaultMaxStreams; i++ {
		select {
		case <-entered:
		case <-time.After(5 * time.Second):
			t.Fatal("stream did not enter independent pool")
		}
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/ordinary", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("streams consumed ordinary bulkhead: %d", w.Code)
	}
	overflow := httptest.NewRecorder()
	overflowDone := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		engine.ServeHTTP(overflow, httptest.NewRequest(http.MethodGet, "/api/blog/v1/admin/ai/link/events", nil))
		close(overflowDone)
	}()
	select {
	case <-overflowDone:
		if overflow.Code != http.StatusTooManyRequests {
			t.Fatalf("stream pool overflow was accepted: %d", overflow.Code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stream pool overflow did not fail promptly")
	}
}
