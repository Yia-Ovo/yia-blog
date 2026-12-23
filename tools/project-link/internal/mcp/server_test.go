package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"yia-link/internal/ledger"
	"yia-link/internal/lock"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/websearch"
	"yia-link/internal/worker"
	"yia-link/internal/workspace"
)

type stubWebService struct{}

func (stubWebService) Search(_ context.Context, query string, maxResults int) (websearch.SearchOutput, error) {
	return websearch.SearchOutput{
		Provider: "stub",
		Query:    query,
		Results: []websearch.SearchResult{{
			Title:   "Stub Result",
			URL:     "https://www.gov.cn/law.htm",
			Snippet: "stub snippet",
		}},
	}, nil
}

func (stubWebService) Fetch(_ context.Context, rawURL string, maxChars, offset int) (websearch.FetchOutput, error) {
	return websearch.FetchOutput{
		URL:        rawURL,
		FinalURL:   rawURL,
		Title:      "Stub Law",
		Content:    "第一条 示例法条",
		Offset:     offset,
		TotalChars: 8,
		Truncated:  false,
	}, nil
}

// TestMCPServerStdioPipeEndToEnd 通过真实 io.Pipe 端到端验证：
// initialize -> notifications/initialized (零 stdout 响应) -> ping -> tools/list ->
// tools/call(link_enable -> link_status -> link_handoff_sol -> link_disable)，
// 同时断言 stdout 严禁混入日志，所有日志仅输出至 stderr。
func TestMCPServerStdioPipeEndToEnd(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()

	store, err := state.NewStore(stateDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	lockMgr, err := lock.NewManager(stateDir)
	if err != nil {
		t.Fatalf("lock.NewManager: %v", err)
	}
	ledgerMgr, err := ledger.NewManager(stateDir, nil)
	if err != nil {
		t.Fatalf("ledger.NewManager: %v", err)
	}
	ctrl, err := worker.NewController(worker.ControllerConfig{
		Registry:    workspace.NewRegistry("yia-blog"),
		Store:       store,
		LockManager: lockMgr,
		Ledger:      ledgerMgr,
		HoldLock:    true,
	})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer func() { _ = ctrl.Close() }()

	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var stderrBuf bytes.Buffer

	srv, err := NewServer(ctrl, inR, outW, &stderrBuf)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	srv.SetWebService(stubWebService{})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveErrCh := make(chan error, 1)
	go func() {
		serveErrCh <- srv.Serve(ctx)
		_ = outW.Close()
	}()

	reader := bufio.NewReader(outR)
	send := func(frame map[string]any) {
		t.Helper()
		raw, err := json.Marshal(frame)
		if err != nil {
			t.Fatalf("marshal frame: %v", err)
		}
		if _, err := inW.Write(append(raw, '\n')); err != nil {
			t.Fatalf("write frame: %v", err)
		}
	}
	readResp := func() map[string]any {
		t.Helper()
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatalf("read response line: %v", err)
		}
		// 严格断言每一行 stdout 都是合法 JSON-RPC 2.0 响应帧，绝无混入日志。
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil {
			t.Fatalf("stdout line is not valid JSON (log contamination?): %q err=%v", string(line), err)
		}
		if m["jsonrpc"] != "2.0" {
			t.Fatalf("expected jsonrpc 2.0, got %v", m)
		}
		return m
	}

	// 1. initialize
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}})
	initResp := readResp()
	if initResp["error"] != nil {
		t.Fatalf("initialize error: %v", initResp["error"])
	}

	// 2. notifications/initialized（通知无 id，不得输出任何 stdout 帧，但会在 stderr 记录日志）
	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})

	// 3. ping（立即验证上一步 notification 没有污染 stdout 队列顺序）
	send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "ping"})
	pingResp := readResp()
	if pingResp["id"] != float64(2) || pingResp["error"] != nil {
		t.Fatalf("ping response mismatch: %v", pingResp)
	}

	// 4. tools/list 校验 4 个必需工具
	send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"})
	listResp := readResp()
	toolsRaw, _ := json.Marshal(listResp["result"].(map[string]any)["tools"])
	var tools []toolDefinition
	if err := json.Unmarshal(toolsRaw, &tools); err != nil {
		t.Fatalf("decode tools: %v", err)
	}
	wantTools := map[string]bool{
		"link_enable":      false,
		"link_disable":     false,
		"link_status":      false,
		"link_handoff_sol": false,
		"web_search":       false,
		"web_fetch":        false,
	}
	for _, td := range tools {
		if _, ok := wantTools[td.Name]; ok {
			wantTools[td.Name] = true
		}
	}
	for name, found := range wantTools {
		if !found {
			t.Fatalf("tools/list missing required tool %q", name)
		}
	}

	callTool := func(id int, name string, args map[string]any) (string, bool) {
		t.Helper()
		send(map[string]any{
			"jsonrpc": "2.0",
			"id":      id,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      name,
				"arguments": args,
			},
		})
		resp := readResp()
		if resp["error"] != nil {
			t.Fatalf("tools/call %s rpc error: %v", name, resp["error"])
		}
		resBytes, _ := json.Marshal(resp["result"])
		var cr callToolResult
		if err := json.Unmarshal(resBytes, &cr); err != nil {
			t.Fatalf("unmarshal callToolResult: %v", err)
		}
		if len(cr.Content) == 0 {
			t.Fatalf("tools/call %s returned empty content", name)
		}
		return cr.Content[0].Text, cr.IsError
	}

	// 5. tools/call: link_enable
	enableText, isErr := callTool(4, "link_enable", map[string]any{
		"project_id":        "yia-blog",
		"workspace_path":    wsDir,
		"engine":            "claude",
		"native_session_id": "sess_mcp_0001",
	})
	if isErr {
		t.Fatalf("link_enable returned tool error: %s", enableText)
	}
	var enRes worker.EnableResult
	if err := json.Unmarshal([]byte(enableText), &enRes); err != nil {
		t.Fatalf("decode EnableResult: %v", err)
	}
	if !enRes.Enabled || enRes.Engine != protocol.EngineCC || enRes.SwitchEpoch != 1 {
		t.Fatalf("unexpected EnableResult: %+v", enRes)
	}
	if strings.Contains(enableText, wsDir) {
		t.Fatalf("link_enable leaked local workspace path into result: %s", enableText)
	}

	// 6. tools/call: link_status
	statusText, isErr := callTool(5, "link_status", map[string]any{"link_id": enRes.LinkID})
	if isErr {
		t.Fatalf("link_status error: %s", statusText)
	}
	var stRes worker.StatusResult
	if err := json.Unmarshal([]byte(statusText), &stRes); err != nil {
		t.Fatalf("decode StatusResult: %v", err)
	}
	if stRes.ActiveCount != 1 || len(stRes.Bindings) != 1 || !stRes.Bindings[0].LockHeldBySelf {
		t.Fatalf("unexpected StatusResult: %+v", stRes)
	}

	// 7. tools/call: link_handoff_sol（两段式：先 waiting_sol，再 activated）
	hoff1Text, isErr := callTool(6, "link_handoff_sol", map[string]any{
		"link_id":    enRes.LinkID,
		"handoff_id": "hoff_mcp_0123456789",
		"sol_ready":  false,
	})
	if isErr {
		t.Fatalf("link_handoff_sol stage 1 error: %s", hoff1Text)
	}
	var hoff1 worker.HandoffSolResult
	_ = json.Unmarshal([]byte(hoff1Text), &hoff1)
	if hoff1.Stage != protocol.HandoffWaitingSol || hoff1.SwitchEpoch != 1 {
		t.Fatalf("expected waiting_sol epoch=1, got %+v", hoff1)
	}

	hoff2Text, isErr := callTool(7, "link_handoff_sol", map[string]any{
		"link_id":       enRes.LinkID,
		"handoff_id":    "hoff_mcp_0123456789",
		"sol_ready":     true,
		"to_session_id": "codex_thread_9999",
	})
	if isErr {
		t.Fatalf("link_handoff_sol stage 2 error: %s", hoff2Text)
	}
	var hoff2 worker.HandoffSolResult
	_ = json.Unmarshal([]byte(hoff2Text), &hoff2)
	if hoff2.Stage != protocol.HandoffActivated || hoff2.SwitchEpoch != 2 || hoff2.Engine != protocol.EngineSol {
		t.Fatalf("expected activated epoch=2 engine=sol, got %+v", hoff2)
	}

	// 8. tools/call: web_search & web_fetch（只读联网工具）
	wsText, isErr := callTool(8, "web_search", map[string]any{"query": "网络安全法", "max_results": 3})
	if isErr {
		t.Fatalf("web_search error: %s", wsText)
	}
	var wsRes websearch.SearchOutput
	if err := json.Unmarshal([]byte(wsText), &wsRes); err != nil || len(wsRes.Results) != 1 || wsRes.Results[0].URL != "https://www.gov.cn/law.htm" {
		t.Fatalf("unexpected web_search result: %s (%v)", wsText, err)
	}

	wfText, isErr := callTool(9, "web_fetch", map[string]any{"url": "https://www.gov.cn/law.htm", "max_chars": 2000})
	if isErr {
		t.Fatalf("web_fetch error: %s", wfText)
	}
	var wfRes websearch.FetchOutput
	if err := json.Unmarshal([]byte(wfText), &wfRes); err != nil || !strings.Contains(wfRes.Content, "第一条") {
		t.Fatalf("unexpected web_fetch result: %s (%v)", wfText, err)
	}

	// 9. tools/call: link_disable
	disText, isErr := callTool(10, "link_disable", map[string]any{"link_id": enRes.LinkID})
	if isErr {
		t.Fatalf("link_disable error: %s", disText)
	}
	var disRes worker.DisableResult
	_ = json.Unmarshal([]byte(disText), &disRes)
	if disRes.Enabled {
		t.Fatalf("expected Enabled=false after link_disable, got %+v", disRes)
	}

	_ = inW.Close()
	if err := <-serveErrCh; err != nil {
		t.Fatalf("Serve exited with error: %v", err)
	}
	if !strings.Contains(stderrBuf.String(), "mcp client initialized") {
		t.Fatalf("expected diagnostic log written to stderr, got %q", stderrBuf.String())
	}
}
