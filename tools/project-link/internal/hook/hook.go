package hook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"yia-link/internal/client"
	"yia-link/internal/ledger"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/workspace"
)

const (
	EventSessionStart = "SessionStart"
	EventPreToolUse   = "PreToolUse"
	EventPostToolUse  = "PostToolUse"
	EventStop         = "Stop"

	DecisionAllow    = "allow"
	DecisionDeny     = "deny"
	DecisionAsk      = "ask"
	DecisionForceAsk = "force_ask"

	DefaultOuterHookTimeout     = 30 * time.Second
	DefaultInnerApprovalTimeout = 20 * time.Second
)

// Event 是跨 agy / claude / codex 三端归一化后的内部 Lifecycle Hook 事件。
// CWD 与 TranscriptPath 严格只在本机使用，严禁上传至服务端。
type Event struct {
	RawEngine          string
	Engine             string
	EventName          string
	NativeSessionID    string
	CWD                string
	WorkspacePaths     []string
	TranscriptPath     string
	LastUserInput      string
	ToolID             string
	ToolName           string
	ToolArgs           json.RawMessage
	ToolError          string
	StepIdx            int
	ExecutionNum       int
	TerminationReason  string
	FullyIdle          bool
	ContinuationActive bool
}

// PreToolDecision 表示 PreToolUse 审批门禁决策。
type PreToolDecision struct {
	Decision string
	Reason   string
}

// ApprovalPolicy 为 M3 手机远程审批预留的策略接口；M2 默认使用本地放行或测试注入假策略。
type ApprovalPolicy interface {
	Evaluate(ctx context.Context, event Event) (PreToolDecision, error)
}

// AllowAllPolicy 是 M2 阶段默认的无阻塞本地放行策略。
type AllowAllPolicy struct{}

func (AllowAllPolicy) Evaluate(context.Context, Event) (PreToolDecision, error) {
	return PreToolDecision{Decision: DecisionAllow}, nil
}

// HookCodec 抽象引擎专属的 Hook stdin 解析与 stdout 编码。
type HookCodec interface {
	EngineName() string
	Decode(raw []byte, fallbackEvent string) (Event, error)
	EncodePreToolDecision(dec PreToolDecision) ([]byte, error)
	EncodeAck(event Event) ([]byte, error)
}

// NewCodec 根据 --engine 参数返回对应的薄转换器。
func NewCodec(rawEngine string) (HookCodec, error) {
	switch strings.ToLower(strings.TrimSpace(rawEngine)) {
	case "agy", "neon", "antigravity":
		return AgyHookCodec{}, nil
	case "claude", "cc":
		return ClaudeCodexHookCodec{rawEngine: "claude", engine: protocol.EngineCC}, nil
	case "codex", "sol":
		return ClaudeCodexHookCodec{rawEngine: "codex", engine: protocol.EngineSol}, nil
	default:
		return nil, fmt.Errorf("unsupported hook engine %q (expected agy|claude|codex)", rawEngine)
	}
}

// ---- AgyHookCodec（camelCase stdin + 严格 protojson stdout） ----

type agyToolCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type agyHookInput struct {
	ConversationID        string       `json:"conversationId"`
	WorkspacePaths        []string     `json:"workspacePaths"`
	TranscriptPath        string       `json:"transcriptPath"`
	ArtifactDirectoryPath string       `json:"artifactDirectoryPath"`
	ModelName             string       `json:"modelName"`
	LastUserInput         string       `json:"lastUserInput"`
	HookEventName         string       `json:"hookEventName"`
	CWD                   string       `json:"cwd"`
	ToolCall              *agyToolCall `json:"toolCall"`
	StepIdx               int          `json:"stepIdx"`
	Error                 string       `json:"error"`
	ExecutionNum          int          `json:"executionNum"`
	TerminationReason     string       `json:"terminationReason"`
	FullyIdle             bool         `json:"fullyIdle"`
	ContinuationActive    bool         `json:"continuationActive"`
}

// agyPreToolOutput 严格遵守 agy protojson 契约，不携带任何未知键（否则 agy 会反序列化失败并 fail-open）。
type agyPreToolOutput struct {
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
}

// AgyHookCodec 实现 Neon（agy 1.6.0）的 camelCase + 严格 protojson Hook 编解码。
type AgyHookCodec struct{}

func (AgyHookCodec) EngineName() string { return "agy" }

func (AgyHookCodec) Decode(raw []byte, fallbackEvent string) (Event, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return Event{}, errors.New("empty agy hook stdin")
	}
	var in agyHookInput
	if err := json.Unmarshal([]byte(trimmed), &in); err != nil {
		return Event{}, fmt.Errorf("decode agy hook stdin: %w", err)
	}
	evName := strings.TrimSpace(in.HookEventName)
	if evName == "" {
		evName = strings.TrimSpace(fallbackEvent)
	}
	cwd := strings.TrimSpace(in.CWD)
	if cwd == "" && len(in.WorkspacePaths) > 0 {
		cwd = strings.TrimSpace(in.WorkspacePaths[0])
	}
	ev := Event{
		RawEngine:          "agy",
		Engine:             protocol.EngineNeon,
		EventName:          evName,
		NativeSessionID:    strings.TrimSpace(in.ConversationID),
		CWD:                cwd,
		WorkspacePaths:     in.WorkspacePaths,
		TranscriptPath:     strings.TrimSpace(in.TranscriptPath),
		LastUserInput:      strings.TrimSpace(in.LastUserInput),
		ToolError:          strings.TrimSpace(in.Error),
		StepIdx:            in.StepIdx,
		ExecutionNum:       in.ExecutionNum,
		TerminationReason:  strings.TrimSpace(in.TerminationReason),
		FullyIdle:          in.FullyIdle,
		ContinuationActive: in.ContinuationActive,
	}
	if in.ToolCall != nil {
		ev.ToolID = strings.TrimSpace(in.ToolCall.ID)
		ev.ToolName = strings.TrimSpace(in.ToolCall.Name)
		ev.ToolArgs = in.ToolCall.Args
	}
	return ev, nil
}

func (AgyHookCodec) EncodePreToolDecision(dec PreToolDecision) ([]byte, error) {
	d := normalizeAgyDecision(dec.Decision)
	out := agyPreToolOutput{
		Decision: d,
		Reason:   strings.TrimSpace(dec.Reason),
	}
	return json.Marshal(out)
}

func (AgyHookCodec) EncodeAck(Event) ([]byte, error) {
	return []byte("{}"), nil
}

func normalizeAgyDecision(d string) string {
	switch strings.ToLower(strings.TrimSpace(d)) {
	case DecisionAllow:
		return DecisionAllow
	case DecisionDeny:
		return DecisionDeny
	case DecisionAsk:
		return DecisionAsk
	case DecisionForceAsk:
		return DecisionForceAsk
	default:
		// 未知决策保守回退 deny（fail-closed）。
		return DecisionDeny
	}
}

// ---- ClaudeCodexHookCodec（snake_case stdin + {} / hookSpecificOutput stdout） ----

type claudeCodexHookInput struct {
	SessionID            string          `json:"session_id"`
	TranscriptPath       string          `json:"transcript_path"`
	CWD                  string          `json:"cwd"`
	HookEventName        string          `json:"hook_event_name"`
	Source               string          `json:"source"`
	ToolName             string          `json:"tool_name"`
	ToolInput            json.RawMessage `json:"tool_input"`
	ToolUseID            string          `json:"tool_use_id"`
	ToolResponse         json.RawMessage `json:"tool_response"`
	Error                string          `json:"error"`
	StopHookActive       bool            `json:"stop_hook_active"`
	LastAssistantMessage string          `json:"last_assistant_message"`
}

type claudeHookSpecificOutput struct {
	HookEventName            string `json:"hookEventName"`
	PermissionDecision       string `json:"permissionDecision"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}

type claudePreToolOutput struct {
	HookSpecificOutput *claudeHookSpecificOutput `json:"hookSpecificOutput,omitempty"`
}

// ClaudeCodexHookCodec 复用处理 Claude Code 与 Codex 的 snake_case Hook 契约。
type ClaudeCodexHookCodec struct {
	rawEngine string
	engine    string
}

func (c ClaudeCodexHookCodec) EngineName() string {
	if c.rawEngine != "" {
		return c.rawEngine
	}
	return "claude"
}

func (c ClaudeCodexHookCodec) Decode(raw []byte, fallbackEvent string) (Event, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return Event{}, errors.New("empty claude/codex hook stdin")
	}
	var in claudeCodexHookInput
	if err := json.Unmarshal([]byte(trimmed), &in); err != nil {
		return Event{}, fmt.Errorf("decode claude/codex hook stdin: %w", err)
	}
	evName := strings.TrimSpace(in.HookEventName)
	if evName == "" {
		evName = strings.TrimSpace(fallbackEvent)
	}
	engine := c.engine
	if engine == "" {
		engine = protocol.EngineCC
	}
	rawEngine := c.rawEngine
	if rawEngine == "" {
		rawEngine = "claude"
	}
	ev := Event{
		RawEngine:       rawEngine,
		Engine:          engine,
		EventName:       evName,
		NativeSessionID: strings.TrimSpace(in.SessionID),
		CWD:             strings.TrimSpace(in.CWD),
		TranscriptPath:  strings.TrimSpace(in.TranscriptPath),
		ToolID:          strings.TrimSpace(in.ToolUseID),
		ToolName:        strings.TrimSpace(in.ToolName),
		ToolArgs:        in.ToolInput,
		ToolError:       strings.TrimSpace(in.Error),
		FullyIdle:       evName == EventStop && !in.StopHookActive,
	}
	// 注意：严禁将 in.LastAssistantMessage 或 in.ToolResponse 写入 Event.LastUserInput 或 UserDecisions。
	return ev, nil
}

func (ClaudeCodexHookCodec) EncodePreToolDecision(dec PreToolDecision) ([]byte, error) {
	d := normalizeClaudeDecision(dec.Decision)
	reason := strings.TrimSpace(dec.Reason)
	if d == DecisionAllow && reason == "" {
		return []byte("{}"), nil
	}
	out := claudePreToolOutput{
		HookSpecificOutput: &claudeHookSpecificOutput{
			HookEventName:            EventPreToolUse,
			PermissionDecision:       d,
			PermissionDecisionReason: reason,
		},
	}
	return json.Marshal(out)
}

func (ClaudeCodexHookCodec) EncodeAck(Event) ([]byte, error) {
	return []byte("{}"), nil
}

func normalizeClaudeDecision(d string) string {
	switch strings.ToLower(strings.TrimSpace(d)) {
	case DecisionAllow:
		return DecisionAllow
	case DecisionDeny:
		return DecisionDeny
	case DecisionAsk, DecisionForceAsk:
		return DecisionAsk
	default:
		return DecisionDeny
	}
}

// ---- Hook 处理器与 PreToolUse 严格内部超时 fail-closed 门禁 ----

// EffectiveInnerTimeout 强制保证内部审批超时严格短于外层 hook timeout，
// 防止外层宿主先超时导致 agy 默认 fail-open 放行工具调用。
func EffectiveInnerTimeout(outer, inner time.Duration) time.Duration {
	if outer <= 0 {
		outer = DefaultOuterHookTimeout
	}
	if inner <= 0 {
		inner = DefaultInnerApprovalTimeout
	}
	if inner < outer {
		return inner
	}
	margin := outer / 4
	if margin > 2*time.Second {
		margin = 2 * time.Second
	}
	if margin <= 0 {
		margin = 1
	}
	effective := outer - margin
	if effective <= 0 {
		effective = outer / 2
	}
	if effective <= 0 {
		effective = 1
	}
	return effective
}

// HandleResult 汇总 Hook 执行的 stdout 载荷与进程退出码。
// 关键安全不变量：PreToolUse 超时或策略异常必须 ExitCode=0 且输出 deny，禁止非零退出触发 agy fail-open。
type HandleResult struct {
	ExitCode int
	Stdout   []byte
	Event    Event
	Decision *PreToolDecision
}

// Handler 负责把解析后的 Lifecycle Hook 事件落入本机状态、增量 SessionLedger 与审批门禁。
type Handler struct {
	Store                *state.Store
	Ledger               *ledger.Manager
	Client               client.DeviceClient
	Policy               ApprovalPolicy
	OuterHookTimeout     time.Duration
	InnerApprovalTimeout time.Duration
	Now                  func() time.Time
}

// Handle 执行一次 Hook 调用（解码 -> 业务处理 -> 编码输出）。
func (h *Handler) Handle(ctx context.Context, codec HookCodec, rawStdin []byte, fallbackEvent string) HandleResult {
	if codec == nil {
		return HandleResult{ExitCode: 1, Stdout: []byte("{}")}
	}
	ev, err := codec.Decode(rawStdin, fallbackEvent)
	if err != nil {
		// 若明确为 PreToolUse 但 stdin 解析失败，同样保守 exit 0 输出 deny（fail-closed）。
		if strings.EqualFold(strings.TrimSpace(fallbackEvent), EventPreToolUse) {
			dec := PreToolDecision{Decision: DecisionDeny, Reason: "failed to decode PreToolUse payload (fail-closed)"}
			out, _ := codec.EncodePreToolDecision(dec)
			return HandleResult{ExitCode: 0, Stdout: out, Decision: &dec}
		}
		return HandleResult{ExitCode: 1, Stdout: []byte("{}")}
	}

	switch ev.EventName {
	case EventPreToolUse:
		return h.handlePreToolUse(ctx, codec, ev)
	case EventSessionStart:
		h.recordSessionObservation(ev, protocol.WriterIdle)
		out, _ := codec.EncodeAck(ev)
		return HandleResult{ExitCode: 0, Stdout: out, Event: ev}
	case EventPostToolUse:
		h.recordSessionObservation(ev, protocol.WriterRunning)
		h.refreshLedgerBestEffort(ctx, ev)
		out, _ := codec.EncodeAck(ev)
		return HandleResult{ExitCode: 0, Stdout: out, Event: ev}
	case EventStop:
		writerState := protocol.WriterIdle
		if ev.ContinuationActive {
			writerState = protocol.WriterRunning
		} else if strings.EqualFold(ev.TerminationReason, "ERROR") || ev.ToolError != "" {
			writerState = protocol.WriterUncertain
		}
		h.recordSessionObservation(ev, writerState)
		h.refreshLedgerBestEffort(ctx, ev)
		out, _ := codec.EncodeAck(ev)
		return HandleResult{ExitCode: 0, Stdout: out, Event: ev}
	default:
		h.recordSessionObservation(ev, "")
		out, _ := codec.EncodeAck(ev)
		return HandleResult{ExitCode: 0, Stdout: out, Event: ev}
	}
}

func (h *Handler) handlePreToolUse(ctx context.Context, codec HookCodec, ev Event) HandleResult {
	h.recordSessionObservation(ev, protocol.WriterRunning)

	policy := h.Policy
	if policy == nil {
		policy = AllowAllPolicy{}
	}

	innerTimeout := EffectiveInnerTimeout(h.OuterHookTimeout, h.InnerApprovalTimeout)
	evalCtx, cancel := context.WithTimeout(ctx, innerTimeout)
	defer cancel()

	type evalOutcome struct {
		dec PreToolDecision
		err error
	}
	done := make(chan evalOutcome, 1)
	go func() {
		dec, err := policy.Evaluate(evalCtx, ev)
		done <- evalOutcome{dec: dec, err: err}
	}()

	var dec PreToolDecision
	select {
	case res := <-done:
		if res.err != nil {
			dec = PreToolDecision{
				Decision: DecisionDeny,
				Reason:   fmt.Sprintf("approval policy failed (fail-closed): %v", res.err),
			}
		} else {
			dec = res.dec
		}
	case <-evalCtx.Done():
		dec = PreToolDecision{
			Decision: DecisionDeny,
			Reason:   fmt.Sprintf("approval timed out after %s (fail-closed)", innerTimeout),
		}
	}

	out, err := codec.EncodePreToolDecision(dec)
	if err != nil {
		fallback := PreToolDecision{Decision: DecisionDeny, Reason: "failed to encode approval decision (fail-closed)"}
		out, _ = codec.EncodePreToolDecision(fallback)
		dec = fallback
	}
	return HandleResult{
		ExitCode: 0, // 强制 exit 0，彻底阻断 agy 对非零退出的 fail-open 回退。
		Stdout:   out,
		Event:    ev,
		Decision: &dec,
	}
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now().UTC()
	}
	return time.Now().UTC()
}

// FindActiveBinding 按精确会话身份不变量查找活跃绑定：
// 当 ev.NativeSessionID != "" 时必须严格匹配 (Engine, NativeSessionID)，绝不按工作区串刷其他会话；
// 仅在 ev.NativeSessionID == "" 时才允许按 (WorkspaceID, Engine) 兜底。
func FindActiveBinding(st *state.LocalState, ev Event) (state.Binding, bool) {
	if st == nil {
		return state.Binding{}, false
	}
	if ev.NativeSessionID != "" {
		return st.FindActiveBindingBySession(ev.Engine, ev.NativeSessionID)
	}
	if ev.CWD == "" {
		return state.Binding{}, false
	}
	canonical, err := workspace.CanonicalizeDir(ev.CWD)
	if err != nil {
		return state.Binding{}, false
	}
	wsID := workspace.ComputeWorkspaceID(canonical)
	b, ok := st.FindActiveBindingByWorkspace(wsID)
	if !ok {
		return state.Binding{}, false
	}
	if ev.Engine != "" && b.Engine != ev.Engine {
		return state.Binding{}, false
	}
	return b, true
}

func (h *Handler) recordSessionObservation(ev Event, writerState string) {
	if h.Store == nil {
		return
	}
	if ev.NativeSessionID == "" && ev.CWD == "" {
		return
	}
	wsID := ""
	if ev.CWD != "" {
		if canonical, err := workspace.CanonicalizeDir(ev.CWD); err == nil {
			wsID = workspace.ComputeWorkspaceID(canonical)
		}
	}
	anchor := ""
	if ev.TranscriptPath != "" {
		anchor = ledger.ComputeTranscriptAnchorFromFile(ev.TranscriptPath)
	}
	now := h.now()
	_, _ = h.Store.Update(func(st *state.LocalState) error {
		if ev.NativeSessionID != "" {
			key := state.SessionKey(ev.Engine, ev.NativeSessionID)
			obs := st.ObservedSessions[key]
			obs.Engine = ev.Engine
			obs.NativeSessionID = ev.NativeSessionID
			if wsID != "" {
				obs.WorkspaceID = wsID
			}
			if ev.CWD != "" {
				obs.LocalCWD = ev.CWD
			}
			if ev.TranscriptPath != "" {
				obs.LocalTranscriptPath = ev.TranscriptPath
			}
			if ev.EventName != "" {
				obs.LastEvent = ev.EventName
			}
			if writerState != "" {
				obs.WriterState = writerState
			}
			if ev.LastUserInput != "" {
				obs.LastUserInput = ev.LastUserInput
			}
			if anchor != "" {
				obs.LogicalAnchor = anchor
			}
			obs.UpdatedAt = now
			st.ObservedSessions[key] = obs
		}

		// 若本机已对该会话开启双端互通，同步刷新本机绑定上的 transcriptPath 与 writerState。
		// 严格遵守精确会话身份不变量：NativeSessionID 非空时严禁按 WorkspaceID 兜底串刷同工作区其他会话。
		for id, b := range st.Bindings {
			if !b.Enabled {
				continue
			}
			matched := false
			if ev.NativeSessionID != "" {
				matched = b.Engine == ev.Engine && b.NativeSessionID == ev.NativeSessionID
			} else if wsID != "" {
				matched = b.WorkspaceID == wsID && b.Engine == ev.Engine
			}
			if matched {
				if ev.TranscriptPath != "" {
					b.LocalTranscriptPath = ev.TranscriptPath
				}
				if writerState != "" {
					b.WriterState = writerState
				}
				b.UpdatedAt = now
				st.Bindings[id] = b
			}
		}
		return nil
	})
}

func (h *Handler) refreshLedgerBestEffort(ctx context.Context, ev Event) {
	if h.Store == nil || h.Ledger == nil {
		return
	}
	st, err := h.Store.Load()
	if err != nil {
		return
	}
	binding, ok := FindActiveBinding(st, ev)
	if !ok {
		return
	}

	var cmds []protocol.LedgerCommandRecord
	if ev.EventName == EventPostToolUse {
		if cmdStr := extractCommandFromToolArgs(ev.ToolName, ev.ToolArgs); cmdStr != "" {
			exitCode := 0
			summary := "ok"
			if ev.ToolError != "" {
				exitCode = 1
				summary = ev.ToolError
			}
			cmds = append(cmds, protocol.LedgerCommandRecord{
				Command:    cmdStr,
				ExitCode:   exitCode,
				Summary:    summary,
				ExecutedAt: h.now(),
			})
		}
	}

	transcriptPath := ev.TranscriptPath
	if transcriptPath == "" {
		transcriptPath = binding.LocalTranscriptPath
	}

	// 严格不把工具输出或模型回复写入 Decisions；仅记录真实 git 状态、已验证命令与逻辑锚点。
	snap, err := h.Ledger.Capture(ctx, ledger.CaptureParams{
		LinkID:              binding.LinkID,
		Engine:              binding.Engine,
		NativeSessionID:     binding.NativeSessionID,
		SwitchEpoch:         binding.SwitchEpoch,
		WorkspaceRoot:       binding.LocalRoot,
		LocalTranscriptPath: transcriptPath,
		Commands:            cmds,
		Now:                 h.now(),
	})
	if err != nil || snap == nil {
		return
	}

	_, _ = h.Store.Update(func(s *state.LocalState) error {
		b, exists := s.Bindings[binding.LinkID]
		if !exists {
			return nil
		}
		b.LastLedgerSeq = snap.LedgerSeq
		b.LatestLedgerID = snap.LedgerID
		b.LatestLedgerDigest = snap.ContentSHA256
		b.UpdatedAt = h.now()
		s.Bindings[binding.LinkID] = b
		return nil
	})

	if h.Client != nil {
		uploadCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, _ = h.Client.UploadLedger(uploadCtx, protocol.LedgerViewToReq(binding.InstanceID, *snap))
	}
}

func extractCommandFromToolArgs(toolName string, rawArgs json.RawMessage) string {
	lowerName := strings.ToLower(strings.TrimSpace(toolName))
	if lowerName == "" || len(rawArgs) == 0 {
		return ""
	}
	isShellTool := lowerName == "bash" ||
		lowerName == "run_command" ||
		lowerName == "shell" ||
		lowerName == "shell_command" ||
		strings.Contains(lowerName, "command")
	if !isShellTool {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(rawArgs, &m); err != nil {
		return ""
	}
	for _, key := range []string{"CommandLine", "commandLine", "command", "cmd"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
