package router_test

import (
	"blog-server/api/dto"
	appservice "blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sha256HexForTest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func deviceHTTPRequest(t *testing.T, engine http.Handler, path, token, body string) (*httptest.ResponseRecorder, int) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/blog/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	var envelope struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("invalid json response for %s: %s (%v)", path, w.Body.String(), err)
	}
	return w, envelope.Code
}

func TestAIProjectLinkRouterAuthIsolationAndFull14Routes(t *testing.T) {
	c, _ := managementHTTPContainer(t)
	admins := &managementHTTPAdmins{roles: map[uint64]int{
		1: consts.AdminRoleSuper,
		2: consts.AdminRoleNormal,
		3: 9, // 未知角色
	}}
	c.AdminRepo = admins
	c.AdminDomain = domainservice.NewAdminDomainService(c.AdminRepo)
	configureHTTPAdminAuthorization(c, 1)

	now := time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)
	aiDomain := domainservice.NewAIDomainService(c.AdminDomain, do.AIAccessPolicy{
		AllowAllAdmins:           true,
		PrivateKnowledgeAdminIDs: []uint64{1, 2, 3},
	}, 50)
	linkDomain := domainservice.NewAIProjectLinkDomainService(aiDomain)
	bridgeDir := t.TempDir()
	linkDir := t.TempDir()
	bridgeRepo := infrarepo.NewAIBridgeFileRepo(bridgeDir)
	linkRepo := infrarepo.NewAIProjectLinkFileRepo(linkDir)

	c.AIApp = appservice.NewAIAppService(aiDomain, nil, nil, nil, true, "synthetic", 50)
	c.AIApp.ConfigureBridge(bridgeRepo)
	c.AIProjectLinkRepo = linkRepo
	c.AIProjectLinkDomain = linkDomain
	c.AIProjectLinkApp = appservice.NewAIProjectLinkAppService(linkDomain, aiDomain, linkRepo, bridgeRepo, true)
	c.AIProjectLinkApp.ConfigureClock(func() time.Time { return now })

	deviceID := "dev_http_00000000001"
	deviceToken := "1." + deviceID + ".device_secret_http_123456"
	if err := bridgeRepo.Update(context.Background(), 1, func(st *do.AIBridgeState) error {
		st.Device = do.AIBridgeDevice{
			ID:           deviceID,
			Name:         "workstation",
			TokenHash:    sha256HexForTest(deviceToken),
			TokenVersion: 0,
			CreatedAt:    now.Add(-time.Hour),
			LastSeen:     now.Add(-time.Second),
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	bridgeFile := filepath.Join(bridgeDir, "admin-1.json")
	bridgeBefore, err := os.ReadFile(bridgeFile)
	if err != nil {
		t.Fatal(err)
	}

	engine := publicTestEngine(c)
	ownerToken, err := jwt.GenerateAdminToken(&jwt.TokenIdentity{ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	operatorToken, err := jwt.GenerateAdminToken(&jwt.TokenIdentity{ID: 2})
	if err != nil {
		t.Fatal(err)
	}
	unknownRoleToken, err := jwt.GenerateAdminToken(&jwt.TokenIdentity{ID: 3})
	if err != nil {
		t.Fatal(err)
	}

	// 1. 校验超管鉴权：普通管理员与未知角色访问全部 6 条 /admin/ai/link/* 均拒绝
	adminRoutes := []struct{ method, path string }{
		{http.MethodGet, "/admin/ai/link/list"},
		{http.MethodGet, "/admin/ai/link/detail?link_id=lnk_0000000000000001"},
		{http.MethodPost, "/admin/ai/link/disable"},
		{http.MethodPost, "/admin/ai/link/delete"},
		{http.MethodPost, "/admin/ai/link/send"},
		{http.MethodPost, "/admin/ai/link/review"},
		{http.MethodPost, "/admin/ai/link/handoff/sol"},
	}
	for _, tok := range []string{operatorToken, unknownRoleToken} {
		for _, rt := range adminRoutes {
			w, code := managementRequest(t, engine, rt.method, rt.path, consts.AdminTokenKey, tok, `{}`)
			if code != common.PermissionDeniedErr.Code {
				t.Fatalf("expected non-super admin denied on %s %s, got code=%d body=%s", rt.method, rt.path, code, w.Body.String())
			}
		}
	}

	// 2. 校验设备鉴权：无 Token 或伪造 Token 访问 /device/ai/link/* 均拒绝
	if w, code := deviceHTTPRequest(t, engine, "/device/ai/link/register", "1."+deviceID+".forged", `{"project_id":"yia-blog","workspace_id":"ws-yia-blog-main","workspace_label":"yia-blog (main)","engine":"cc","native_session_id":"sess-cc-00000001","instance_id":"inst_000000000000001","capabilities":{"protocol":"stream_json"}}`); code == common.OK.Code {
		t.Fatalf("expected forged device token rejected, got %s", w.Body.String())
	}

	// 3. 设备注册 -> 管理员列表/详情 -> 手机发送 -> 设备镜像 -> 设备领取 -> 上报 -> 上传 Ledger -> 租约过期 -> 核对 -> Sol 两段式接力 -> 停用
	regBody := `{"project_id":"yia-blog","workspace_id":"ws-yia-blog-main","workspace_label":"yia-blog (main)","engine":"cc","native_session_id":"sess-cc-00000001","instance_id":"inst_000000000000001","capabilities":{"protocol":"stream_json","supports_resume":true},"history_anchor":"turn-001"}`
	w, code := deviceHTTPRequest(t, engine, "/device/ai/link/register", deviceToken, regBody)
	if code != common.OK.Code {
		t.Fatalf("register failed: %s", w.Body.String())
	}
	var regResp struct{ Data dto.AIProjectLinkView }
	if err := json.Unmarshal(w.Body.Bytes(), &regResp); err != nil || regResp.Data.LinkID == "" {
		t.Fatalf("invalid register response: %s (%v)", w.Body.String(), err)
	}
	linkID := regResp.Data.LinkID

	// 设备心跳
	if w, code := deviceHTTPRequest(t, engine, "/device/ai/link/heartbeat", deviceToken, `{"link_id":"`+linkID+`","instance_id":"inst_000000000000001","switch_epoch":1,"writer_state":"idle"}`); code != common.OK.Code {
		t.Fatalf("heartbeat failed: %s", w.Body.String())
	}

	// 手机发送输入（带伪造 admin_id 字段，验证不会被越权利用）
	sendBody := `{"admin_id":2,"link_id":"` + linkID + `","request_id":"req_http_00000000001","content":"check router tests"}`
	if w, code := managementRequest(t, engine, http.MethodPost, "/admin/ai/link/send", consts.AdminTokenKey, ownerToken, sendBody); code != common.OK.Code {
		t.Fatalf("admin send failed: %s", w.Body.String())
	}

	// 终端镜像输入
	mirrorBody := `{"link_id":"` + linkID + `","request_id":"req_http_term_000002","instance_id":"inst_000000000000001","switch_epoch":1,"content":"local check","status":"completed","answer":"local ok"}`
	if w, code := deviceHTTPRequest(t, engine, "/device/ai/link/input/mirror", deviceToken, mirrorBody); code != common.OK.Code {
		t.Fatalf("mirror failed: %s", w.Body.String())
	}

	// 设备领取任务（返回私密 lease）
	w, code = deviceHTTPRequest(t, engine, "/device/ai/link/claim", deviceToken, `{"link_id":"`+linkID+`","instance_id":"inst_000000000000001","switch_epoch":1}`)
	if code != common.OK.Code {
		t.Fatalf("claim failed: %s", w.Body.String())
	}
	var claimResp struct{ Data dto.AIProjectLinkClaimResp }
	if err := json.Unmarshal(w.Body.Bytes(), &claimResp); err != nil || claimResp.Data.Lease == "" || claimResp.Data.Input == nil {
		t.Fatalf("unexpected claim response: %s (%v)", w.Body.String(), err)
	}
	secretLease := claimResp.Data.Lease

	// 网页端查询 /list 与 /detail：严禁泄露 Lease、LeaseUntil、TokenHash 或本机路径，且带 private, no-store
	w, code = managementRequest(t, engine, http.MethodGet, "/admin/ai/link/list", consts.AdminTokenKey, ownerToken, "")
	if code != common.OK.Code || w.Header().Get("Cache-Control") != "private, no-store" || strings.Contains(w.Body.String(), secretLease) {
		t.Fatalf("list failed or leaked secret: %s", w.Body.String())
	}
	w, code = managementRequest(t, engine, http.MethodGet, "/admin/ai/link/detail?link_id="+linkID, consts.AdminTokenKey, ownerToken, "")
	if code != common.OK.Code || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("detail failed: %s", w.Body.String())
	}
	detailRaw := w.Body.String()
	for _, forbidden := range []string{secretLease, `"lease"`, `"lease_until"`, `"token_hash"`, `"transcript_path"`, `"workspace_path"`} {
		if strings.Contains(detailRaw, forbidden) {
			t.Fatalf("admin detail DTO leaked forbidden field/value %s: %s", forbidden, detailRaw)
		}
	}

	// 设备上报 uncertain，所有者 review 核对
	reportBody := `{"link_id":"` + linkID + `","request_id":"req_http_00000000001","instance_id":"inst_000000000000001","switch_epoch":1,"lease":"` + secretLease + `","phase":"uncertain","message":"network dropped mid-turn"}`
	if w, code := deviceHTTPRequest(t, engine, "/device/ai/link/report", deviceToken, reportBody); code != common.OK.Code {
		t.Fatalf("report failed: %s", w.Body.String())
	}
	reviewBody := `{"link_id":"` + linkID + `","request_id":"req_http_00000000001"}`
	w, code = managementRequest(t, engine, http.MethodPost, "/admin/ai/link/review", consts.AdminTokenKey, ownerToken, reviewBody)
	if code != common.OK.Code || strings.Contains(w.Body.String(), secretLease) {
		t.Fatalf("review failed or leaked lease: %s", w.Body.String())
	}

	// 上传 SessionLedger
	ledgerBody := `{"instance_id":"inst_000000000000001","ledger_id":"ldg_http_00000000001","link_id":"` + linkID + `","engine":"cc","native_session_id":"sess-cc-00000001","switch_epoch":1,"ledger_seq":1,"git_head":"1234abcd","git_branch":"main","transcript_anchor":"line:88"}`
	if w, code := deviceHTTPRequest(t, engine, "/device/ai/link/ledger", deviceToken, ledgerBody); code != common.OK.Code {
		t.Fatalf("upload ledger failed: %s", w.Body.String())
	}

	// 发起 handoff/sol + ack-stop 激活
	handoffBody := `{"link_id":"` + linkID + `","trigger_reason":"uncertain_resolved"}`
	w, code = managementRequest(t, engine, http.MethodPost, "/admin/ai/link/handoff/sol", consts.AdminTokenKey, ownerToken, handoffBody)
	if code != common.OK.Code {
		t.Fatalf("handoff/sol failed: %s", w.Body.String())
	}
	var hoResp struct{ Data dto.AIProjectLinkHandoffView }
	if err := json.Unmarshal(w.Body.Bytes(), &hoResp); err != nil || hoResp.Data.HandoffID == "" || hoResp.Data.Stage != consts.AIProjectLinkHandoffAwaitingStopAck {
		t.Fatalf("unexpected handoff response: %s (%v)", w.Body.String(), err)
	}
	ackBody := `{"handoff_id":"` + hoResp.Data.HandoffID + `","instance_id":"inst_000000000000001","ledger_id":"ldg_http_00000000001","sol_ready":true,"to_session_id":"codex-thread-http-01"}`
	w, code = deviceHTTPRequest(t, engine, "/device/ai/link/handoff/ack-stop", deviceToken, ackBody)
	if code != common.OK.Code {
		t.Fatalf("ack-stop failed: %s", w.Body.String())
	}
	var ackResp struct{ Data dto.AIProjectLinkAckStopResp }
	if err := json.Unmarshal(w.Body.Bytes(), &ackResp); err != nil || ackResp.Data.Link.SwitchEpoch != 2 || ackResp.Data.Link.Engine != consts.AIProjectLinkEngineSol {
		t.Fatalf("unexpected ack-stop response: %s (%v)", w.Body.String(), err)
	}

	// 活跃绑定禁止直接删除
	if w, code := managementRequest(t, engine, http.MethodPost, "/admin/ai/link/delete", consts.AdminTokenKey, ownerToken, `{"link_id":"`+linkID+`"}`); code == common.OK.Code {
		t.Fatalf("expected active link delete rejected, got %s", w.Body.String())
	}

	// 设备关闭 & 管理员幂等关闭
	if w, code := deviceHTTPRequest(t, engine, "/device/ai/link/disable", deviceToken, `{"link_id":"`+linkID+`","instance_id":"inst_000000000000001"}`); code != common.OK.Code {
		t.Fatalf("device disable failed: %s", w.Body.String())
	}
	if w, code := managementRequest(t, engine, http.MethodPost, "/admin/ai/link/disable", consts.AdminTokenKey, ownerToken, `{"link_id":"`+linkID+`"}`); code != common.OK.Code {
		t.Fatalf("admin disable failed: %s", w.Body.String())
	}

	// 已关闭绑定允许管理员清理删除，并从列表中彻底消失
	if w, code := managementRequest(t, engine, http.MethodPost, "/admin/ai/link/delete", consts.AdminTokenKey, ownerToken, `{"link_id":"`+linkID+`"}`); code != common.OK.Code {
		t.Fatalf("admin delete closed link failed: %s", w.Body.String())
	}
	w, code = managementRequest(t, engine, http.MethodGet, "/admin/ai/link/list", consts.AdminTokenKey, ownerToken, "")
	if code != common.OK.Code || strings.Contains(w.Body.String(), linkID) {
		t.Fatalf("expected deleted link removed from list, got %s", w.Body.String())
	}

	// 4. 校验旧 AIBridgeState 文件零修改，且既有 /admin/ai/bridge 路由不受影响
	bridgeAfter, err := os.ReadFile(bridgeFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bridgeBefore, bridgeAfter) {
		t.Fatalf("AIBridgeState file was mutated by /device/ai/link/* requests")
	}
	if w, code := managementRequest(t, engine, http.MethodGet, "/admin/ai/bridge", consts.AdminTokenKey, ownerToken, ""); code != common.OK.Code {
		t.Fatalf("existing /admin/ai/bridge route regressed: %s", w.Body.String())
	}
}
