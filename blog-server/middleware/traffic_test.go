package middleware

import (
	infraRepo "blog-server/infra/repo"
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
	if !strings.Contains(shedResp.Body.String(), `"code":429`) || shedResp.Header().Get("Retry-After") == "" {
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
	if !strings.Contains(limitedResp.Body.String(), `"code":429`) {
		t.Fatalf("expected rate limit 429 envelope, got %s", limitedResp.Body.String())
	}

	snap := monitor.Snapshot(time.Now())
	if snap.InFlight != 0 || snap.TotalShed != 1 || snap.TotalRateLimited != 1 || snap.TotalRequests != 5 {
		t.Fatalf("unexpected traffic snapshot: inFlight=%d shed=%d limited=%d total=%d", snap.InFlight, snap.TotalShed, snap.TotalRateLimited, snap.TotalRequests)
	}
}
