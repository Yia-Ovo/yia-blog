package hook

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"yia-link/internal/client"
	"yia-link/internal/ledger"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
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
