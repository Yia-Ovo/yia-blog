package hook

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yia-link/internal/protocol"
)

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
