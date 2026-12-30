package router_test

import (
	"blog-server/api/dto"
	appservice "blog-server/app/service"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrafficRoutesPublicSummaryAndAdminMetricsAuth(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	monitor := infrarepo.NewTrafficMemoryRepo(256)
	monitor.Record(do.TrafficSample{Method: "GET", Route: "/api/blog/v1/article/listArticle", Status: 200, Duration: 12 * time.Millisecond, At: time.Now()})
	c.TrafficMonitor = monitor
	c.TrafficDomain = domainservice.NewTrafficDomainService(c.AdminDomain)
	c.TrafficApp = appservice.NewTrafficAppService(c.TrafficDomain, monitor)
	configureHTTPAdminAuthorization(c, 1)
	engine := publicTestEngine(c)

	// 1. 公开摘要无需登录即可访问，且不含内部路由表或 goroutine 字段。
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/blog/v1/traffic/summary", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"status":"healthy"`) || strings.Contains(w.Body.String(), "goroutines") || strings.Contains(w.Body.String(), "top_routes") {
		t.Fatalf("unexpected public summary response: %s", w.Body.String())
	}

	// 2. 管理员并发详情接口拒绝匿名和普通用户 Token。
	for _, token := range []string{"", "ordinary-user-token"} {
		req := httptest.NewRequest(http.MethodGet, "/api/blog/v1/admin/traffic/metrics", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp := httptest.NewRecorder()
		engine.ServeHTTP(resp, req)
		if strings.Contains(resp.Body.String(), `"code":200`) {
			t.Fatalf("unauthenticated admin traffic metrics accepted: %s", resp.Body.String())
		}
	}

	// 3. 已启用管理员正常读取完整监控报告。
	adminToken, err := jwt.GenerateAdminToken(&jwt.TokenIdentity{ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	w, code := managementRequest(t, engine, http.MethodGet, "/admin/traffic/metrics", consts.AdminTokenKey, adminToken, "")
	if code != 200 {
		t.Fatalf("admin traffic metrics failed: code=%d body=%s", code, w.Body.String())
	}
	var payload struct {
		Code int                        `json:"code"`
		Data dto.TrafficAdminMetricsDTO `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil || payload.Data.TotalRequests != 1 || len(payload.Data.Timeline) != 60 || len(payload.Data.TopRoutes) != 1 || payload.Data.Runtime.Goroutines <= 0 {
		t.Fatalf("unexpected admin metrics payload: %+v err=%v", payload.Data, err)
	}
}
