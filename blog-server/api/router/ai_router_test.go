package router_test

import (
	"blog-server/api/dto"
	appservice "blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/ioc"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAIEndpointsRequireAdminAuthentication(t *testing.T) {
	engine := publicTestEngine(&ioc.Container{AIApp: appservice.NewAIAppService(nil, nil, nil, nil, false, "", 50)})
	for _, path := range []string{"/overview", "/conversation?id=conversation-00001", "/imports", "/import?id=import-00000000001", "/send", "/memory", "/delete", "/import", "/workspace", "/job", "/job/publish"} {
		for _, ordinaryUser := range []bool{false, true} {
			method := "GET"
			if path == "/send" || path == "/memory" || path == "/delete" || path == "/import" || path == "/job" || path == "/job/publish" {
				method = "POST"
			}
			request := httptest.NewRequest(method, "/api/blog/v1/admin/ai"+path, strings.NewReader(`{}`))
			if ordinaryUser {
				request.Header.Set("Authorization", "Bearer ordinary-user-token")
			}
			response := httptest.NewRecorder()
			engine.ServeHTTP(response, request)
			if !strings.Contains(response.Body.String(), `"code":11009`) {
				t.Fatalf("unprotected AI path %s: %s", path, response.Body.String())
			}
		}
	}
}

func TestAIImportRoutesRejectAuthenticatedRegularAdmin(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	// 若路由漏挂超管中间件，禁用 App 将返回 503，从而与预期拒绝码区分。
	c.AIApp = appservice.NewAIAppService(nil, nil, nil, nil, false, "", 50)
	engine := publicTestEngine(c)
	token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 9})
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []struct{ method, path string }{{"GET", "/admin/ai/imports"}, {"GET", "/admin/ai/import?id=import-00000000001"}, {"POST", "/admin/ai/import"}, {"GET", "/admin/ai/workspace"}, {"POST", "/admin/ai/job"}, {"POST", "/admin/ai/job/publish"}} {
		w, code := managementRequest(t, engine, request.method, request.path, consts.AdminTokenKey, token, `{}`)
		if code != common.PermissionDeniedErr.Code {
			t.Fatalf("ordinary administrator passed super route: %s", w.Body.String())
		}
	}
}

func TestAIBridgeRoutesRejectAnonymousAndOrdinaryAdmin(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	c.AIApp = appservice.NewAIAppService(nil, nil, nil, nil, false, "", 50)
	engine := publicTestEngine(c)
	token, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 9})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/bridge", "/bridge/pair", "/bridge/revoke", "/bridge/review", "/bridge/send", "/bridge/attachment", "/bridge/attachment/preview", "/bridge/attachment/download"} {
		method := "POST"
		if path == "/bridge" {
			method = "GET"
		}
		for _, header := range []string{"", token} {
			w, code := managementRequest(t, engine, method, "/admin/ai"+path, consts.AdminTokenKey, header, `{}`)
			if (header != "" && code != common.PermissionDeniedErr.Code) || (header == "" && code != 401 && code != common.LoginNotLoginErr.Code) {
				t.Fatalf("bridge passed authentication: %s", w.Body.String())
			}
		}
	}
	for _, path := range []string{"heartbeat", "claim", "report", "sync", "attachment"} {
		w := httptest.NewRecorder()
		request := httptest.NewRequest("POST", "/api/blog/v1/device/ai/"+path, strings.NewReader(`{}`))
		engine.ServeHTTP(w, request)
		if strings.Contains(w.Body.String(), `"code":200`) {
			t.Fatalf("public device route accepted: %s", path)
		}
	}
}
