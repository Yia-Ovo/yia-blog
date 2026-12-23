package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"yia-link/internal/engine"
	"yia-link/internal/state"
	"yia-link/internal/worker"
)

func TestCLIOfflineControlPlaneAndLedgerAndHook(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()

	// 1. cli enable
	var out, errBuf bytes.Buffer
	code := run([]string{
		"cli", "enable",
		"--state-dir", stateDir,
		"--project", "yia-blog",
		"--workspace", wsDir,
		"--engine", "agy",
		"--session", "conv_cli_test_01",
	}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("cli enable failed code=%d stderr=%s", code, errBuf.String())
	}
	var enabled struct {
		LinkID      string `json:"link_id"`
		Engine      string `json:"engine"`
		WorkspaceID string `json:"workspace_id"`
		Enabled     bool   `json:"enabled"`
	}
	if err := json.Unmarshal(out.Bytes(), &enabled); err != nil {
		t.Fatalf("decode cli enable output: %v (%s)", err, out.String())
	}
	if !enabled.Enabled || enabled.Engine != "neon" || !strings.HasPrefix(enabled.WorkspaceID, "ws_") {
		t.Fatalf("unexpected cli enable output: %+v", enabled)
	}

	// 2. cli status
	out.Reset()
	errBuf.Reset()
	code = run([]string{"cli", "status", "--state-dir", stateDir, "--link-id", enabled.LinkID}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), enabled.LinkID) {
		t.Fatalf("cli status failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	// 3. ledger snapshot + show
	out.Reset()
	errBuf.Reset()
	code = run([]string{
		"ledger", "snapshot",
		"--state-dir", stateDir,
		"--link-id", enabled.LinkID,
		"--anchor", "line:12",
		"--decision", "keep standard library only",
	}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), `"ledger_seq": 2`) {
		t.Fatalf("ledger snapshot failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"ledger", "show", "--state-dir", stateDir, "--link-id", enabled.LinkID}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), `"transcript_anchor": "line:12"`) {
		t.Fatalf("ledger show failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	// 4a. hook --engine agy PreToolUse（已开启双端互通且 daemon 未在线：有副作用命令强制 fail-closed exit 0 + deny，只读工具直接放行）
	out.Reset()
	errBuf.Reset()
	preLinkedCmd := `{"conversationId":"conv_cli_test_01","hookEventName":"PreToolUse","toolCall":{"id":"tc_1","name":"run_command","args":{"CommandLine":"go version"}}}`
	code = run([]string{"hook", "--engine", "agy", "--state-dir", stateDir}, strings.NewReader(preLinkedCmd), &out, &errBuf)
	if code != 0 {
		t.Fatalf("hook --engine agy (linked offline) MUST exit 0, got code=%d stderr=%s", code, errBuf.String())
	}
	var denyOut map[string]any
	if err := json.Unmarshal(out.Bytes(), &denyOut); err != nil || denyOut["decision"] != "deny" {
		t.Fatalf("expected fail-closed agy deny when daemon offline, got %q", out.String())
	}

	out.Reset()
	errBuf.Reset()
	preLinkedRead := `{"conversationId":"conv_cli_test_01","hookEventName":"PreToolUse","toolCall":{"id":"tc_1b","name":"read_file","args":{}}}`
	code = run([]string{"hook", "--engine", "agy", "--state-dir", stateDir}, strings.NewReader(preLinkedRead), &out, &errBuf)
	if code != 0 {
		t.Fatalf("hook --engine agy (linked read-only) failed code=%d stderr=%s", code, errBuf.String())
	}
	var allowReadOut map[string]any
	if err := json.Unmarshal(out.Bytes(), &allowReadOut); err != nil || allowReadOut["decision"] != "allow" {
		t.Fatalf("expected read-only tool auto-allowed when linked, got %q", out.String())
	}

	// 4b. hook --engine agy PreToolUse（未开启互通的普通本地会话 -> 直接放行 allow 不干扰日常使用）
	out.Reset()
	errBuf.Reset()
	preLocal := `{"conversationId":"conv_ordinary_local_99","hookEventName":"PreToolUse","toolCall":{"id":"tc_2","name":"run_command","args":{"CommandLine":"go version"}}}`
	code = run([]string{"hook", "--engine", "agy", "--state-dir", stateDir}, strings.NewReader(preLocal), &out, &errBuf)
	if code != 0 {
		t.Fatalf("hook --engine agy (local unbound) failed code=%d stderr=%s", code, errBuf.String())
	}
	if strings.TrimSpace(out.String()) != `{"decision":"allow"}` {
		t.Fatalf("expected allow for ordinary local session, got %q", out.String())
	}

	// 4c. daemon --engine-mode 非法值校验
	out.Reset()
	errBuf.Reset()
	code = run([]string{"daemon", "--server", "http://127.0.0.1:8081", "--engine-mode", "invalid"}, strings.NewReader(""), &out, &errBuf)
	if code != 2 {
		t.Fatalf("expected exit 2 for invalid --engine-mode, got %d", code)
	}

	// 5. cli handoff-sol + disable
	out.Reset()
	errBuf.Reset()
	code = run([]string{
		"cli", "handoff-sol",
		"--state-dir", stateDir,
		"--link-id", enabled.LinkID,
		"--handoff-id", "hoff_cli_0123456789",
		"--sol-ready=true",
		"--to-session", "codex_thread_cli_1",
	}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), `"stage": "activated"`) {
		t.Fatalf("cli handoff-sol failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"cli", "disable", "--state-dir", stateDir, "--link-id", enabled.LinkID}, strings.NewReader(""), &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), `"enabled": false`) {
		t.Fatalf("cli disable failed code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
}

func TestBuildDaemonSolProvisionerRealAndStub(t *testing.T) {
	realProv := buildDaemonSolProvisioner("real", engine.FactoryOptions{WorkDir: t.TempDir()}, nil)
	if realProv == nil {
		t.Fatal("expected non-nil SolProvisioner in real mode")
	}

	if stubNil := buildDaemonSolProvisioner("stub", engine.FactoryOptions{}, nil); stubNil != nil {
		t.Fatal("expected nil SolProvisioner in stub mode when no stub injected")
	}

	called := false
	customStub := func(_ context.Context, _ state.Binding, target string) (worker.EngineExecutor, string, error) {
		called = true
		return stubExecutor{}, target, nil
	}
	stubProv := buildDaemonSolProvisioner("stub", engine.FactoryOptions{}, customStub)
	if stubProv == nil {
		t.Fatal("expected injected stub SolProvisioner in stub mode")
	}
	exec, sid, err := stubProv(context.Background(), state.Binding{}, "codex_thread_stub_01")
	if err != nil || !called || exec == nil || sid != "codex_thread_stub_01" {
		t.Fatalf("unexpected stub provisioner result: called=%v exec=%v sid=%q err=%v", called, exec, sid, err)
	}
}
