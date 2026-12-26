package approval

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"yia-link/internal/hook"
	"yia-link/internal/protocol"
	"yia-link/internal/realtime"
	"yia-link/internal/state"
	"yia-link/internal/workspace"
)

// fakeApprovalWSServer 模拟 blog-server 的设备 WS 隧道端点：
// 接收 approval_request，按测试策略回推 approval_decision（allow / deny / 静默超时）。
type fakeApprovalWSServer struct {
	mu          sync.Mutex
	mode        string // "allow" | "deny" | "timeout"
	gotRequests []realtime.Event
}

func (s *fakeApprovalWSServer) setMode(m string) {
	s.mu.Lock()
	s.mode = m
	s.mu.Unlock()
}

func (s *fakeApprovalWSServer) requests() []realtime.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]realtime.Event, len(s.gotRequests))
	copy(out, s.gotRequests)
	return out
}

func (s *fakeApprovalWSServer) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()

		sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		accept := base64.StdEncoding.EncodeToString(sum[:])
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n")
		_ = rw.Flush()

		var writeMu sync.Mutex
		writeFrame := func(op byte, payload []byte) error {
			writeMu.Lock()
			defer writeMu.Unlock()
			hdr := []byte{0x80 | op}
			if len(payload) <= 125 {
				hdr = append(hdr, byte(len(payload)))
			} else {
				hdr = append(hdr, 126, byte(len(payload)>>8), byte(len(payload)))
			}
			if _, err := rw.Write(hdr); err != nil {
				return err
			}
			if len(payload) > 0 {
				if _, err := rw.Write(payload); err != nil {
					return err
				}
			}
			return rw.Flush()
		}

		for {
			op, payload, err := readTestClientFrame(rw.Reader)
			if err != nil {
				return
			}
			switch op {
			case realtime.OpcodePing:
				_ = writeFrame(realtime.OpcodePong, payload)
			case realtime.OpcodeClose:
				_ = writeFrame(realtime.OpcodeClose, payload)
				return
			case realtime.OpcodeText:
				var ev realtime.Event
				dec := json.NewDecoder(bytes.NewReader(payload))
				dec.DisallowUnknownFields()
				if err := dec.Decode(&ev); err != nil {
					_ = writeFrame(realtime.OpcodeClose, []byte{0x03, 0xF0})
					return
				}
				if ev.Type == realtime.EventApprovalRequest {
					s.mu.Lock()
					s.gotRequests = append(s.gotRequests, ev)
					mode := s.mode
					s.mu.Unlock()

					switch mode {
					case "allow", "deny":
						resp := realtime.Event{
							Type:        realtime.EventApprovalDecision,
							LinkID:      ev.LinkID,
							SwitchEpoch: ev.SwitchEpoch,
							TS:          time.Now().UTC(),
							RequestID:   ev.RequestID,
							ApprovalID:  ev.ApprovalID,
							Decision:    mode,
							Reason:      "mobile decision: " + mode,
							ExpiresAt:   ev.ExpiresAt,
						}
						raw, _ := json.Marshal(resp)
						_ = writeFrame(realtime.OpcodeText, raw)
					case "timeout":
						// 故意不回复，验证 Hook 侧严格内部超时并主动 exit 0 输出 deny。
					}
				}
			}
		}
	})
}

func readTestClientFrame(r *bufio.Reader) (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	op := hdr[0] & 0x0f
	length := int(hdr[1] & 0x7f)
	if length == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(r, ext[:]); err != nil {
			return 0, nil, err
		}
		length = int(binary.BigEndian.Uint16(ext[:]))
	}
	var mask [4]byte
	if _, err := io.ReadFull(r, mask[:]); err != nil {
		return 0, nil, err
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	for i := range payload {
		payload[i] ^= mask[i%4]
	}
	return op, payload, nil
}

// TestHookToIPCToDaemonToWSEndToEndApprovalLifecycle 覆盖全链路远程 PreToolUse 审批闭环：
// Hook -> 本地回环私有 Secret IPC -> Daemon Bridge -> 假 WS 服务端 -> approval_decision：
// 1. 普通未绑定本地会话直接放行，不干扰日常使用；
// 2. 已开启互通但 daemon 离线 -> fail-closed exit 0 + deny；
// 3. 错误 IPC Secret 返回 401；
// 4. 正常 allow / deny 决策往返 + 验证上送 tool_summary 不含本机绝对路径与密钥；
// 5. 服务端无响应超时 -> 严格早于 outer-timeout 且主动 exit 0 输出 agy 严格 protojson deny；
// 6. Bridge.Close() 清理 0600 描述文件。
func TestHookToIPCToDaemonToWSEndToEndApprovalLifecycle(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()
	canonicalWS, err := workspace.CanonicalizeDir(wsDir)
	if err != nil {
		t.Fatalf("CanonicalizeDir fixture: %v", err)
	}
	wsID := workspace.ComputeWorkspaceID(canonicalWS)

	const (
		linkID     = "lnk_appr_e2e_0000001"
		instanceID = "inst_appr_e2e_000001"
		sessionID  = "conv_appr_e2e_0001"
		requestID  = "req_appr_inflight_01"
	)

	store, err := state.NewStore(stateDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	binding := state.Binding{
		LinkID:          linkID,
		ProjectID:       "yia-blog",
		WorkspaceID:     wsID,
		WorkspaceLabel:  "yia-blog",
		LocalRoot:       canonicalWS,
		Engine:          protocol.EngineNeon,
		NativeSessionID: sessionID,
		InstanceID:      instanceID,
		Enabled:         true,
		SwitchEpoch:     1,
		WriterState:     protocol.WriterRunning,
		Capabilities:    protocol.DefaultCapabilitiesForEngine(protocol.EngineNeon),
	}
	if _, err := store.Update(func(st *state.LocalState) error {
		st.Bindings[linkID] = binding
		return nil
	}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}

	policy := &RemoteApprovalPolicy{Store: store, StateDir: stateDir}
	handler := &hook.Handler{
		Store:                store,
		Policy:               policy,
		OuterHookTimeout:     300 * time.Millisecond,
		InnerApprovalTimeout: 180 * time.Millisecond,
	}
	agyCodec, _ := hook.NewCodec("agy")

	// 1. 普通未绑定本地会话（同工作区不同 conversationId）直接放行，绝不干扰日常使用。
	unboundPayload := []byte(`{"conversationId":"conv_local_ordinary_99","cwd":` + mustJSON(wsDir) + `,"hookEventName":"PreToolUse","toolCall":{"id":"c0","name":"run_command","args":{"CommandLine":"go version"}}}`)
	resUnbound := handler.Handle(context.Background(), agyCodec, unboundPayload, "")
	if resUnbound.ExitCode != 0 || resUnbound.Decision == nil || resUnbound.Decision.Decision != hook.DecisionAllow {
		t.Fatalf("ordinary local session must be allowed directly, got %+v (%s)", resUnbound, string(resUnbound.Stdout))
	}

	// 2. 已开启互通会话，但 daemon 未启动（无 IPC 描述文件）-> 必须 fail-closed 退出 0 输出 deny。
	boundPayload := []byte(`{"conversationId":"` + sessionID + `","cwd":` + mustJSON(wsDir) + `,"hookEventName":"PreToolUse","toolCall":{"id":"c1","name":"run_command","args":{"CommandLine":"go test D:\\develop\\yia-blog\\secret.env Bearer tok_secret_123"}}}`)
	resOffline := handler.Handle(context.Background(), agyCodec, boundPayload, "")
	if resOffline.ExitCode != 0 || resOffline.Decision == nil || resOffline.Decision.Decision != hook.DecisionDeny {
		t.Fatalf("linked session with offline daemon MUST exit 0 + deny, got %+v (%s)", resOffline, string(resOffline.Stdout))
	}

	// 启动假 WS 服务端 + 出站 Tunnel + 本地 IPC Bridge。
	fakeWS := &fakeApprovalWSServer{mode: "allow"}
	ts := httptest.NewServer(fakeWS.handler())
	defer ts.Close()

	tunnel, err := realtime.NewTunnel(realtime.TunnelConfig{
		BaseURL: ts.URL,
		Token:   "test_device_token",
		BindingProvider: func() realtime.BindingInfo {
			return realtime.BindingInfo{LinkID: linkID, InstanceID: instanceID, SwitchEpoch: 1}
		},
		InitialBackoff: 20 * time.Millisecond,
		MaxBackoff:     100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewTunnel: %v", err)
	}

	bridge, err := NewBridge(BridgeConfig{
		StateDir:          stateDir,
		Binding:           binding,
		Sender:            tunnel,
		RequestIDProvider: func() string { return requestID },
	})
	if err != nil {
		t.Fatalf("NewBridge: %v", err)
	}
	if err := bridge.Start(); err != nil {
		t.Fatalf("bridge.Start: %v", err)
	}
	defer func() { _ = bridge.Close() }()

	tunnel.SetHandlers(
		func(ev realtime.Event) {
			if ev.Type == realtime.EventApprovalDecision {
				bridge.Resolve(ev)
			}
		},
		func(error) {
			bridge.FailAllPending("ws disconnected")
		},
	)

	wsCtx, wsCancel := context.WithCancel(context.Background())
	wsDone := make(chan struct{})
	go func() {
		defer close(wsDone)
		tunnel.Run(wsCtx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for !tunnel.IsConnected() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !tunnel.IsConnected() {
		t.Fatal("WS tunnel did not connect before timeout")
	}

	// 3. 验证错误 secret 请求本地 IPC 被 401 拒绝。
	badReq, _ := http.NewRequest(http.MethodPost, "http://"+bridge.Address()+ipcPathApproval, strings.NewReader(`{}`))
	badReq.Header.Set(ipcHeaderSecret, "wrong-secret")
	badResp, err := http.DefaultClient.Do(badReq)
	if err != nil {
		t.Fatalf("bad secret request error: %v", err)
	}
	_ = badResp.Body.Close()
	if badResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong IPC secret, got %d", badResp.StatusCode)
	}

	// 4a. 手机端批准 allow。
	fakeWS.setMode("allow")
	resAllow := handler.Handle(context.Background(), agyCodec, boundPayload, "")
	if resAllow.ExitCode != 0 || resAllow.Decision == nil || resAllow.Decision.Decision != hook.DecisionAllow {
		t.Fatalf("expected allow from remote approval, got %+v (%s)", resAllow, string(resAllow.Stdout))
	}
	// 核验上送到 WS 的 approval_request 已彻底脱敏（不含本机绝对路径和密钥）且 expires_at 合法。
	reqs := fakeWS.requests()
	if len(reqs) != 1 {
		t.Fatalf("expected 1 approval_request sent to WS, got %d", len(reqs))
	}
	if strings.Contains(reqs[0].ToolSummary, `D:\develop`) || strings.Contains(reqs[0].ToolSummary, "tok_secret_123") {
		t.Fatalf("approval_request ToolSummary leaked path/secret: %q", reqs[0].ToolSummary)
	}
	if reqs[0].RequestID != requestID || reqs[0].ApprovalID == "" || !reqs[0].ExpiresAt.After(reqs[0].TS) {
		t.Fatalf("unexpected approval_request metadata: %+v", reqs[0])
	}

	// 4b. 手机端拒绝 deny。
	fakeWS.setMode("deny")
	resDeny := handler.Handle(context.Background(), agyCodec, boundPayload, "")
	if resDeny.ExitCode != 0 || resDeny.Decision == nil || resDeny.Decision.Decision != hook.DecisionDeny {
		t.Fatalf("expected deny from remote approval, got %+v (%s)", resDeny, string(resDeny.Stdout))
	}

	// 5. 服务端超时无响应 -> 严格早于 outer-timeout 且主动 exit 0 输出 deny（彻底封堵 agy fail-open）。
	fakeWS.setMode("timeout")
	start := time.Now()
	resTimeout := handler.Handle(context.Background(), agyCodec, boundPayload, "")
	elapsed := time.Since(start)
	if resTimeout.ExitCode != 0 || resTimeout.Decision == nil || resTimeout.Decision.Decision != hook.DecisionDeny {
		t.Fatalf("timeout MUST exit 0 + deny, got %+v (%s)", resTimeout, string(resTimeout.Stdout))
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("timeout took too long: %s", elapsed)
	}

	// 6. 停机后清理 0600 IPC 描述文件。
	wsCancel()
	<-wsDone
	descPath, _ := DescriptorPath(stateDir, linkID)
	if err := bridge.Close(); err != nil {
		t.Fatalf("bridge.Close: %v", err)
	}
	if _, err := os.Stat(descPath); !os.IsNotExist(err) {
		t.Fatalf("expected IPC descriptor removed on bridge.Close, stat err=%v", err)
	}
}

func mustJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestAutoAllowWhitelistAndStrictWriteBoundaries(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()
	canonicalWS, err := workspace.CanonicalizeDir(wsDir)
	if err != nil {
		t.Fatalf("CanonicalizeDir fixture: %v", err)
	}
	wsID := workspace.ComputeWorkspaceID(canonicalWS)

	const (
		linkID     = "lnk_wl_e2e_000000001"
		instanceID = "inst_wl_e2e_00000001"
		sessionID  = "cc_wl_session_000001"
	)

	store, err := state.NewStore(stateDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	binding := state.Binding{
		LinkID:          linkID,
		ProjectID:       "yia-blog",
		WorkspaceID:     wsID,
		WorkspaceLabel:  "yia-blog",
		LocalRoot:       canonicalWS,
		Engine:          protocol.EngineCC,
		NativeSessionID: sessionID,
		InstanceID:      instanceID,
		Enabled:         true,
		SwitchEpoch:     1,
		WriterState:     protocol.WriterRunning,
		Capabilities:    protocol.DefaultCapabilitiesForEngine(protocol.EngineCC),
	}
	if _, err := store.Update(func(st *state.LocalState) error {
		st.Bindings[linkID] = binding
		return nil
	}); err != nil {
		t.Fatalf("seed binding: %v", err)
	}

	// 故意不启动 daemon（无 IPC 描述文件）：
	// - 白名单内工具应直接放行 allow；
	// - 白名单外工具必须进入远程审批并在离线时 fail-closed deny。
	policy := &RemoteApprovalPolicy{Store: store, StateDir: stateDir}
	handler := &hook.Handler{
		Store:                store,
		Policy:               policy,
		OuterHookTimeout:     300 * time.Millisecond,
		InnerApprovalTimeout: 180 * time.Millisecond,
	}
	ccCodec, _ := hook.NewCodec("claude")

	callPreTool := func(toolName string, toolInput map[string]any) hook.HandleResult {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{
			"session_id":      sessionID,
			"cwd":             wsDir,
			"hook_event_name": "PreToolUse",
			"tool_name":       toolName,
			"tool_input":      toolInput,
		})
		return handler.Handle(context.Background(), ccCodec, raw, "")
	}

	// 1. 只读与受控联网工具免远程审批直接放行。
	for _, tool := range []string{"Read", "Glob", "Grep", "WebFetch", "mcp__yia-link__web_search", "mcp__yia-link__web_fetch", "mcp__yia-link__link_status"} {
		res := callPreTool(tool, map[string]any{"query": "test"})
		if res.ExitCode != 0 || res.Decision == nil || res.Decision.Decision != hook.DecisionAllow {
			t.Fatalf("expected read-only/web tool %q auto-allowed, got %+v (%s)", tool, res, string(res.Stdout))
		}
	}

	// 2. 备考目录下 Markdown 打卡与错题本写入免审批放行。
	studyDir := filepath.Join(canonicalWS, ".private", "06-求职简历", "广西公安AI职位备考")
	if err := os.MkdirAll(studyDir, 0o700); err != nil {
		t.Fatalf("mkdir study dir: %v", err)
	}
	allowedMD := filepath.Join(studyDir, "聊天打卡记录.md")
	allowedSubMD := filepath.Join(studyDir, "错题本.md")
	for _, target := range []string{allowedMD, allowedSubMD, filepath.Join(".private", "06-求职简历", "广西公安AI职位备考", "今日复盘.md")} {
		for _, tool := range []string{"Edit", "Write"} {
			res := callPreTool(tool, map[string]any{"file_path": target})
			if res.ExitCode != 0 || res.Decision == nil || res.Decision.Decision != hook.DecisionAllow {
				t.Fatalf("expected %s on %q auto-allowed, got %+v (%s)", tool, target, res, string(res.Stdout))
			}
		}
	}

	// 3. 路径穿越、非 Markdown、其他私有目录、源码文件及 Shell 命令严禁放行（离线必 fail-closed deny）。
	deniedWrites := []string{
		filepath.Join(studyDir, "script.ps1"),
		filepath.Join(studyDir, "..", "outside.md"),
		filepath.Join(canonicalWS, ".private", "README.md"),
		filepath.Join(canonicalWS, "blog-server", "main.go"),
		filepath.Join(canonicalWS, "CLAUDE.md"),
	}
	for _, target := range deniedWrites {
		res := callPreTool("Edit", map[string]any{"file_path": target})
		if res.ExitCode != 0 || res.Decision == nil || res.Decision.Decision != hook.DecisionDeny {
			t.Fatalf("expected Edit on %q denied when daemon offline, got %+v (%s)", target, res, string(res.Stdout))
		}
	}
	for _, shellTool := range []string{"Bash", "PowerShell"} {
		res := callPreTool(shellTool, map[string]any{"command": "echo hi"})
		if res.ExitCode != 0 || res.Decision == nil || res.Decision.Decision != hook.DecisionDeny {
			t.Fatalf("expected shell tool %q denied when daemon offline, got %+v (%s)", shellTool, res, string(res.Stdout))
		}
	}
}
