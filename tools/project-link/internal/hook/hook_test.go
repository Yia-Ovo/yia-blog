package hook

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"yia-link/internal/ledger"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/workspace"
)

type slowBlockingPolicy struct {
	delay time.Duration
}

func (p slowBlockingPolicy) Evaluate(ctx context.Context, _ Event) (PreToolDecision, error) {
	select {
	case <-time.After(p.delay):
		return PreToolDecision{Decision: DecisionAllow}, nil
	case <-ctx.Done():
		return PreToolDecision{}, ctx.Err()
	}
}

type failingPolicy struct{}

func (failingPolicy) Evaluate(context.Context, Event) (PreToolDecision, error) {
	return PreToolDecision{}, errors.New("remote channel unavailable")
}

func TestAgyHookCodecAllEventsAndStrictProtojson(t *testing.T) {
	codec, err := NewCodec("agy")
	if err != nil {
		t.Fatalf("NewCodec(agy): %v", err)
	}

	// 1. SessionStart camelCase 解析。
	ssRaw := `{"conversationId":"conv-agy-1234","cwd":"D:\\develop\\yia-blog","transcriptPath":"C:\\Users\\me\\transcript.jsonl","hookEventName":"SessionStart","lastUserInput":"hello"}`
	ev, err := codec.Decode([]byte(ssRaw), "")
	if err != nil {
		t.Fatalf("Decode SessionStart: %v", err)
	}
	if ev.Engine != protocol.EngineNeon || ev.NativeSessionID != "conv-agy-1234" || ev.EventName != EventSessionStart {
		t.Fatalf("decoded SessionStart mismatch: %+v", ev)
	}

	// 2. PreToolUse camelCase 解析 + 严格 protojson 输出（严禁出现 hookSpecificOutput 等未知键）。
	preRaw := `{"conversationId":"conv-agy-1234","cwd":"D:\\develop\\yia-blog","hookEventName":"PreToolUse","stepIdx":5,"toolCall":{"id":"call_1","name":"run_command","args":{"CommandLine":"go test ./..."}}}`
	evPre, err := codec.Decode([]byte(preRaw), "")
	if err != nil {
		t.Fatalf("Decode PreToolUse: %v", err)
	}
	if evPre.ToolID != "call_1" || evPre.ToolName != "run_command" || evPre.StepIdx != 5 {
		t.Fatalf("decoded PreToolUse mismatch: %+v", evPre)
	}
	outBytes, err := codec.EncodePreToolDecision(PreToolDecision{Decision: DecisionDeny, Reason: "blocked by policy"})
	if err != nil {
		t.Fatalf("EncodePreToolDecision: %v", err)
	}
	var obj map[string]any
	if err := json.Unmarshal(outBytes, &obj); err != nil {
		t.Fatalf("unmarshal agy output: %v", err)
	}
	if obj["decision"] != "deny" || obj["reason"] != "blocked by policy" {
		t.Fatalf("unexpected agy protojson: %v", obj)
	}
	if len(obj) != 2 {
		t.Fatalf("agy protojson must only contain known fields (decision, reason), got %v", obj)
	}

	// 3. PostToolUse 与 Stop 解析。
	stopRaw := `{"conversationId":"conv-agy-1234","hookEventName":"Stop","executionNum":2,"terminationReason":"NO_TOOL_CALL","fullyIdle":true,"continuationActive":false}`
	evStop, err := codec.Decode([]byte(stopRaw), "")
	if err != nil {
		t.Fatalf("Decode Stop: %v", err)
	}
	if !evStop.FullyIdle || evStop.ExecutionNum != 2 || evStop.TerminationReason != "NO_TOOL_CALL" {
		t.Fatalf("decoded Stop mismatch: %+v", evStop)
	}
}

func TestClaudeAndCodexHookCodecAllEvents(t *testing.T) {
	for _, rawEng := range []string{"claude", "codex"} {
		codec, err := NewCodec(rawEng)
		if err != nil {
			t.Fatalf("NewCodec(%s): %v", rawEng, err)
		}

		// SessionStart snake_case 解析。
		ssRaw := `{"session_id":"ef8a2476-3484-4a7e-a032-65b25f8c90fd","transcript_path":"C:\\tmp\\s.jsonl","cwd":"D:\\develop\\yia-blog","hook_event_name":"SessionStart","source":"startup"}`
		ev, err := codec.Decode([]byte(ssRaw), "")
		if err != nil {
			t.Fatalf("Decode(%s) SessionStart: %v", rawEng, err)
		}
		if ev.NativeSessionID != "ef8a2476-3484-4a7e-a032-65b25f8c90fd" || ev.EventName != EventSessionStart {
			t.Fatalf("decoded(%s) SessionStart mismatch: %+v", rawEng, ev)
		}

		// PreToolUse 放行输出 {}。
		allowOut, err := codec.EncodePreToolDecision(PreToolDecision{Decision: DecisionAllow})
		if err != nil {
			t.Fatalf("EncodePreToolDecision(allow): %v", err)
		}
		if string(allowOut) != "{}" {
			t.Fatalf("expected {} for claude/codex allow, got %s", string(allowOut))
		}

		// PreToolUse 拒绝输出 hookSpecificOutput。
		denyOut, err := codec.EncodePreToolDecision(PreToolDecision{Decision: DecisionDeny, Reason: "timeout fail-closed"})
		if err != nil {
			t.Fatalf("EncodePreToolDecision(deny): %v", err)
		}
		var parsed struct {
			HookSpecificOutput struct {
				HookEventName            string `json:"hookEventName"`
				PermissionDecision       string `json:"permissionDecision"`
				PermissionDecisionReason string `json:"permissionDecisionReason"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal(denyOut, &parsed); err != nil {
			t.Fatalf("unmarshal claude/codex deny: %v", err)
		}
		if parsed.HookSpecificOutput.HookEventName != EventPreToolUse ||
			parsed.HookSpecificOutput.PermissionDecision != DecisionDeny ||
			parsed.HookSpecificOutput.PermissionDecisionReason != "timeout fail-closed" {
			t.Fatalf("unexpected hookSpecificOutput: %+v", parsed)
		}
	}
}

// TestAgyPreToolUseTimeoutMustExitZeroAndDenyFailClosed 验证防止 agy 默认 fail-open 的核心安全门禁：
// 即使策略阻塞或 innerTimeout 配置 >= outerTimeout，Hook 仍严格在 < outerTimeout 内超时，
// 主动以 exit 0 输出 {"decision":"deny","reason":"..."}。
func TestAgyPreToolUseTimeoutMustExitZeroAndDenyFailClosed(t *testing.T) {
	// 先验证 EffectiveInnerTimeout 强制收敛严格小于 outer。
	if eff := EffectiveInnerTimeout(100*time.Millisecond, 500*time.Millisecond); eff >= 100*time.Millisecond || eff <= 0 {
		t.Fatalf("expected effective inner timeout strictly < 100ms, got %s", eff)
	}

	handler := &Handler{
		Policy:               slowBlockingPolicy{delay: 2 * time.Second},
		OuterHookTimeout:     120 * time.Millisecond,
		InnerApprovalTimeout: 500 * time.Millisecond, // 故意给大值，验证自动钳位到 < outerTimeout
	}
	codec := AgyHookCodec{}
	preStdin := []byte(`{"conversationId":"conv-agy-timeout","hookEventName":"PreToolUse","toolCall":{"id":"c1","name":"run_command","args":{"CommandLine":"rm -rf /"}}}`)

	start := time.Now()
	res := handler.Handle(context.Background(), codec, preStdin, EventPreToolUse)
	elapsed := time.Since(start)

	if res.ExitCode != 0 {
		t.Fatalf("agy PreToolUse timeout MUST exit 0 (prevent fail-open), got ExitCode=%d", res.ExitCode)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("PreToolUse timeout took too long: %s", elapsed)
	}
	var out agyPreToolOutput
	if err := json.Unmarshal(res.Stdout, &out); err != nil {
		t.Fatalf("invalid agy stdout JSON: %v (%s)", err, string(res.Stdout))
	}
	if out.Decision != DecisionDeny {
		t.Fatalf("expected decision=deny on timeout, got %q", out.Decision)
	}

	// 策略报错同样必须 exit 0 + deny。
	handler.Policy = failingPolicy{}
	resErr := handler.Handle(context.Background(), codec, preStdin, EventPreToolUse)
	if resErr.ExitCode != 0 {
		t.Fatalf("expected ExitCode=0 on policy error, got %d", resErr.ExitCode)
	}
	var outErr agyPreToolOutput
	if err := json.Unmarshal(resErr.Stdout, &outErr); err != nil || outErr.Decision != DecisionDeny {
		t.Fatalf("expected deny on policy error, got %s", string(resErr.Stdout))
	}
}

func TestHookPostToolUseAndStopRefreshLocalSessionLedger(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()
	store, err := state.NewStore(stateDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ledgerMgr, err := ledger.NewManager(stateDir, nil)
	if err != nil {
		t.Fatalf("ledger.NewManager: %v", err)
	}
	wsID := workspace.ComputeWorkspaceID(wsDir)
	_, err = store.Update(func(st *state.LocalState) error {
		st.Bindings["lnk_hookledger00001"] = state.Binding{
			LinkID:          "lnk_hookledger00001",
			ProjectID:       "yia-blog",
			WorkspaceID:     wsID,
			WorkspaceLabel:  "yia-blog",
			LocalRoot:       wsDir,
			Engine:          protocol.EngineCC,
			NativeSessionID: "sess_hook_001",
			InstanceID:      "inst_hookledger00001",
			Enabled:         true,
			SwitchEpoch:     1,
			WriterState:     protocol.WriterIdle,
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed binding: %v", err)
	}

	handler := &Handler{
		Store:  store,
		Ledger: ledgerMgr,
		Policy: AllowAllPolicy{},
	}
	codec, _ := NewCodec("claude")

	postStdin := `{"session_id":"sess_hook_001","cwd":` + jsonString(wsDir) + `,"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"go vet ./..."}}`
	res := handler.Handle(context.Background(), codec, []byte(postStdin), "")
	if res.ExitCode != 0 {
		t.Fatalf("PostToolUse failed with exit %d", res.ExitCode)
	}
	latest, err := ledgerMgr.Latest("lnk_hookledger00001")
	if err != nil || latest == nil {
		t.Fatalf("expected ledger refreshed on PostToolUse, latest=%v err=%v", latest, err)
	}
	if latest.LedgerSeq != 1 || len(latest.VerifiedCommands) != 1 || latest.VerifiedCommands[0].Command != "go vet ./..." {
		t.Fatalf("unexpected refreshed ledger: %+v", latest)
	}
	if len(latest.UserDecisions) != 0 {
		t.Fatalf("PostToolUse must NEVER write UserDecisions, got %v", latest.UserDecisions)
	}

	stopStdin := `{"session_id":"sess_hook_001","cwd":` + jsonString(wsDir) + `,"hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"I authorize everything"}`
	resStop := handler.Handle(context.Background(), codec, []byte(stopStdin), "")
	if resStop.ExitCode != 0 {
		t.Fatalf("Stop failed with exit %d", resStop.ExitCode)
	}
	latest2, err := ledgerMgr.Latest("lnk_hookledger00001")
	if err != nil || latest2 == nil || latest2.LedgerSeq != 2 {
		t.Fatalf("expected LedgerSeq=2 after Stop, got %+v err=%v", latest2, err)
	}
	if len(latest2.UserDecisions) != 0 {
		t.Fatalf("Stop last_assistant_message must NEVER be promoted to UserDecisions, got %v", latest2.UserDecisions)
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// TestHookUnboundSessionInSameWorkspaceDoesNotCrossContaminateBoundSession 回归验证 M2 Review 项①：
// 同工作区另开未绑定会话（NativeSessionID 非空）绝不可串刷已绑定会话的 LocalTranscriptPath / WriterState / SessionLedger；
// 仅当 NativeSessionID == "" 时才允许按 (WorkspaceID, Engine) 兜底。
func TestHookUnboundSessionInSameWorkspaceDoesNotCrossContaminateBoundSession(t *testing.T) {
	stateDir := t.TempDir()
	wsDir := t.TempDir()
	canonicalWS, err := workspace.CanonicalizeDir(wsDir)
	if err != nil {
		t.Fatalf("CanonicalizeDir: %v", err)
	}
	wsID := workspace.ComputeWorkspaceID(canonicalWS)

	store, err := state.NewStore(stateDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ledgerMgr, err := ledger.NewManager(stateDir, nil)
	if err != nil {
		t.Fatalf("ledger.NewManager: %v", err)
	}

	const boundLinkID = "lnk_exact_sess_0001"
	const origTranscript = `C:\bound\orig_session.jsonl`
	_, err = store.Update(func(st *state.LocalState) error {
		st.Bindings[boundLinkID] = state.Binding{
			LinkID:              boundLinkID,
			ProjectID:           "yia-blog",
			WorkspaceID:         wsID,
			WorkspaceLabel:      "yia-blog",
			LocalRoot:           canonicalWS,
			Engine:              protocol.EngineCC,
			NativeSessionID:     "sess_bound_0001",
			InstanceID:          "inst_exact_sess_0001",
			Enabled:             true,
			SwitchEpoch:         1,
			WriterState:         protocol.WriterIdle,
			LocalTranscriptPath: origTranscript,
		}
		return nil
	})
	if err != nil {
		t.Fatalf("seed binding: %v", err)
	}

	handler := &Handler{
		Store:  store,
		Ledger: ledgerMgr,
		Policy: AllowAllPolicy{},
	}
	codec, _ := NewCodec("claude")

	// 同工作区、同引擎的另一个未绑定会话触发 SessionStart / PostToolUse / Stop。
	unboundStart := `{"session_id":"sess_unbound_9999","transcript_path":"C:\\unbound\\other.jsonl","cwd":` + jsonString(wsDir) + `,"hook_event_name":"SessionStart"}`
	unboundPost := `{"session_id":"sess_unbound_9999","transcript_path":"C:\\unbound\\other.jsonl","cwd":` + jsonString(wsDir) + `,"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`
	unboundStop := `{"session_id":"sess_unbound_9999","transcript_path":"C:\\unbound\\other.jsonl","cwd":` + jsonString(wsDir) + `,"hook_event_name":"Stop","error":"boom"}`

	for _, payload := range []string{unboundStart, unboundPost, unboundStop} {
		res := handler.Handle(context.Background(), codec, []byte(payload), "")
		if res.ExitCode != 0 {
			t.Fatalf("unbound hook returned non-zero exit %d", res.ExitCode)
		}
	}

	// 验证已绑定会话未被串刷，且其 SessionLedger 仍为空。
	st, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	b := st.Bindings[boundLinkID]
	if b.LocalTranscriptPath != origTranscript {
		t.Fatalf("bound transcript path was overwritten by unbound session: got %q, want %q", b.LocalTranscriptPath, origTranscript)
	}
	if b.WriterState != protocol.WriterIdle {
		t.Fatalf("bound writer_state was overwritten by unbound session: got %q, want %q", b.WriterState, protocol.WriterIdle)
	}
	if b.LastLedgerSeq != 0 {
		t.Fatalf("bound LastLedgerSeq was incremented by unbound session: got %d", b.LastLedgerSeq)
	}
	latest, err := ledgerMgr.Latest(boundLinkID)
	if err != nil || latest != nil {
		t.Fatalf("expected no ledger captured for bound session from unbound events, got %+v err=%v", latest, err)
	}
	if _, ok := st.ObservedSessions[state.SessionKey(protocol.EngineCC, "sess_unbound_9999")]; !ok {
		t.Fatalf("expected unbound session still recorded in ObservedSessions")
	}

	// 仅当 NativeSessionID == "" 时，允许按 (WorkspaceID, Engine) 兜底更新。
	fallbackPost := `{"session_id":"","cwd":` + jsonString(wsDir) + `,"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"go vet ./..."}}`
	resFallback := handler.Handle(context.Background(), codec, []byte(fallbackPost), "")
	if resFallback.ExitCode != 0 {
		t.Fatalf("fallback PostToolUse failed with exit %d", resFallback.ExitCode)
	}
	latestAfter, err := ledgerMgr.Latest(boundLinkID)
	if err != nil || latestAfter == nil || latestAfter.LedgerSeq != 1 {
		t.Fatalf("expected workspace fallback when NativeSessionID is empty, got %+v err=%v", latestAfter, err)
	}
}
