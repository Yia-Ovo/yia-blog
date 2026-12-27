package router

import (
	appservice "blog-server/app/service"
	"blog-server/ioc"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCloudChatDeviceEndpointsFailClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	r := &Router{c: &ioc.Container{AIApp: &appservice.AIAppService{}}}
	r.aiRouter(engine.Group("/api/blog/v1"))
	registered := map[string]bool{}
	for _, route := range engine.Routes() {
		registered[route.Method+" "+route.Path] = true
	}
	for _, path := range []string{"POST /api/blog/v1/admin/ai/chat/open", "POST /api/blog/v1/admin/ai/chat/model", "POST /api/blog/v1/device/ai/chat/open", "POST /api/blog/v1/device/ai/chat/model", "POST /api/blog/v1/device/ai/chat/send", "GET /api/blog/v1/device/ai/chat/conversation"} {
		if !registered[path] {
			t.Fatal("missing cloud route:", path)
		}
	}
	for _, path := range []string{"/chat/open", "/chat/model", "/chat/send", "/chat/conversation?origin_link_id=cloud_source_link0001&id=cloud_conversation01", "/chat/events?origin_link_id=cloud_source_link0001&id=cloud_conversation01"} {
		method := http.MethodPost
		if strings.Contains(path, "?") {
			method = http.MethodGet
		}
		req := httptest.NewRequest(method, "/api/blog/v1/device/ai"+path, strings.NewReader(`{"origin_link_id":"cloud_source_link0001","conversation_id":"cloud_conversation01","model_key":"sol","request_id":"cloud_request_00001","content":"test"}`))
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		engine.ServeHTTP(resp, req)
		var body struct {
			Code int `json:"code"`
			Data any `json:"data"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if resp.Code != 200 || body.Code == 200 || body.Data != nil || !strings.Contains(resp.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("device operation bypassed auth: %s %s", path, resp.Body.String())
		}
	}
}
