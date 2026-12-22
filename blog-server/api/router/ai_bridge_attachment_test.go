package router_test

import (
	"blog-server/api/dto"
	appservice "blog-server/app/service"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"blog-server/infra/model"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type attachmentHTTPAdmins struct{ repo.AdminMysqlRepo }

func (*attachmentHTTPAdmins) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	role := consts.AdminRoleNormal
	if id == 1 {
		role = consts.AdminRoleSuper
	}
	return &model.AdminModel{ID: id, Role: role, Status: consts.AdminStatusEnabled}, nil
}

func TestBridgeAttachmentHTTPMultipartBinaryAndLegacyClaim(t *testing.T) {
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
	if err := c.AIApp.SyncBridgeThread(ctx, device.Token, do.AIImportedThread{ID: threadID, Title: "original", Workspace: "yia-blog", UpdatedAt: time.Now(), Archived: unarchivedImportFlag(), CatalogUpdatedAt: time.Now(), Messages: []do.AIMessage{{ID: "u1", Role: "user", Content: "existing"}}}); err != nil {
		t.Fatal(err)
	}
	engine := publicTestEngine(c)
	adminToken, err := jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	data := []byte{0, 255, 42, 1}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("id", "attachment-http01")
	form.WriteField("thread_id", threadID)
	part, err := form.CreateFormFile("file", "原文件.docx")
	if err != nil {
		t.Fatal(err)
	}
	part.Write(data)
	form.Close()
	request := httptest.NewRequest("POST", "/api/blog/v1/admin/ai/bridge/attachment", &body)
	request.Header.Set("Admin-Authorization", "Bearer "+adminToken)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	var uploaded struct {
		Code int
		Data dto.AIBridgeAttachment
	}
	if err := json.Unmarshal(response.Body.Bytes(), &uploaded); err != nil || uploaded.Code != 200 || uploaded.Data.Size != int64(len(data)) || uploaded.Data.Name != "原文件.docx" {
		t.Fatalf("upload response=%s err=%v", response.Body.String(), err)
	}
	w, code := managementRequest(t, engine, "POST", "/admin/ai/bridge/send", consts.AdminTokenKey, adminToken, `{"id":"request-http-00001","thread_id":"`+threadID+`","attachment_ids":["`+uploaded.Data.ID+`"]}`)
	if code != 200 {
		t.Fatal("attachment-only message rejected", w.Body.String())
	}
	w, code = managementRequest(t, engine, "POST", "/device/ai/claim", "Authorization", device.Token, `{}`)
	if code != 200 || !strings.Contains(w.Body.String(), `"data":null`) {
		t.Fatal("legacy claim received attachment", w.Body.String())
	}
	w, code = managementRequest(t, engine, "POST", "/device/ai/claim", "Authorization", device.Token, `{"supports_attachments":true}`)
	var claimed struct{ Data dto.AIBridgeClaim }
	if err := json.Unmarshal(w.Body.Bytes(), &claimed); err != nil || code != 200 || claimed.Data.Lease == "" {
		t.Fatal("capable claim failed", w.Body.String())
	}
	downloadBody, _ := json.Marshal(map[string]string{"job_id": claimed.Data.Job.ID, "attachment_id": uploaded.Data.ID, "lease": claimed.Data.Lease})
	for _, token := range []string{device.Token + "bad", device.Token} {
		request := httptest.NewRequest("POST", "/api/blog/v1/device/ai/attachment", bytes.NewReader(downloadBody))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		if token != device.Token {
			if !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") || strings.Contains(response.Body.String(), `"code":200`) {
				t.Fatal("bad device was served binary")
			}
		} else if !bytes.Equal(response.Body.Bytes(), data) || response.Header().Get("Content-Type") != "application/octet-stream" || response.Header().Get("X-Content-SHA256") != uploaded.Data.SHA256 || response.Header().Get("X-Content-Type-Options") != "nosniff" || response.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("download changed bytes/headers: %s", response.Body.String())
		}
	}
	// 设备端分片下载与心跳能力声明。
	w, code = managementRequest(t, engine, "POST", "/device/ai/heartbeat", "Authorization", device.Token, `{"supports_attachments":true}`)
	if code != 200 || !strings.Contains(w.Body.String(), `"chunked_attachments":true`) {
		t.Fatalf("heartbeat missing chunked_attachments capability: %s", w.Body.String())
	}
	var assembled bytes.Buffer
	for offset := 0; offset < len(data); offset += 2 {
		chunkBody, _ := json.Marshal(map[string]any{"job_id": claimed.Data.Job.ID, "attachment_id": uploaded.Data.ID, "lease": claimed.Data.Lease, "offset": offset, "limit": 2})
		req := httptest.NewRequest("POST", "/api/blog/v1/device/ai/attachment", bytes.NewReader(chunkBody))
		req.Header.Set("Authorization", "Bearer "+device.Token)
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		engine.ServeHTTP(resp, req)
		if resp.Code != 200 || resp.Header().Get("Content-Type") != "application/octet-stream" || resp.Header().Get("X-Attachment-Size") != "4" {
			t.Fatalf("device chunk failed: %d %s", resp.Code, resp.Body.String())
		}
		assembled.Write(resp.Body.Bytes())
	}
	if !bytes.Equal(assembled.Bytes(), data) {
		t.Fatalf("assembled device chunks mismatch: %v", assembled.Bytes())
	}
	// 网页超管原文件分片下载（不依赖电脑在线或任务租约）。
	var adminAssembled bytes.Buffer
	for offset := 0; offset < len(data); offset += 2 {
		chunkBody, _ := json.Marshal(map[string]any{"thread_id": threadID, "attachment_id": uploaded.Data.ID, "offset": offset, "limit": 2})
		req := httptest.NewRequest("POST", "/api/blog/v1/admin/ai/bridge/attachment/download", bytes.NewReader(chunkBody))
		req.Header.Set("Admin-Authorization", "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		resp := httptest.NewRecorder()
		engine.ServeHTTP(resp, req)
		if resp.Code != 200 || resp.Header().Get("Content-Type") != "application/octet-stream" || resp.Header().Get("Cache-Control") != "private, no-store" || resp.Header().Get("X-Content-Type-Options") != "nosniff" || resp.Header().Get("X-Content-SHA256") != uploaded.Data.SHA256 || !strings.HasPrefix(resp.Header().Get("Content-Disposition"), "attachment") {
			t.Fatalf("admin download chunk failed: %d %v %s", resp.Code, resp.Header(), resp.Body.String())
		}
		adminAssembled.Write(resp.Body.Bytes())
	}
	if !bytes.Equal(adminAssembled.Bytes(), data) {
		t.Fatalf("assembled admin chunks mismatch: %v", adminAssembled.Bytes())
	}
	for _, bad := range []string{`{"thread_id":"` + threadID + `","attachment_id":"` + uploaded.Data.ID + `","offset":4,"limit":2}`, `{"thread_id":"thread-other-00001","attachment_id":"` + uploaded.Data.ID + `"}`} {
		w, code := managementRequest(t, engine, "POST", "/admin/ai/bridge/attachment/download", consts.AdminTokenKey, adminToken, bad)
		if code == 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("invalid admin download accepted: %s", w.Body.String())
		}
	}
}
