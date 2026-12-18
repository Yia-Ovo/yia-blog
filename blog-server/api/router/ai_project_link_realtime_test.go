package router_test

import (
	"blog-server/api/dto"
	"blog-server/api/router"
	appservice "blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/jwt"
	"blog-server/config"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"blog-server/infra/model"
	infrarepo "blog-server/infra/repo"
	"blog-server/middleware"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// 真实 HTTP/WS/SSE 夹具仍使用 M1 的管理员替身与独立文件仓储，无外部模型或数据库。
type projectLinkRealtimeHTTPFixture struct {
	server       *httptest.Server
	client       *http.Client
	deviceToken  string
	ownerToken   string
	otherToken   string
	linkID       string
	instanceID   string
	bridgeFile   string
	bridgeBefore []byte
	clock        atomic.Int64
	redis        *projectLinkRealtimeHTTPAdminRedis
	admins       *projectLinkRealtimeHTTPAdmins
	linkReads    *projectLinkRealtimeCountingRepo
	app          *appservice.AIProjectLinkAppService
}

type projectLinkRealtimeHTTPAdminRedis struct {
	repo.AdminRedisRepo
	checks      atomic.Int64
	online      atomic.Bool
	blacklisted atomic.Bool
	failed      atomic.Bool
}

func (r *projectLinkRealtimeHTTPAdminRedis) IsAdminOnlineToken(context.Context, uint64, string) (bool, error) {
	r.checks.Add(1)
	if r.failed.Load() {
		return false, errors.New("synthetic Redis unavailable")
	}
	return r.online.Load(), nil
}

func (r *projectLinkRealtimeHTTPAdminRedis) IsAdminTokenBlacklisted(context.Context, string) (bool, error) {
	if r.failed.Load() {
		return false, errors.New("synthetic Redis unavailable")
	}
	return r.blacklisted.Load(), nil
}

type projectLinkRealtimeHTTPAdmins struct {
	repo.AdminMysqlRepo
	base    *managementHTTPAdmins
	version atomic.Uint64
}

func (r *projectLinkRealtimeHTTPAdmins) FindAdminByID(ctx context.Context, id uint64) (*model.AdminModel, error) {
	admin, err := r.base.FindAdminByID(ctx, id)
	if admin != nil && id == 1 {
		admin.TokenVersion = r.version.Load()
	}
	return admin, err
}

func newProjectLinkRealtimeHTTPFixture(t *testing.T, withHub bool, window ...time.Duration) *projectLinkRealtimeHTTPFixture {
	t.Helper()
	c, _ := managementHTTPContainer(t)
	admins := &projectLinkRealtimeHTTPAdmins{base: &managementHTTPAdmins{roles: map[uint64]int{1: consts.AdminRoleSuper, 2: consts.AdminRoleNormal}}}
	c.AdminRepo = admins
	redis := &projectLinkRealtimeHTTPAdminRedis{}
	redis.online.Store(true)
	c.AdminRedis = redis
	c.AdminDomain = domainservice.NewAdminDomainService(c.AdminRepo)
	configureHTTPAdminAuthorization(c, 1)
	aiDomain := domainservice.NewAIDomainService(c.AdminDomain, do.AIAccessPolicy{
		AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1, 2},
	}, 50)
	linkDomain := domainservice.NewAIProjectLinkDomainService(aiDomain)
	bridgeDir := t.TempDir()
	bridgeRepo := infrarepo.NewAIBridgeFileRepo(bridgeDir)
	linkRepo := &projectLinkRealtimeCountingRepo{AIProjectLinkRepo: infrarepo.NewAIProjectLinkFileRepo(t.TempDir())}
	f := &projectLinkRealtimeHTTPFixture{
		deviceToken: "1.dev_realtime_0000001.synthetic_device_secret_123456",
		instanceID:  "inst_realtime_0000001",
		bridgeFile:  filepath.Join(bridgeDir, "admin-1.json"),
		client:      &http.Client{Transport: &http.Transport{DisableCompression: true}},
		redis:       redis,
		admins:      admins,
	}
	f.clock.Store(time.Now().UTC().UnixNano())
	now := time.Unix(0, f.clock.Load()).UTC()
	if err := bridgeRepo.Update(context.Background(), 1, func(st *do.AIBridgeState) error {
		st.Device = do.AIBridgeDevice{ID: "dev_realtime_0000001", Name: "synthetic desktop",
			TokenHash: sha256HexForTest(f.deviceToken), TokenVersion: 0, CreatedAt: now, LastSeen: now}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var err error
	f.bridgeBefore, err = os.ReadFile(f.bridgeFile)
	if err != nil {
		t.Fatal(err)
	}
	c.AIApp = appservice.NewAIAppService(aiDomain, nil, nil, nil, true, "synthetic", 50)
	c.AIApp.ConfigureBridge(bridgeRepo)
	c.AIProjectLinkRepo = linkRepo
	c.AIProjectLinkDomain = linkDomain
	c.AIProjectLinkApp = appservice.NewAIProjectLinkAppService(linkDomain, aiDomain, linkRepo, bridgeRepo, true)
	f.linkReads = linkRepo
	f.app = c.AIProjectLinkApp
	interval := time.Duration(0)
	if len(window) > 0 {
		interval = window[0]
	}
	c.AIProjectLinkApp.ConfigureRealtimeRecheckInterval(interval)
	c.AIProjectLinkApp.ConfigureClock(func() time.Time { return time.Unix(0, f.clock.Load()).UTC() })
	if withHub {
		c.AIProjectLinkApp.ConfigureRealtimeHub(infrarepo.NewAIProjectLinkRealtimeHub())
	}
	conf := &config.GlobalConfig{}
	conf.Gin.Gzip = config.GzipConfig{EnableGzip: true, MinSize: 1024}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(gin.RecoveryWithWriter(io.Discard), middleware.CustomGzipMiddleware(conf))
	router.NewRouter(conf, c, func() error { return nil }).Register(engine)
	f.server = httptest.NewServer(engine)
	t.Cleanup(f.server.Close)
	t.Cleanup(f.client.CloseIdleConnections)
	f.ownerToken, err = jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	f.otherToken, err = jwt.GenerateAdminToken(&dto.AdminBaseDTO{ID: 2})
	if err != nil {
		t.Fatal(err)
	}
	body, code := f.request(t, http.MethodPost, "/device/ai/link/register", f.deviceToken, map[string]any{
		"project_id": "yia-blog", "workspace_id": "ws_realtime_main", "workspace_label": "yia-blog main",
		"engine": "cc", "native_session_id": "sess_realtime_cc_0001", "instance_id": f.instanceID,
		"capabilities": map[string]any{"protocol": "stream_json", "supports_resume": true, "supports_remote_approval": true},
	})
	if code != common.OK.Code {
		t.Fatalf("register code=%d: %s", code, body)
	}
	var result struct{ Data dto.AIProjectLinkView }
	if err := json.Unmarshal(body, &result); err != nil || result.Data.LinkID == "" {
		t.Fatalf("invalid register response: %s (%v)", body, err)
	}
	f.linkID = result.Data.LinkID
	return f
}

func (f *projectLinkRealtimeHTTPFixture) request(t *testing.T, method, path, token string, value any) ([]byte, int) {
	t.Helper()
	var data []byte
	if value != nil {
		var err error
		data, err = json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, f.server.URL+"/api/blog/v1"+path, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(path, "/admin/") {
		req.Header.Set(consts.AdminTokenKey, "Bearer "+token)
	} else {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct{ Code int }
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &envelope) != nil {
		t.Fatalf("unexpected HTTP envelope status=%d body=%s", resp.StatusCode, body)
	}
	return body, envelope.Code
}

func (f *projectLinkRealtimeHTTPFixture) claim(t *testing.T, requestID string) string {
	t.Helper()
	if body, code := f.request(t, http.MethodPost, "/admin/ai/link/send", f.ownerToken,
		map[string]any{"link_id": f.linkID, "request_id": requestID, "content": "synthetic project question"}); code != common.OK.Code {
		t.Fatalf("send: %s", body)
	}
	body, code := f.request(t, http.MethodPost, "/device/ai/link/claim", f.deviceToken,
		map[string]any{"link_id": f.linkID, "instance_id": f.instanceID, "switch_epoch": 1})
	var claim struct{ Data dto.AIProjectLinkClaimResp }
	if code != common.OK.Code || json.Unmarshal(body, &claim) != nil || claim.Data.Lease == "" {
		t.Fatalf("claim: %s", body)
	}
	return claim.Data.Lease
}

type projectLinkSSEEvent struct {
	name string
	data []byte
}

type projectLinkSSEReader struct {
	events chan projectLinkSSEEvent
	errors chan error
	done   chan struct{}
}

func (f *projectLinkRealtimeHTTPFixture) subscribe(t *testing.T) *projectLinkSSEReader {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		f.server.URL+"/api/blog/v1/admin/ai/link/events?link_id="+url.QueryEscape(f.linkID), nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(consts.AdminTokenKey, "Bearer "+f.ownerToken)
	req.Header.Set("Accept-Encoding", "gzip")
	// 若 gzip 或 SSE 首帧没有刷新，独立超时使真实 HTTP 测试失败而不永久挂起。
	timer := time.AfterFunc(3*time.Second, cancel)
	resp, err := f.client.Do(req)
	timer.Stop()
	if err != nil {
		t.Fatalf("SSE headers were not flushed: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") || resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("SSE negotiation status=%d headers=%v", resp.StatusCode, resp.Header)
	}
	for _, want := range []string{"no-cache", "no-store", "no-transform"} {
		if !strings.Contains(resp.Header.Get("Cache-Control"), want) {
			t.Fatalf("SSE missing cache directive %s", want)
		}
	}
	if resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatal("SSE proxy buffering not disabled")
	}
	reader := &projectLinkSSEReader{events: make(chan projectLinkSSEEvent, 64), errors: make(chan error, 1), done: make(chan struct{})}
	go func() {
		defer close(reader.done)
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 4096), 256<<10)
		current := projectLinkSSEEvent{}
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if current.name != "" || len(current.data) != 0 {
					select {
					case reader.events <- current:
					case <-ctx.Done():
						return
					}
				}
				current = projectLinkSSEEvent{}
			} else if strings.HasPrefix(line, "event:") {
				current.name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			} else if strings.HasPrefix(line, "data:") {
				if len(current.data) != 0 {
					current.data = append(current.data, '\n')
				}
				current.data = append(current.data, strings.TrimSpace(strings.TrimPrefix(line, "data:"))...)
			}
		}
		if err := scanner.Err(); err != nil {
			reader.errors <- err
		}
	}()
	return reader
}

func (r *projectLinkSSEReader) next(t *testing.T, eventType string) []byte {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-r.events:
			if event.name == eventType {
				return event.data
			}
		case err := <-r.errors:
			t.Fatalf("SSE read failed: %v", err)
		case <-timer.C:
			t.Fatalf("SSE did not deliver %s", eventType)
		}
	}
}

type projectLinkWebSocket struct {
	conn   net.Conn
	reader *bufio.Reader
}

func (f *projectLinkRealtimeHTTPFixture) websocket(t *testing.T, token, instance string, epoch uint64, wantUpgrade bool) *projectLinkWebSocket {
	t.Helper()
	serverURL, err := url.Parse(f.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", serverURL.Host, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	key := "dGhlIHNhbXBsZSBub25jZQ=="
	path := "/api/blog/v1/device/ai/link/ws?link_id=" + url.QueryEscape(f.linkID) + "&instance_id=" + url.QueryEscape(instance) + "&switch_epoch=" + fmt.Sprint(epoch)
	_, err = fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\nAuthorization: Bearer %s\r\nAccept-Encoding: gzip\r\n\r\n", path, serverURL.Host, key, token)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	if !wantUpgrade {
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == http.StatusSwitchingProtocols {
			t.Fatal("unauthorized/stale WS upgraded")
		}
		if strings.Contains(string(body), token) {
			t.Fatal("WS rejection leaked device credential")
		}
		return nil
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("WS handshake status=%d body=%s", resp.StatusCode, body)
	}
	accept := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(accept[:]) || resp.Header.Get("Content-Encoding") != "" {
		t.Fatalf("invalid RFC6455/gzip handshake headers=%v", resp.Header)
	}
	_ = conn.SetDeadline(time.Time{})
	return &projectLinkWebSocket{conn: conn, reader: reader}
}

func (w *projectLinkWebSocket) frame(t *testing.T, opcode byte, payload []byte) {
	t.Helper()
	var mask [4]byte
	if _, err := rand.Read(mask[:]); err != nil {
		t.Fatal(err)
	}
	header := []byte{0x80 | opcode}
	if len(payload) < 126 {
		header = append(header, 0x80|byte(len(payload)))
	} else if len(payload) <= 65535 {
		header = append(header, 0x80|126, byte(len(payload)>>8), byte(len(payload)))
	} else {
		t.Fatal("test WS frame exceeds limit")
	}
	header = append(header, mask[:]...)
	masked := append([]byte(nil), payload...)
	for i := range masked {
		masked[i] ^= mask[i%4]
	}
	_ = w.conn.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if _, err := w.conn.Write(append(header, masked...)); err != nil {
		t.Fatal(err)
	}
}

func (w *projectLinkWebSocket) send(t *testing.T, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	w.frame(t, 1, data)
}

func (w *projectLinkWebSocket) next(t *testing.T, eventType string) map[string]any {
	t.Helper()
	_ = w.conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	for {
		var header [2]byte
		if _, err := io.ReadFull(w.reader, header[:]); err != nil {
			t.Fatalf("WS read %s: %v", eventType, err)
		}
		if header[1]&0x80 != 0 {
			t.Fatal("server WS frame unexpectedly masked")
		}
		size := uint64(header[1] & 0x7f)
		if size == 126 {
			var extended [2]byte
			if _, err := io.ReadFull(w.reader, extended[:]); err != nil {
				t.Fatal(err)
			}
			size = uint64(binary.BigEndian.Uint16(extended[:]))
		} else if size == 127 {
			var extended [8]byte
			if _, err := io.ReadFull(w.reader, extended[:]); err != nil {
				t.Fatal(err)
			}
			size = binary.BigEndian.Uint64(extended[:])
		}
		if size > 256<<10 {
			t.Fatal("server WS frame exceeds test budget")
		}
		payload := make([]byte, int(size))
		if _, err := io.ReadFull(w.reader, payload); err != nil {
			t.Fatal(err)
		}
		switch header[0] & 0x0f {
		case 9:
			w.frame(t, 10, payload)
		case 1:
			var event map[string]any
			if err := json.Unmarshal(payload, &event); err != nil {
				t.Fatal(err)
			}
			if event["type"] == eventType {
				return event
			}
		case 8:
			t.Fatalf("WS closed before %s: %q", eventType, payload)
		}
	}
}

func (f *projectLinkRealtimeHTTPFixture) event(kind, requestID string) map[string]any {
	return map[string]any{"type": kind, "link_id": f.linkID, "switch_epoch": 1,
		"ts": time.Unix(0, f.clock.Load()).UTC().Format(time.RFC3339Nano), "request_id": requestID}
}

func projectLinkRealtimeNoSecrets(t *testing.T, body []byte, forbidden ...string) {
	t.Helper()
	for _, value := range append([]string{`"lease"`, `"lease_until"`, `"token_hash"`, `"workspace_path"`, `"transcript_path"`, `C:\\`, `/Users/`, `/home/`}, forbidden...) {
		if value != "" && strings.Contains(string(body), value) {
			t.Fatalf("public realtime DTO leaked forbidden field/value %q", value)
		}
	}
}

func TestAIProjectLinkRealtimeWebSocketSSEApprovalAndGzip(t *testing.T) {
	f := newProjectLinkRealtimeHTTPFixture(t, true)
	requestID := "req_realtime_0000001"
	lease := f.claim(t, requestID)
	ws := f.websocket(t, f.deviceToken, f.instanceID, 1, true)
	first, second := f.subscribe(t), f.subscribe(t)
	for _, subscriber := range []*projectLinkSSEReader{first, second} {
		snapshot := subscriber.next(t, "snapshot")
		projectLinkRealtimeNoSecrets(t, snapshot, lease, f.deviceToken)
		var view map[string]any
		if json.Unmarshal(snapshot, &view) != nil || view["link"] == nil || view["pending_approvals"] == nil {
			t.Fatalf("invalid realtime snapshot: %s", snapshot)
		}
	}
	stream := f.event("stream_delta", requestID)
	stream["delta"] = "// comment\n/api/blog/v1/list\nfmt.Printf(\"a\\nb\")\na / b; \\d+"
	ws.send(t, stream)
	tool := f.event("tool_event", requestID)
	tool["tool_name"], tool["tool_summary"] = "read_source", "Reading public source"
	ws.send(t, tool)
	approval := f.event("approval_request", requestID)
	approval["approval_id"] = "approval_realtime_0001"
	approval["tool_name"], approval["tool_summary"] = "edit_source", "Apply the reviewed project change"
	approval["expires_at"] = time.Unix(0, f.clock.Load()).UTC().Add(time.Minute).Format(time.RFC3339Nano)
	ws.send(t, approval)
	for _, subscriber := range []*projectLinkSSEReader{first, second} {
		for _, kind := range []string{"stream_delta", "tool_event", "approval_request"} {
			body := subscriber.next(t, kind)
			projectLinkRealtimeNoSecrets(t, body, lease, f.deviceToken)
			if !strings.Contains(string(body), f.linkID) || !strings.Contains(string(body), requestID) {
				t.Fatalf("realtime event lost its binding: %s", body)
			}
		}
	}
	third := f.subscribe(t)
	pending := third.next(t, "snapshot")
	if !strings.Contains(string(pending), "approval_realtime_0001") {
		t.Fatalf("snapshot did not include pending approval: %s", pending)
	}
	decision := map[string]any{"link_id": f.linkID, "approval_id": "approval_realtime_0001", "decision": "allow", "reason": "Reviewed on phone"}
	body, code := f.request(t, http.MethodPost, "/admin/ai/link/approval", f.ownerToken, decision)
	if code != common.OK.Code {
		t.Fatalf("approval decision failed: %s", body)
	}
	projectLinkRealtimeNoSecrets(t, body, lease, f.deviceToken)
	accepted := ws.next(t, "approval_decision")
	if accepted["approval_id"] != "approval_realtime_0001" || accepted["decision"] != "allow" {
		t.Fatalf("device did not receive approval decision: %v", accepted)
	}
	for _, subscriber := range []*projectLinkSSEReader{first, second, third} {
		resolved := subscriber.next(t, "approval_resolved")
		if !strings.Contains(string(resolved), `"decision":"allow"`) {
			t.Fatalf("SSE approval not resolved: %s", resolved)
		}
	}
	if body, code = f.request(t, http.MethodPost, "/admin/ai/link/approval", f.ownerToken, decision); code != common.OK.Code {
		t.Fatalf("same decision was not idempotent: %s", body)
	}
	decision["decision"] = "deny"
	if body, code = f.request(t, http.MethodPost, "/admin/ai/link/approval", f.ownerToken, decision); code != 409 {
		t.Fatalf("conflicting decision code=%d: %s", code, body)
	}
	approval["approval_id"] = "approval_realtime_deny01"
	ws.send(t, approval)
	for _, subscriber := range []*projectLinkSSEReader{first, second, third} {
		subscriber.next(t, "approval_request")
	}
	decision["approval_id"] = "approval_realtime_deny01"
	if body, code = f.request(t, http.MethodPost, "/admin/ai/link/approval", f.ownerToken, decision); code != common.OK.Code {
		t.Fatalf("valid deny failed: %s", body)
	}
	if rejected := ws.nextApproval(t, "approval_realtime_deny01"); rejected["decision"] != "deny" {
		t.Fatalf("device did not receive deny: %v", rejected)
	}
	for _, subscriber := range []*projectLinkSSEReader{first, second, third} {
		if resolved := subscriber.next(t, "approval_resolved"); !strings.Contains(string(resolved), `"decision":"deny"`) {
			t.Fatalf("SSE deny not resolved: %s", resolved)
		}
	}
	ws.send(t, f.event("ping", ""))
	ws.next(t, "pong")
	// M1 请求成功后应唤醒 WS；没有重复执行现有 claimed 输入。
	wakeRequest := "req_realtime_wake_0001"
	body, code = f.request(t, http.MethodPost, "/admin/ai/link/send", f.ownerToken,
		map[string]any{"link_id": f.linkID, "request_id": wakeRequest, "content": "Follow-up waits for this turn"})
	if code != common.OK.Code {
		t.Fatalf("M1 send with WS failed: %s", body)
	}
	wake := ws.next(t, "input_queued")
	if wake["link_id"] != f.linkID || wake["request_id"] != wakeRequest {
		t.Fatalf("M1 input wakeup lost binding: %v", wake)
	}
	body, code = f.request(t, http.MethodPost, "/admin/ai/link/handoff/sol", f.ownerToken,
		map[string]any{"link_id": f.linkID, "trigger_reason": "user_manual"})
	if code != common.OK.Code {
		t.Fatalf("M1 handoff with WS failed: %s", body)
	}
	if wake := ws.next(t, "handoff_requested"); wake["link_id"] != f.linkID {
		t.Fatalf("handoff wakeup lost binding: %v", wake)
	}
	for _, subscriber := range []*projectLinkSSEReader{first, second, third} {
		if stage := subscriber.next(t, "handoff_stage"); !strings.Contains(string(stage), "awaiting_stop_ack") {
			t.Fatalf("handoff SSE stage missing: %s", stage)
		}
	}
	bridgeAfter, err := os.ReadFile(f.bridgeFile)
	if err != nil || !bytes.Equal(f.bridgeBefore, bridgeAfter) {
		t.Fatalf("realtime authentication mutated AIBridgeState: %v", err)
	}
}

func (w *projectLinkWebSocket) nextApproval(t *testing.T, approvalID string) map[string]any {
	t.Helper()
	// 幂等重试可重发同一决议通知；按审批编号关联，不能把上一单的回执当作本次结果。
	for i := 0; i < 8; i++ {
		event := w.next(t, "approval_decision")
		if event["approval_id"] == approvalID {
			return event
		}
	}
	t.Fatalf("WS did not return approval %s", approvalID)
	return nil
}

func TestAIProjectLinkRealtimeAuthenticationEpochAndExpiredApproval(t *testing.T) {
	f := newProjectLinkRealtimeHTTPFixture(t, true)
	f.websocket(t, "1.dev_realtime_0000001.forged", f.instanceID, 1, false)
	f.websocket(t, f.deviceToken, "inst_realtime_wrong001", 1, false)
	f.websocket(t, f.deviceToken, f.instanceID, 2, false)
	for _, request := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/admin/ai/link/events?link_id=" + f.linkID, nil},
		{http.MethodPost, "/admin/ai/link/approval", map[string]any{"link_id": f.linkID, "approval_id": "approval_realtime_0002", "decision": "allow"}},
	} {
		if body, code := f.request(t, request.method, request.path, f.otherToken, request.body); code == common.OK.Code {
			t.Fatalf("ordinary administrator accessed realtime route: %s", body)
		}
	}
	requestID := "req_realtime_0000002"
	f.claim(t, requestID)
	ws := f.websocket(t, f.deviceToken, f.instanceID, 1, true)
	sse := f.subscribe(t)
	sse.next(t, "snapshot")
	approval := f.event("approval_request", requestID)
	approval["approval_id"], approval["tool_name"], approval["tool_summary"] = "approval_realtime_0002", "edit_source", "Reviewed change"
	approval["expires_at"] = time.Unix(0, f.clock.Load()).UTC().Add(time.Second).Format(time.RFC3339Nano)
	ws.send(t, approval)
	sse.next(t, "approval_request")
	f.clock.Add(int64(2 * time.Second))
	decision := map[string]any{"link_id": f.linkID, "approval_id": "approval_realtime_0002", "decision": "allow"}
	if body, code := f.request(t, http.MethodPost, "/admin/ai/link/approval", f.ownerToken, decision); code != 409 {
		t.Fatalf("expired approval was allowed: code=%d body=%s", code, body)
	}
	view := f.subscribe(t).next(t, "snapshot")
	if strings.Contains(string(view), "approval_realtime_0002") {
		t.Fatalf("expired approval still pending: %s", view)
	}
}

func TestAIProjectLinkRealtimePollingWorksWithoutConnections(t *testing.T) {
	for _, withHub := range []bool{false, true} {
		t.Run(fmt.Sprint("hub=", withHub), func(t *testing.T) {
			f := newProjectLinkRealtimeHTTPFixture(t, withHub)
			requestID := "req_polling_realtime_01"
			lease := f.claim(t, requestID)
			body, code := f.request(t, http.MethodPost, "/device/ai/link/report", f.deviceToken, map[string]any{
				"link_id": f.linkID, "request_id": requestID, "instance_id": f.instanceID,
				"switch_epoch": 1, "lease": lease, "phase": "completed", "turn_id": "turn_polling_0001", "answer": "Polling remains available",
			})
			if code != common.OK.Code {
				t.Fatalf("polling report failed: %s", body)
			}
			body, code = f.request(t, http.MethodGet, "/admin/ai/link/detail?link_id="+f.linkID, f.ownerToken, nil)
			if code != common.OK.Code || !strings.Contains(string(body), "Polling remains available") {
				t.Fatalf("polling detail failed: %s", body)
			}
			projectLinkRealtimeNoSecrets(t, body, lease, f.deviceToken)
			if body, code := f.request(t, http.MethodGet, "/admin/ai/bridge", f.ownerToken, nil); code != common.OK.Code {
				t.Fatalf("legacy bridge route regressed: %s", body)
			}
			bridgeAfter, err := os.ReadFile(f.bridgeFile)
			if err != nil || !bytes.Equal(f.bridgeBefore, bridgeAfter) {
				t.Fatalf("polling fallback mutated legacy state: %v", err)
			}
		})
	}
}

func TestAIProjectLinkRealtimeRejectsOldEpochAfterHandoff(t *testing.T) {
	f := newProjectLinkRealtimeHTTPFixture(t, true)
	device := f.websocket(t, f.deviceToken, f.instanceID, 1, true)
	stages := f.subscribe(t)
	stages.next(t, "snapshot")
	ledgerID := "ledger_realtime_0001"
	body, code := f.request(t, http.MethodPost, "/device/ai/link/ledger", f.deviceToken, map[string]any{
		"link_id": f.linkID, "instance_id": f.instanceID, "ledger_id": ledgerID,
		"engine": "cc", "native_session_id": "sess_realtime_cc_0001", "switch_epoch": 1,
		"ledger_seq": 1, "git_head": "1234abcd", "git_branch": "main", "transcript_anchor": "line:88",
	})
	if code != common.OK.Code {
		t.Fatalf("ledger failed: %s", body)
	}
	body, code = f.request(t, http.MethodPost, "/admin/ai/link/handoff/sol", f.ownerToken,
		map[string]any{"link_id": f.linkID, "trigger_reason": "user_manual"})
	var handoff struct{ Data dto.AIProjectLinkHandoffView }
	if code != common.OK.Code || json.Unmarshal(body, &handoff) != nil || handoff.Data.HandoffID == "" {
		t.Fatalf("handoff failed: %s", body)
	}
	wake := device.next(t, "handoff_requested")
	var requested do.ProjectLinkRealtimeEvent
	if json.Unmarshal(stages.next(t, "handoff_stage"), &requested) != nil || requested.HandoffID != handoff.Data.HandoffID {
		t.Fatal("requested stage lost handoff ID")
	}
	if wake["handoff_id"] != handoff.Data.HandoffID {
		t.Fatalf("missing handoff identity: %v", wake)
	}
	body, code = f.request(t, http.MethodPost, "/device/ai/link/handoff/ack-stop", f.deviceToken, map[string]any{
		"handoff_id": wake["handoff_id"], "instance_id": f.instanceID, "ledger_id": ledgerID,
		"sol_ready": true, "to_session_id": "sess_realtime_sol_0001",
	})
	var ack struct{ Data dto.AIProjectLinkAckStopResp }
	if code != common.OK.Code || json.Unmarshal(body, &ack) != nil || ack.Data.Link.SwitchEpoch != 2 {
		t.Fatalf("handoff did not advance epoch: %s", body)
	}
	var activated do.ProjectLinkRealtimeEvent
	if json.Unmarshal(stages.next(t, "handoff_stage"), &activated) != nil || activated.HandoffID != handoff.Data.HandoffID || activated.ToSessionID != "sess_realtime_sol_0001" || activated.Stage != "activated" {
		t.Fatalf("activated stage lost handoff identity: %+v", activated)
	}
	f.websocket(t, f.deviceToken, f.instanceID, 1, false)
	current := f.websocket(t, f.deviceToken, f.instanceID, 2, true)
	ping := f.event("ping", "")
	ping["switch_epoch"] = 2
	current.send(t, ping)
	if pong := current.next(t, "pong"); pong["switch_epoch"] != float64(2) {
		t.Fatalf("current epoch was overwritten: %v", pong)
	}
}

func TestAIProjectLinkRealtimeAdminStreamReadOnlyAuth(t *testing.T) {
	f := newProjectLinkRealtimeHTTPFixture(t, true)
	ctx := context.Background()
	rawOwner := "Bearer " + f.ownerToken
	if err := middleware.CheckAIProjectLinkAdminStream(ctx, 1, rawOwner); err != nil {
		t.Fatalf("valid owner stream rejected: %v", err)
	}
	assertRejected := func(name string, expectedID uint64, rawToken string) {
		t.Helper()
		if err := middleware.CheckAIProjectLinkAdminStream(ctx, expectedID, rawToken); err == nil {
			t.Fatalf("%s was accepted by stream authentication", name)
		}
	}
	f.redis.online.Store(false)
	assertRejected("removed online token", 1, rawOwner)
	f.redis.online.Store(true)
	f.redis.blacklisted.Store(true)
	assertRejected("blacklisted token", 1, rawOwner)
	f.redis.blacklisted.Store(false)
	f.redis.failed.Store(true)
	assertRejected("Redis failure", 1, rawOwner)
	f.redis.failed.Store(false)
	assertRejected("mismatched account", 2, rawOwner)
	assertRejected("ordinary administrator", 2, "Bearer "+f.otherToken)
	userToken, err := jwt.GenerateUserToken(&dto.UserBaseDTO{ID: 1})
	if err != nil {
		t.Fatal(err)
	}
	assertRejected("user JWT on administrator stream", 1, "Bearer "+userToken)
	f.admins.version.Store(1)
	assertRejected("old password version", 1, rawOwner)
	f.admins.version.Store(0)
	if err := middleware.CheckAIProjectLinkAdminStream(ctx, 1, rawOwner); err != nil {
		t.Fatalf("restored valid owner rejected: %v", err)
	}
	bridgeAfter, err := os.ReadFile(f.bridgeFile)
	if err != nil || !bytes.Equal(f.bridgeBefore, bridgeAfter) {
		t.Fatalf("stream authorization changed device state: %v", err)
	}
}

func TestAIProjectLinkRealtimeSSEClosesOnTokenRevocationBeforeNextEvent(t *testing.T) {
	for _, reason := range []string{"online-token-removed", "blacklisted", "redis-failure"} {
		t.Run(reason, func(t *testing.T) {
			f := newProjectLinkRealtimeHTTPFixture(t, true)
			requestID := "req_realtime_revoke01"
			f.claim(t, requestID)
			ws := f.websocket(t, f.deviceToken, f.instanceID, 1, true)
			sse := f.subscribe(t)
			sse.next(t, "snapshot")
			// 撤销网页令牌后，已配对设备仍可上报；被撤权的网页订阅必须先关闭。
			switch reason {
			case "online-token-removed":
				f.redis.online.Store(false)
			case "blacklisted":
				f.redis.blacklisted.Store(true)
			case "redis-failure":
				f.redis.failed.Store(true)
			}
			marker := "not-visible-after-token-revocation"
			event := f.event("stream_delta", requestID)
			event["delta"] = marker
			ws.send(t, event)
			ws.send(t, f.event("ping", ""))
			ws.next(t, "pong")
			select {
			case <-sse.done:
			case <-time.After(3 * time.Second):
				t.Fatal("revoked SSE stayed open after device event")
			}
			for {
				select {
				case received := <-sse.events:
					if strings.Contains(string(received.data), marker) {
						t.Fatalf("revoked SSE leaked a later event: %s", received.data)
					}
				default:
					return
				}
			}
		})
	}
}

type projectLinkRealtimeCountingRepo struct {
	repo.AIProjectLinkRepo
	reads atomic.Int64
}

func (r *projectLinkRealtimeCountingRepo) Update(ctx context.Context, id uint64, change func(*do.ProjectLinkState) error) error {
	r.reads.Add(1)
	return r.AIProjectLinkRepo.Update(ctx, id, change)
}
func TestAIProjectLinkRealtimeStreamRecheckWindow(t *testing.T) {
	f := newProjectLinkRealtimeHTTPFixture(t, true, time.Minute)
	id := "req_window_00000001"
	f.claim(t, id)
	ws := f.websocket(t, f.deviceToken, f.instanceID, 1, true)
	subscriber := f.subscribe(t)
	subscriber.next(t, "snapshot")
	event := f.event("stream_delta", id)
	event["delta"] = "first"
	ws.send(t, event)
	subscriber.next(t, "stream_delta")
	reads, checks := f.linkReads.reads.Load(), f.redis.checks.Load()
	event["delta"] = "second"
	ws.send(t, event)
	subscriber.next(t, "stream_delta")
	if f.linkReads.reads.Load() != reads || f.redis.checks.Load() != checks {
		t.Fatal("delta within window repeated storage/auth checks")
	}
	tool := f.event("tool_event", id)
	tool["tool_name"] = "read_source"
	tool["tool_summary"] = "./domain/service"
	ws.send(t, tool)
	subscriber.next(t, "tool_event")
	if f.linkReads.reads.Load() <= reads || f.redis.checks.Load() <= checks {
		t.Fatal("tool event did not force recheck")
	}
	reads, checks = f.linkReads.reads.Load(), f.redis.checks.Load()
	f.app.ConfigureRealtimeRecheckInterval(0)
	event["delta"] = "immediate"
	ws.send(t, event)
	subscriber.next(t, "stream_delta")
	if f.linkReads.reads.Load() <= reads || f.redis.checks.Load() <= checks {
		t.Fatal("zero window did not force immediate recheck")
	}
}
