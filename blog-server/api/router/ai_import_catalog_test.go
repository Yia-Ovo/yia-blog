package router_test

import (
	"blog-server/api/dto"
	appservice "blog-server/app/service"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

func unarchivedImportFlag() *bool { active := false; return &active }

func TestBridgeArchiveCatalogHTTPFalseIsValidAndDeviceAuthIsRequired(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	c.AdminRepo = &attachmentHTTPAdmins{}
	c.AdminDomain = domainservice.NewAdminDomainService(c.AdminRepo)
	configureHTTPAdminAuthorization(c, 1)
	domain := domainservice.NewAIDomainService(c.AdminDomain, do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	c.AIApp = appservice.NewAIAppService(domain, nil, nil, nil, true, "", 50, infrarepo.NewAIImportFileRepo(t.TempDir()))
	c.AIApp.ConfigureBridge(infrarepo.NewAIBridgeFileRepo(t.TempDir()))
	ctx := context.Background()
	pair, err := c.AIApp.PairBridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	device, err := c.AIApp.RegisterBridge(ctx, pair.Code, "测试电脑")
	if err != nil {
		t.Fatal(err)
	}
	engine := publicTestEngine(c)
	call := func(route, token string, body any) (int, json.RawMessage) {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest("POST", "/api/blog/v1/device/ai/"+route, bytes.NewReader(data))
		request.Header.Set("Content-Type", "application/json")
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		var result struct {
			Code int             `json:"code"`
			Data json.RawMessage `json:"data"`
		}
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil {
			t.Fatalf("invalid envelope: %d %s", response.Code, response.Body.String())
		}
		return result.Code, result.Data
	}
	code, data := call("heartbeat", device.Token, map[string]any{})
	var capabilities dto.AIBridgeCapabilities
	if code != 200 || json.Unmarshal(data, &capabilities) != nil || !capabilities.ArchiveCatalog || !capabilities.OfflineHistory {
		t.Fatal("archive capability missing")
	}
	now := time.Now()
	body := map[string]any{"observed_at": now, "entries": []map[string]any{{"id": "catalog-http-00001", "archived": false}}}
	if code, _ := call("catalog", device.Token, body); code != 200 {
		t.Fatal("false archive status rejected")
	}
	if code, _ := call("catalog", "wrong-token", body); code == 200 {
		t.Fatal("forged device accepted")
	}
	body["entries"] = []map[string]any{{"id": "catalog-http-00001"}}
	if code, _ := call("catalog", device.Token, body); code == 200 {
		t.Fatal("missing archive status accepted")
	}
}
