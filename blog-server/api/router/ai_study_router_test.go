package router

import (
	appservice "blog-server/app/service"
	"blog-server/ioc"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStudyRoutesExposeSnapshotAndRejectUnauthenticatedDevice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	r := &Router{c: &ioc.Container{AIApp: &appservice.AIAppService{}}}
	r.aiStudyRouter(engine.Group("/api/blog/v1"))
	routes := map[string]bool{}
	for _, route := range engine.Routes() {
		routes[route.Method+" "+route.Path] = true
	}
	for _, suffix := range []string{"GET /admin/ai/study", "GET /admin/ai/study/history", "POST /admin/ai/study/save", "GET /device/ai/study", "GET /device/ai/study/history", "POST /device/ai/study/save", "POST /device/ai/study/turn"} {
		method, path := splitStudyRoute(suffix)
		if !routes[method+" /api/blog/v1"+path] {
			t.Fatal("study route missing:", suffix)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/blog/v1/device/ai/study?origin_link_id=study_link_00000001", nil)
	resp := httptest.NewRecorder()
	engine.ServeHTTP(resp, req)
	var body struct {
		Code int `json:"code"`
		Data any `json:"data"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if resp.Code != 200 || body.Code == 200 || body.Data != nil {
		t.Fatalf("device read bypassed authentication: %d %s", resp.Code, resp.Body.String())
	}
}

func splitStudyRoute(value string) (string, string) {
	for i, c := range value {
		if c == ' ' {
			return value[:i], value[i+1:]
		}
	}
	return "", value
}
