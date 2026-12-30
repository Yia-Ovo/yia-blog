package router_test

import (
	"blog-server/api/dto"
	appservice "blog-server/app/service"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBridgeAttachmentPreviewHTTPPrivateImageAndImportMessageMetadata(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	c.AdminRepo = &attachmentHTTPAdmins{}
	c.AdminDomain = domainservice.NewAdminDomainService(c.AdminRepo)
	configureHTTPAdminAuthorization(c, 1)
	domain := domainservice.NewAIDomainService(c.AdminDomain, do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	c.AIApp = appservice.NewAIAppService(domain, nil, nil, nil, true, "", 50, infrarepo.NewAIImportFileRepo(t.TempDir()))
	c.AIApp.ConfigureBridge(infrarepo.NewAIBridgeFileRepo(t.TempDir()))
	c.AIApp.ConfigureBridgeAttachments(infrarepo.NewAIBridgeAttachmentFileRepo(t.TempDir()))
	ctx := context.Background()
	pair, err := c.AIApp.PairBridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	device, err := c.AIApp.RegisterBridge(ctx, pair.Code, "test PC")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AIApp.BridgeHeartbeat(ctx, device.Token, true); err != nil {
		t.Fatal(err)
	}
	threadID := "thread-00000000001"
	if err := c.AIApp.SyncBridgeThread(ctx, device.Token, do.AIImportedThread{ID: threadID, Title: "original", Workspace: "yia-blog", UpdatedAt: time.Now(), Archived: unarchivedImportFlag(), CatalogUpdatedAt: time.Now(), Messages: []do.AIMessage{{ID: "existing", Role: "user", Content: "existing"}}}); err != nil {
		t.Fatal(err)
	}
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 640, 320))); err != nil {
		t.Fatal(err)
	}
	file, err := c.AIApp.UploadBridgeAttachment(ctx, appservice.AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-httpimg", ThreadID: threadID, Name: "sent.png", MediaType: "image/png", Data: imageBytes.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	job, err := c.AIApp.SendBridge(ctx, 1, "request-httpimage1", threadID, "sent image", []string{file.ID})
	if err != nil {
		t.Fatal(err)
	}
	engine := publicTestEngine(c)
	adminToken, err := jwt.GenerateAdminToken(&jwt.TokenIdentity{ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	// 同步消息的可选客户端标识走完整 Handler/App/Repo 路径；伪造展示元数据不能覆盖服务端附件。
	importBody, _ := json.Marshal(map[string]any{"id": threadID, "title": "original", "workspace": "yia-blog", "updated_at": time.Now(), "messages": []map[string]any{{"id": "native-user", "role": "user", "content": job.Content, "client_request_id": job.ID, "bridge_attachments": []map[string]any{{"id": "forged-file-00001", "name": "forged.png"}}}, {"id": "native-assistant", "role": "assistant", "content": "reply"}}})
	w, code := managementRequest(t, engine, "POST", "/device/ai/sync", "Authorization", device.Token, string(importBody))
	if code != 200 {
		t.Fatal("optional imported client ID rejected", w.Body.String())
	}
	w, code = managementRequest(t, engine, "GET", "/admin/ai/import?id="+threadID, consts.AdminTokenKey, adminToken, "")
	var imported struct{ Data dto.AIImportedThread }
	if err := json.Unmarshal(w.Body.Bytes(), &imported); err != nil || code != 200 || len(imported.Data.Messages) != 2 || imported.Data.Messages[0].ClientRequestID != job.ID || len(imported.Data.Messages[0].BridgeAttachments) != 1 || imported.Data.Messages[0].BridgeAttachments[0].ID != file.ID || len(imported.Data.Messages[1].BridgeAttachments) != 0 {
		t.Fatal("HTTP imported association/metadata failed", w.Body.String(), err)
	}
	for _, original := range []bool{false, true} {
		body, _ := json.Marshal(map[string]any{"thread_id": threadID, "attachment_id": file.ID, "original": original})
		request := httptest.NewRequest("POST", "/api/blog/v1/admin/ai/bridge/attachment/preview", bytes.NewReader(body))
		request.Header.Set("Admin-Authorization", "Bearer "+adminToken)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		if response.Code != 200 || response.Header().Get("Content-Type") != "image/png" || response.Header().Get("Cache-Control") != "private, no-store" || response.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(response.Header().Get("Content-Disposition"), "inline") {
			t.Fatal("private image headers", response.Header(), response.Body.String())
		}
		if original && !bytes.Equal(response.Body.Bytes(), imageBytes.Bytes()) {
			t.Fatal("HTTP original changed bytes")
		}
		if !original {
			config, _, err := image.DecodeConfig(bytes.NewReader(response.Body.Bytes()))
			if err != nil || config.Width != 320 || config.Height != 160 {
				t.Fatal("HTTP thumbnail", config, err)
			}
		}
	}
	displayBody, _ := json.Marshal(map[string]any{"thread_id": threadID, "attachment_id": file.ID, "original": false, "variant": "display"})
	displayReq := httptest.NewRequest("POST", "/api/blog/v1/admin/ai/bridge/attachment/preview", bytes.NewReader(displayBody))
	displayReq.Header.Set("Admin-Authorization", "Bearer "+adminToken)
	displayReq.Header.Set("Content-Type", "application/json")
	displayResp := httptest.NewRecorder()
	engine.ServeHTTP(displayResp, displayReq)
	if displayResp.Code != 200 || (displayResp.Header().Get("Content-Type") != "image/png" && displayResp.Header().Get("Content-Type") != "image/jpeg") || displayResp.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal("HTTP display preview failed", displayResp.Code, displayResp.Header())
	}
	for _, badBody := range []string{`{"thread_id":"thread-other-00001","attachment_id":"` + file.ID + `"}`, `{"thread_id":"` + threadID + `","attachment_id":"attachment-other1"}`, `{}`, `{"thread_id":"` + threadID + `","attachment_id":"` + file.ID + `","original":"yes"}`, `{"thread_id":"` + threadID + `","attachment_id":"` + file.ID + `","variant":"evil"}`} {
		w, code := managementRequest(t, engine, "POST", "/admin/ai/bridge/attachment/preview", consts.AdminTokenKey, adminToken, badBody)
		if code == 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("invalid preview did not return private safe JSON error", w.Body.String())
		}
	}
}
