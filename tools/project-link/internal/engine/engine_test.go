package engine

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/worker"
)

// TestEngineHelperProcess 作为测试替身子进程（零真实大模型调用），
// 严格按 M0 6.1/6.2 实测协议模拟 agy / claude / codex app-server 行为。
func TestEngineHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_ENGINE_HELPER") != "1" {
		return
	}
	// 提取 "--" 之后的真实参数：<mode> [cli args...]
	sepIdx := -1
	for i, a := range os.Args {
		if a == "--" {
			sepIdx = i
			break
		}
	}
	if sepIdx < 0 || sepIdx+1 >= len(os.Args) {
		fmt.Fprintln(os.Stderr, "helper missing mode")
		os.Exit(2)
	}
	mode := os.Args[sepIdx+1]
	cliArgs := os.Args[sepIdx+2:]

	switch mode {
	case "agy":
		runFakeAgyHelper(cliArgs)
	case "claude":
		runFakeClaudeHelper(cliArgs)
	case "sol":
		runFakeSolHelper(cliArgs)
	default:
		fmt.Fprintf(os.Stderr, "unknown helper mode %q\n", mode)
		os.Exit(2)
	}
	os.Exit(0)
}

func hasFlag(args []string, target string) bool {
	for _, a := range args {
		if a == target {
			return true
		}
	}
	return false
}

func flagValue(args []string, name string) string {
	for i := 0; i < len(args)-1; i++ {
		if args[i] == name {
			return args[i+1]
		}
	}
	return ""
}

func runFakeAgyHelper(args []string) {
	// 严格核验 M0 6.1/6.2 agy 参数红线：禁止传 -p / --print。
	if hasFlag(args, "-p") || hasFlag(args, "--print") {
		fmt.Fprintln(os.Stderr, "agy MUST NOT receive -p/--print in stream-json mode")
		os.Exit(2)
	}
	if flagValue(args, "--input-format") != "stream-json" || flagValue(args, "--output-format") != "stream-json" {
		fmt.Fprintln(os.Stderr, "agy missing stream-json flags")
		os.Exit(2)
	}

	resumeID := flagValue(args, "--resume")
	convID := resumeID
	if convID == "" {
		convID = "conv_agy_new_0001"
	}
	if os.Getenv("FAKE_MISMATCH_INIT") == "1" {
		convID = "conv_wrong_id_999"
	}

	emit := func(v any) {
		raw, _ := json.Marshal(v)
		_, _ = fmt.Fprintln(os.Stdout, string(raw))
	}

	// 启动即输出 init。
	emit(map[string]any{
		"event":           "init",
		"conversation_id": convID,
		"init":            map[string]any{"cwd": ".", "permission_mode": "always-proceed"},
	})

	sc := bufio.NewScanner(os.Stdin)
	turn := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var in map[string]any
		if err := json.Unmarshal([]byte(line), &in); err != nil {
			fmt.Fprintln(os.Stderr, "invalid json")
			os.Exit(1)
		}
		if in["event"] != "user" {
			fmt.Fprintln(os.Stderr, `stream input message is missing the "event":"user" field`)
			os.Exit(1)
		}
		msg, _ := in["message"].(map[string]any)
		content, _ := msg["content"].(string)
		turn++

		if strings.Contains(content, "TRIGGER_CRASH") {
			emit(map[string]any{"event": "delta", "conversation_id": convID, "delta": "partial before crash"})
			fmt.Fprintln(os.Stderr, "simulated agy crash")
			os.Exit(1)
		}

		emit(map[string]any{"event": "delta", "conversation_id": convID, "delta": "agy-part1:"})
		emit(map[string]any{"event": "tool_use", "conversation_id": convID, "tool_name": "run_command", "tool_summary": "go test ./..."})
		emit(map[string]any{"event": "delta", "conversation_id": convID, "delta": content})

		resConv := convID
		if os.Getenv("FAKE_MISMATCH_RESULT") == "1" {
			resConv = "conv_result_wrong"
		}
		emit(map[string]any{
			"event": "result",
			"result": map[string]any{
				"conversation_id": resConv,
				"status":          "OK",
				"response":        fmt.Sprintf("agy-turn-%d:%s", turn, content),
				"turn_id":         fmt.Sprintf("agy_turn_%d", turn),
				"finished_reason": "stop",
			},
		})
	}
}

func runFakeClaudeHelper(args []string) {
	// 严格核验 M0 6.1/6.2 claude 参数红线：必传 -p --verbose，严禁传 --bare。
	if !hasFlag(args, "-p") || !hasFlag(args, "--verbose") {
		fmt.Fprintln(os.Stderr, "claude MUST receive -p and --verbose")
		os.Exit(2)
	}
	if hasFlag(args, "--bare") {
		fmt.Fprintln(os.Stderr, "claude MUST NOT receive --bare")
		os.Exit(2)
	}
	if flagValue(args, "--input-format") != "stream-json" || flagValue(args, "--output-format") != "stream-json" {
		fmt.Fprintln(os.Stderr, "claude missing stream-json flags")
		os.Exit(2)
	}

	resumeID := flagValue(args, "--resume")
	sessionID := resumeID
	if sessionID == "" {
		sessionID = "cc_sess_new_0001"
	}

	emit := func(v any) {
		raw, _ := json.Marshal(v)
		_, _ = fmt.Fprintln(os.Stdout, string(raw))
	}

	// 若模拟不存在会话 --resume，按 M0 实测直接输出 startup_failure_reason:"resume_target_not_found" 并 exit 1。
	if os.Getenv("FAKE_RESUME_NOT_FOUND") == "1" {
		emit(map[string]any{
			"type":                   "result",
			"subtype":                "error_during_execution",
			"is_error":               true,
			"session_id":             resumeID,
			"errors":                 []string{"No conversation found with session ID: " + resumeID},
			"startup_failure_reason": "resume_target_not_found",
		})
		os.Exit(1)
	}

	sc := bufio.NewScanner(os.Stdin)
	turn := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var in map[string]any
		if err := json.Unmarshal([]byte(line), &in); err != nil {
			os.Exit(1)
		}
		switch in["type"] {
		case "control_request":
			if os.Getenv("FAKE_HANDSHAKE_HANG") == "1" {
				time.Sleep(5 * time.Second)
				continue
			}
			reqID, _ := in["request_id"].(string)
			respSess := sessionID
			if os.Getenv("FAKE_MISMATCH_INIT") == "1" {
				respSess = "cc_wrong_sess_999"
			}
			emit(map[string]any{
				"type": "control_response",
				"response": map[string]any{
					"subtype":    "success",
					"request_id": reqID,
					"response": map[string]any{
						"session_id":    respSess,
						"session_state": "idle",
					},
				},
			})
		case "user":
			msg, _ := in["message"].(map[string]any)
			if msg["role"] != "user" {
				fmt.Fprintln(os.Stderr, "Expected message role 'user'")
				os.Exit(1)
			}
			content, _ := msg["content"].(string)
			turn++

			if strings.Contains(content, "TRIGGER_CRASH") {
				emit(map[string]any{
					"type":       "stream_event",
					"session_id": sessionID,
					"event": map[string]any{
						"type":  "content_block_delta",
						"delta": map[string]any{"type": "text_delta", "text": "cc-partial"},
					},
				})
				os.Exit(1)
			}

			emit(map[string]any{
				"type":       "stream_event",
				"session_id": sessionID,
				"event": map[string]any{
					"type":  "content_block_delta",
					"delta": map[string]any{"type": "text_delta", "text": "cc-delta:"},
				},
			})
			emit(map[string]any{
				"type":       "assistant",
				"session_id": sessionID,
				"message": map[string]any{
					"content": []map[string]any{
						{"type": "tool_use", "name": "Bash", "input": map[string]any{"command": "go vet ./..."}},
					},
				},
			})
			emit(map[string]any{
				"type":       "result",
				"subtype":    "success",
				"is_error":   false,
				"session_id": sessionID,
				"uuid":       fmt.Sprintf("cc_turn_%d", turn),
				"result":     fmt.Sprintf("cc-turn-%d:%s", turn, content),
			})
		}
	}
}

func runFakeSolHelper(args []string) {
	if len(args) < 3 || args[0] != "app-server" || args[1] != "--listen" || args[2] != "stdio://" {
		fmt.Fprintf(os.Stderr, "unexpected codex app-server args: %v\n", args)
		os.Exit(2)
	}

	emit := func(v any) {
		raw, _ := json.Marshal(v)
		_, _ = fmt.Fprintln(os.Stdout, string(raw))
	}

	sc := bufio.NewScanner(os.Stdin)
	activeThread := ""
	turn := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var msg jsonRPCMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			continue
		}
		switch msg.Method {
		case "initialize":
			emit(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{"serverInfo": map[string]string{"name": "fake-codex"}},
			})
		case "initialized":
			// notification
		case "thread/start":
			activeThread = "codex_thread_new_001"
			emit(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{"thread": map[string]string{"id": activeThread}},
			})
		case "thread/resume":
			var p struct {
				ThreadID string `json:"threadId"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			if os.Getenv("FAKE_RESUME_NOT_FOUND") == "1" {
				emit(map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32004, "message": "thread not found"},
				})
				continue
			}
			activeThread = p.ThreadID
			if os.Getenv("FAKE_MISMATCH_INIT") == "1" {
				activeThread = "codex_thread_wrong_999"
			}
			emit(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{"threadId": activeThread},
			})
		case "turn/start":
			var p struct {
				ThreadID string `json:"threadId"`
				Input    []struct {
					Text string `json:"text"`
				} `json:"input"`
			}
			_ = json.Unmarshal(msg.Params, &p)
			text := ""
			if len(p.Input) > 0 {
				text = p.Input[0].Text
			}
			turn++
			turnID := fmt.Sprintf("sol_turn_%d", turn)
			emit(map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{"threadId": activeThread, "turn": map[string]string{"id": turnID}},
			})
			if strings.Contains(text, "TRIGGER_CRASH") {
				emit(map[string]any{
					"jsonrpc": "2.0",
					"method":  "item/agentMessage/delta",
					"params":  map[string]any{"delta": "sol-partial"},
				})
				os.Exit(1)
			}
			emit(map[string]any{
				"jsonrpc": "2.0",
				"method":  "item/agentMessage/delta",
				"params":  map[string]any{"delta": "sol-delta:"},
			})
			emit(map[string]any{
				"jsonrpc": "2.0",
				"method":  "item/started",
				"params":  map[string]any{"item": map[string]string{"type": "commandExecution", "command": "go test ./..."}},
			})
			emit(map[string]any{
				"jsonrpc": "2.0",
				"method":  "turn/completed",
				"params": map[string]any{
					"threadId": activeThread,
					"turn": map[string]any{
						"id":     turnID,
						"status": "completed",
						"answer": fmt.Sprintf("sol-turn-%d:%s", turn, text),
					},
				},
			})
		}
	}
}

func TestResolveExecutableWindowsPriorityAndRejectPS1(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()

	writeDummy := func(path string) {
		if err := os.WriteFile(path, []byte("dummy"), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}

	// 1. 同目录同时存在 claude.ps1 与 claude.cmd -> 必须解析到 claude.cmd，绕过 .ps1。
	writeDummy(filepath.Join(dir1, "claude.ps1"))
	writeDummy(filepath.Join(dir1, "claude.cmd"))
	got, err := ResolveExecutable("claude", ResolveOptions{GOOS: "windows", PathEnv: dir1})
	if err != nil {
		t.Fatalf("ResolveExecutable(claude): %v", err)
	}
	if !strings.EqualFold(filepath.Base(got), "claude.cmd") {
		t.Fatalf("expected claude.cmd, got %q", got)
	}

	// 2. .exe 优先级高于 .cmd 与 .bat。
	writeDummy(filepath.Join(dir1, "agy.bat"))
	writeDummy(filepath.Join(dir1, "agy.cmd"))
	writeDummy(filepath.Join(dir1, "agy.exe"))
	gotExe, err := ResolveExecutable("agy", ResolveOptions{GOOS: "windows", PathEnv: dir1})
	if err != nil || !strings.EqualFold(filepath.Base(gotExe), "agy.exe") {
		t.Fatalf("expected agy.exe highest priority, got %q err=%v", gotExe, err)
	}

	// 3. 仅有 .ps1 时必须显式拒绝（ErrPowerShellScriptBlocked）。
	writeDummy(filepath.Join(dir2, "onlyps.ps1"))
	if _, err := ResolveExecutable("onlyps", ResolveOptions{GOOS: "windows", PathEnv: dir2}); !errors.Is(err, ErrPowerShellScriptBlocked) {
		t.Fatalf("expected ErrPowerShellScriptBlocked for .ps1-only command, got %v", err)
	}

	// 4. 显式传入 .ps1 路径直接拒绝。
	if _, err := ResolveExecutable(filepath.Join(dir2, "onlyps.ps1"), ResolveOptions{GOOS: "windows"}); !errors.Is(err, ErrPowerShellScriptBlocked) {
		t.Fatalf("expected ErrPowerShellScriptBlocked for explicit .ps1, got %v", err)
	}
}

func TestAgyRunnerMultiTurnCrashResumeMismatchAndStop(t *testing.T) {
	newRunner := func(extraEnv ...string) *NDJSONRunner {
		r, err := NewNDJSONRunner(NDJSONRunnerConfig{
			Codec:           NewAgyCodec(false),
			Command:         os.Args[0],
			PreArgs:         []string{"-test.run=TestEngineHelperProcess", "--", "agy"},
			Env:             append([]string{"GO_WANT_ENGINE_HELPER=1"}, extraEnv...),
			StartupTimeout:  5 * time.Second,
			ShutdownTimeout: 2 * time.Second,
		})
		if err != nil {
			t.Fatalf("NewNDJSONRunner: %v", err)
		}
		return r
	}

	// 1. 正常多轮流式输出 + tool_event。
	r := newRunner()
	defer func() { _ = r.Stop(context.Background()) }()

	var deltas []string
	var tools []string
	res1, err := r.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "conv_agy_live_001",
		Content:         "first-turn",
		OnDelta:         func(d string) { deltas = append(deltas, d) },
		OnToolEvent:     func(name, sum string) { tools = append(tools, name+":"+sum) },
	})
	if err != nil || res1.Status != protocol.InputCompleted || res1.Answer != "agy-turn-1:first-turn" {
		t.Fatalf("agy turn 1 failed: res=%+v err=%v", res1, err)
	}
	if len(deltas) < 2 || len(tools) != 1 || tools[0] != "run_command:go test ./..." {
		t.Fatalf("unexpected agy stream callbacks deltas=%v tools=%v", deltas, tools)
	}

	// 同进程第二轮复用（turn 计数应递增为 2）。
	res2, err := r.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "conv_agy_live_001",
		Content:         "second-turn",
	})
	if err != nil || res2.Status != protocol.InputCompleted || res2.Answer != "agy-turn-2:second-turn" {
		t.Fatalf("agy turn 2 failed: res=%+v err=%v", res2, err)
	}

	// 2. 异常崩溃转 uncertain（禁止重放）。
	resCrash, errCrash := r.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "conv_agy_live_001",
		Content:         "TRIGGER_CRASH",
	})
	if errCrash == nil || resCrash.Status != protocol.InputUncertain {
		t.Fatalf("expected uncertain + error on agy crash, got res=%+v err=%v", resCrash, errCrash)
	}

	// 3. Stop() 后拒绝后续写入。
	if err := r.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	resStopped, errStopped := r.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "conv_agy_live_001",
		Content:         "after-stop",
	})
	if errStopped != nil || resStopped.Status != protocol.InputCancelled {
		t.Fatalf("expected cancelled after Stop(), got res=%+v err=%v", resStopped, errStopped)
	}

	// 4. resume conversation_id 不匹配快速失败。
	rMis := newRunner("FAKE_MISMATCH_INIT=1")
	defer func() { _ = rMis.Stop(context.Background()) }()
	resMis, errMis := rMis.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "conv_expected_001",
		Content:         "hello",
	})
	if errMis != nil || resMis.Status != protocol.InputFailed || !strings.Contains(resMis.Message, "mismatch") {
		t.Fatalf("expected fast-fail on agy conversation_id mismatch, got res=%+v err=%v", resMis, errMis)
	}
}

func TestClaudeRunnerMultiTurnCrashResumeNotFoundAndStop(t *testing.T) {
	newRunner := func(extraEnv ...string) *NDJSONRunner {
		r, err := NewNDJSONRunner(NDJSONRunnerConfig{
			Codec:           NewClaudeCodec(),
			Command:         os.Args[0],
			PreArgs:         []string{"-test.run=TestEngineHelperProcess", "--", "claude"},
			Env:             append([]string{"GO_WANT_ENGINE_HELPER=1"}, extraEnv...),
			StartupTimeout:  5 * time.Second,
			ShutdownTimeout: 2 * time.Second,
		})
		if err != nil {
			t.Fatalf("NewNDJSONRunner: %v", err)
		}
		return r
	}

	// 1. 正常 control_request(initialize) 握手 + 多轮流式输出 + tool_event。
	r := newRunner()
	defer func() { _ = r.Stop(context.Background()) }()

	var deltas []string
	var tools []string
	res1, err := r.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "cc_sess_live_0001",
		Content:         "check-1",
		OnDelta:         func(d string) { deltas = append(deltas, d) },
		OnToolEvent:     func(name, sum string) { tools = append(tools, name) },
	})
	if err != nil || res1.Status != protocol.InputCompleted || res1.Answer != "cc-turn-1:check-1" {
		t.Fatalf("claude turn 1 failed: res=%+v err=%v", res1, err)
	}
	if len(deltas) != 1 || len(tools) != 1 || tools[0] != "Bash" {
		t.Fatalf("unexpected claude callbacks deltas=%v tools=%v", deltas, tools)
	}

	res2, err := r.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "cc_sess_live_0001",
		Content:         "check-2",
	})
	if err != nil || res2.Status != protocol.InputCompleted || res2.Answer != "cc-turn-2:check-2" {
		t.Fatalf("claude turn 2 failed: res=%+v err=%v", res2, err)
	}

	// 2. 异常崩溃转 uncertain。
	resCrash, errCrash := r.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "cc_sess_live_0001",
		Content:         "TRIGGER_CRASH",
	})
	if errCrash == nil || resCrash.Status != protocol.InputUncertain {
		t.Fatalf("expected uncertain on claude crash, got res=%+v err=%v", resCrash, errCrash)
	}

	// 3. Stop() 停写。
	_ = r.Stop(context.Background())
	resAfter, _ := r.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "cc_sess_live_0001",
		Content:         "blocked",
	})
	if resAfter.Status != protocol.InputCancelled {
		t.Fatalf("expected cancelled after Stop(), got %+v", resAfter)
	}

	// 4. startup_failure_reason:"resume_target_not_found" 快速失败。
	rNotFound := newRunner("FAKE_RESUME_NOT_FOUND=1")
	defer func() { _ = rNotFound.Stop(context.Background()) }()
	resNF, errNF := rNotFound.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "00000000-0000-0000-0000-000000000000",
		Content:         "hello",
	})
	if errNF != nil || resNF.Status != protocol.InputFailed || !strings.Contains(resNF.Message, "resume_target_not_found") {
		t.Fatalf("expected fast-fail resume_target_not_found, got res=%+v err=%v", resNF, errNF)
	}

	// 5. 启动握手超时发生在写入用户输入之前，必须归类为 failed 而非 uncertain（不锁死整条会话）。
	rHang, err := NewNDJSONRunner(NDJSONRunnerConfig{
		Codec:           NewClaudeCodec(),
		Command:         os.Args[0],
		PreArgs:         []string{"-test.run=TestEngineHelperProcess", "--", "claude"},
		Env:             []string{"GO_WANT_ENGINE_HELPER=1", "FAKE_HANDSHAKE_HANG=1"},
		StartupTimeout:  150 * time.Millisecond,
		ShutdownTimeout: 500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewNDJSONRunner hang: %v", err)
	}
	defer func() { _ = rHang.Stop(context.Background()) }()
	resHang, errHang := rHang.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "cc_sess_live_0001",
		Content:         "never sent",
	})
	if errHang != nil || resHang.Status != protocol.InputFailed || !strings.Contains(resHang.Message, "initialize handshake failed") {
		t.Fatalf("expected pre-send handshake timeout to be InputFailed (not uncertain), got res=%+v err=%v", resHang, errHang)
	}
}

func TestSolAdapterStdioAndWSFullLifecycle(t *testing.T) {
	newStdio := func(extraEnv ...string) *SolAdapter {
		return NewSolAdapter(SolAdapterConfig{
			Command:         os.Args[0],
			PreArgs:         []string{"-test.run=TestEngineHelperProcess", "--", "sol"},
			Env:             append([]string{"GO_WANT_ENGINE_HELPER=1"}, extraEnv...),
			StartupTimeout:  5 * time.Second,
			ShutdownTimeout: 2 * time.Second,
		})
	}

	// 1. stdio 续跑多轮 + 流式回调 + 工具事件。
	sol := newStdio()
	defer func() { _ = sol.Stop(context.Background()) }()

	var deltas []string
	var tools []string
	res1, err := sol.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "codex_thread_0001",
		Content:         "step-1",
		OnDelta:         func(d string) { deltas = append(deltas, d) },
		OnToolEvent:     func(name, sum string) { tools = append(tools, name+":"+sum) },
	})
	if err != nil || res1.Status != protocol.InputCompleted || res1.Answer != "sol-turn-1:step-1" {
		t.Fatalf("sol turn 1 failed: res=%+v err=%v", res1, err)
	}
	if len(deltas) != 1 || len(tools) != 1 || !strings.Contains(tools[0], "commandExecution") {
		t.Fatalf("unexpected sol callbacks deltas=%v tools=%v", deltas, tools)
	}

	res2, err := sol.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "codex_thread_0001",
		Content:         "step-2",
	})
	if err != nil || res2.Status != protocol.InputCompleted || res2.Answer != "sol-turn-2:step-2" {
		t.Fatalf("sol turn 2 failed: res=%+v err=%v", res2, err)
	}

	// 2. 崩溃转 uncertain。
	resCrash, errCrash := sol.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "codex_thread_0001",
		Content:         "TRIGGER_CRASH",
	})
	if errCrash == nil || resCrash.Status != protocol.InputUncertain {
		t.Fatalf("expected uncertain on sol crash, got res=%+v err=%v", resCrash, errCrash)
	}

	// 3. Stop() 停写。
	_ = sol.Stop(context.Background())
	resStop, _ := sol.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "codex_thread_0001",
		Content:         "nope",
	})
	if resStop.Status != protocol.InputCancelled {
		t.Fatalf("expected cancelled after Stop(), got %+v", resStop)
	}

	// 4. 新建线程（NativeSessionID == ""）并验证 ActiveThreadID。
	solNew := newStdio()
	defer func() { _ = solNew.Stop(context.Background()) }()
	resNew, errNew := solNew.Execute(context.Background(), worker.ExecRequest{
		Content: "start-fresh",
	})
	if errNew != nil || resNew.Status != protocol.InputCompleted || solNew.ActiveThreadID() != "codex_thread_new_001" {
		t.Fatalf("sol thread/start failed: res=%+v thread=%q err=%v", resNew, solNew.ActiveThreadID(), errNew)
	}

	// 5. thread_id 不匹配快速失败。
	solMis := newStdio("FAKE_MISMATCH_INIT=1")
	defer func() { _ = solMis.Stop(context.Background()) }()
	resMis, errMis := solMis.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "codex_thread_expected",
		Content:         "hi",
	})
	if errMis != nil || resMis.Status != protocol.InputFailed || !strings.Contains(resMis.Message, "mismatch") {
		t.Fatalf("expected fast-fail on sol thread_id mismatch, got res=%+v err=%v", resMis, errMis)
	}

	// 6. WS 传输模式（ws://127.0.0.1:<port>）单轮闭环验证。
	wsSrv := httptest.NewServer(fakeSolAppServerWSHandler())
	defer wsSrv.Close()
	wsEndpoint := "ws" + strings.TrimPrefix(wsSrv.URL, "http")

	solWS := NewSolAdapter(SolAdapterConfig{
		Endpoint:        wsEndpoint,
		StartupTimeout:  5 * time.Second,
		ShutdownTimeout: 2 * time.Second,
	})
	defer func() { _ = solWS.Stop(context.Background()) }()

	resWS, errWS := solWS.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: "codex_ws_thread_01",
		Content:         "over-ws",
	})
	if errWS != nil || resWS.Status != protocol.InputCompleted || resWS.Answer != "sol-ws:over-ws" {
		t.Fatalf("sol ws execute failed: res=%+v err=%v", resWS, errWS)
	}
}

func TestSolProvisionerPrepareStartResumeAndMismatch(t *testing.T) {
	wsDir := t.TempDir()
	binding := state.Binding{
		LinkID:    "lnk_sol_prov_000001",
		LocalRoot: wsDir,
	}

	// 1. targetSessionID 为空 -> thread/start 获取新 thread_id 并直接可执行首轮。
	prov := NewSolProvisioner(FactoryOptions{
		SolCommand: os.Args[0],
		SolPreArgs: []string{"-test.run=TestEngineHelperProcess", "--", "sol"},
		SolEnv:     []string{"GO_WANT_ENGINE_HELPER=1"},
	})
	execNew, newThread, err := prov(context.Background(), binding, "")
	if err != nil {
		t.Fatalf("SolProvisioner thread/start failed: %v", err)
	}
	defer func() { _ = execNew.Stop(context.Background()) }()
	if newThread != "codex_thread_new_001" {
		t.Fatalf("expected codex_thread_new_001, got %q", newThread)
	}
	res, err := execNew.Execute(context.Background(), worker.ExecRequest{
		NativeSessionID: newThread,
		Content:         "after-prepare",
	})
	if err != nil || res.Status != protocol.InputCompleted || res.Answer != "sol-turn-1:after-prepare" {
		t.Fatalf("Execute after PrepareSession failed: res=%+v err=%v", res, err)
	}

	// 2. 指定 targetSessionID -> thread/resume 校验一致。
	execResume, resumedThread, err := prov(context.Background(), binding, "codex_thread_target_01")
	if err != nil {
		t.Fatalf("SolProvisioner thread/resume failed: %v", err)
	}
	defer func() { _ = execResume.Stop(context.Background()) }()
	if resumedThread != "codex_thread_target_01" {
		t.Fatalf("expected codex_thread_target_01, got %q", resumedThread)
	}

	// 3. thread/resume 返回不一致 ID -> 失败并清理资源。
	provMis := NewSolProvisioner(FactoryOptions{
		SolCommand: os.Args[0],
		SolPreArgs: []string{"-test.run=TestEngineHelperProcess", "--", "sol"},
		SolEnv:     []string{"GO_WANT_ENGINE_HELPER=1", "FAKE_MISMATCH_INIT=1"},
	})
	if execMis, _, err := provMis(context.Background(), binding, "codex_thread_expected_9"); err == nil || execMis != nil {
		t.Fatalf("expected mismatch error from SolProvisioner, got exec=%v err=%v", execMis, err)
	}
}

func fakeSolAppServerWSHandler() http.Handler {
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

		writeText := func(v any) {
			payload, _ := json.Marshal(v)
			hdr := []byte{0x81}
			if len(payload) <= 125 {
				hdr = append(hdr, byte(len(payload)))
			} else {
				hdr = append(hdr, 126, byte(len(payload)>>8), byte(len(payload)))
			}
			_, _ = rw.Write(hdr)
			_, _ = rw.Write(payload)
			_ = rw.Flush()
		}

		activeThread := ""
		for {
			var hdr [2]byte
			if _, err := io.ReadFull(rw.Reader, hdr[:]); err != nil {
				return
			}
			op := hdr[0] & 0x0f
			length := int(hdr[1] & 0x7f)
			if length == 126 {
				var ext [2]byte
				_, _ = io.ReadFull(rw.Reader, ext[:])
				length = int(binary.BigEndian.Uint16(ext[:]))
			}
			var mask [4]byte
			if _, err := io.ReadFull(rw.Reader, mask[:]); err != nil {
				return
			}
			payload := make([]byte, length)
			if _, err := io.ReadFull(rw.Reader, payload); err != nil {
				return
			}
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
			if op == 8 {
				return
			}
			if op != 1 {
				continue
			}
			var msg jsonRPCMessage
			if json.Unmarshal(payload, &msg) != nil {
				continue
			}
			switch msg.Method {
			case "initialize":
				writeText(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"ok": true}})
			case "thread/resume":
				var p struct {
					ThreadID string `json:"threadId"`
				}
				_ = json.Unmarshal(msg.Params, &p)
				activeThread = p.ThreadID
				writeText(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"threadId": activeThread}})
			case "turn/start":
				var p struct {
					Input []struct {
						Text string `json:"text"`
					} `json:"input"`
				}
				_ = json.Unmarshal(msg.Params, &p)
				text := ""
				if len(p.Input) > 0 {
					text = p.Input[0].Text
				}
				writeText(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": map[string]any{"threadId": activeThread, "turnId": "ws_t1"}})
				writeText(map[string]any{
					"jsonrpc": "2.0",
					"method":  "turn/completed",
					"params":  map[string]any{"threadId": activeThread, "turnId": "ws_t1", "status": "completed", "answer": "sol-ws:" + text},
				})
			}
		}
	})
}
