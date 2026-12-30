package hook

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yia-link/internal/protocol"
)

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
