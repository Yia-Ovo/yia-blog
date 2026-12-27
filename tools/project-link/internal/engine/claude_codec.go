package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"yia-link/internal/protocol"
)

// ClaudeCodec 实现 Claude Code（CC 2.1.351）的 stream-json 协议薄编解码器（严格按 M0 6.1/6.2 实测）：
// - 必传 -p --verbose + --input-format stream-json --output-format stream-json [--resume <id>]；
// - 严禁传 --bare（否则会跳过 settings 与 Lifecycle Hooks）；
// - 支持通过 control_request(initialize) 主动探活握手；
// - 输入顶层判别键为 "type":"user" 且 message.role == "user" 必填；
// - 解析扁平 result 并识别 startup_failure_reason:"resume_target_not_found" 快速失败。
type ClaudeCodec struct{}

// NewClaudeCodec 创建 ClaudeCodec。
func NewClaudeCodec() *ClaudeCodec {
	return &ClaudeCodec{}
}

func (c *ClaudeCodec) Engine() string {
	return protocol.EngineCC
}

func (c *ClaudeCodec) DefaultCommand() string {
	return "claude"
}

func (c *ClaudeCodec) BuildArgs(sessionID string) []string {
	args := []string{
		"-p",
		"--verbose",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
	}
	if id := strings.TrimSpace(sessionID); id != "" {
		args = append(args, "--resume", id)
	}
	return args
}

type claudeControlRequest struct {
	Type      string                 `json:"type"`
	RequestID string                 `json:"request_id"`
	Request   map[string]interface{} `json:"request"`
}

func (c *ClaudeCodec) Handshake(ctx context.Context, proc *ndjsonProcess, targetSessionID string) (string, error) {
	reqID, err := protocol.GenerateID("init")
	if err != nil {
		reqID = "init_cc_handshake_01"
	}
	payload, err := json.Marshal(claudeControlRequest{
		Type:      "control_request",
		RequestID: reqID,
		Request:   map[string]interface{}{"subtype": "initialize"},
	})
	if err != nil {
		return "", err
	}
	if err := proc.writeLine(payload); err != nil {
		return "", fmt.Errorf("claude send control_request(initialize): %w", err)
	}

	observedID := ""
	for {
		line, err := proc.readLine(ctx)
		if err != nil {
			return "", fmt.Errorf("claude initialize handshake failed: %w", err)
		}
		ev, decErr := c.DecodeLine(line)
		if decErr != nil {
			continue
		}
		switch ev.Kind {
		case StreamEventInit:
			if ev.SessionID != "" {
				if targetSessionID != "" && ev.SessionID != targetSessionID {
					return "", fmt.Errorf("%w: claude init session_id=%q != target %q", ErrSessionIDMismatch, ev.SessionID, targetSessionID)
				}
				observedID = ev.SessionID
			}
		case StreamEventControl:
			if ev.ControlRequestID == reqID || ev.ControlRequestID == "" {
				if !ev.ControlOK {
					return "", fmt.Errorf("claude control_request(initialize) rejected: %s", ev.ErrorMessage)
				}
				if ev.SessionID != "" {
					if targetSessionID != "" && ev.SessionID != targetSessionID {
						return "", fmt.Errorf("%w: claude control session_id=%q != target %q", ErrSessionIDMismatch, ev.SessionID, targetSessionID)
					}
					observedID = ev.SessionID
				}
				return observedID, nil
			}
		case StreamEventResult:
			if ev.StartupFailureReason == "resume_target_not_found" {
				msg := ev.ErrorMessage
				if msg == "" {
					msg = "No conversation found with target session_id"
				}
				return "", fmt.Errorf("%w: %s", ErrResumeTargetNotFound, msg)
			}
			if ev.ResultStatus == protocol.InputFailed {
				return "", fmt.Errorf("claude startup error: %s", ev.ErrorMessage)
			}
		case StreamEventFatal:
			return "", fmt.Errorf("%w: %s", ErrTerminalDiagnostic, ev.ErrorMessage)
		}
	}
}

type claudeUserInput struct {
	Type    string               `json:"type"`
	Message claudeUserInputEntry `json:"message"`
}

type claudeUserInputEntry struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (c *ClaudeCodec) EncodeUserMessage(content string) ([]byte, error) {
	if strings.TrimSpace(content) == "" {
		return nil, errors.New("empty user content")
	}
	return json.Marshal(claudeUserInput{
		Type: "user",
		Message: claudeUserInputEntry{
			Role:    "user",
			Content: content,
		},
	})
}

type claudeStreamLine struct {
	Type                 string                 `json:"type"`
	Subtype              string                 `json:"subtype"`
	SessionID            string                 `json:"session_id"`
	UUID                 string                 `json:"uuid"`
	IsError              bool                   `json:"is_error"`
	Result               string                 `json:"result"`
	Errors               []string               `json:"errors"`
	StartupFailureReason string                 `json:"startup_failure_reason"`
	Delta                string                 `json:"delta"`
	ToolName             string                 `json:"tool_name"`
	ToolSummary          string                 `json:"tool_summary"`
	Response             *claudeControlRespBody `json:"response"`
	Event                *claudeInnerEvent      `json:"event"`
	Message              *claudeAssistantMsg    `json:"message"`
}

type claudeControlRespBody struct {
	Subtype   string `json:"subtype"`
	RequestID string `json:"request_id"`
	Error     string `json:"error"`
	Response  struct {
		SessionID string `json:"session_id"`
	} `json:"response"`
}

type claudeInnerEvent struct {
	Type  string `json:"type"`
	Delta *struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta"`
	ContentBlock *struct {
		Type  string          `json:"type"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"content_block"`
}

type claudeAssistantMsg struct {
	Content []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
}

func (c *ClaudeCodec) DecodeLine(line []byte) (StreamEvent, error) {
	if event, terminal := decodeClaudeTerminalLine(line); terminal {
		return event, nil
	}
	var raw claudeStreamLine
	if err := json.Unmarshal(line, &raw); err != nil {
		return StreamEvent{}, err
	}

	switch strings.ToLower(strings.TrimSpace(raw.Type)) {
	case "control_response":
		if raw.Response == nil {
			return StreamEvent{Kind: StreamEventControl, ControlOK: false, ErrorMessage: "missing control_response body"}, nil
		}
		ok := strings.EqualFold(raw.Response.Subtype, "success")
		return StreamEvent{
			Kind:             StreamEventControl,
			ControlRequestID: strings.TrimSpace(raw.Response.RequestID),
			ControlOK:        ok,
			SessionID:        strings.TrimSpace(raw.Response.Response.SessionID),
			ErrorMessage:     strings.TrimSpace(raw.Response.Error),
		}, nil

	case "system":
		if strings.EqualFold(raw.Subtype, "init") {
			return StreamEvent{
				Kind:      StreamEventInit,
				SessionID: strings.TrimSpace(raw.SessionID),
			}, nil
		}
		return StreamEvent{Kind: StreamEventIgnore}, nil

	case "stream_event":
		if raw.Event != nil {
			if raw.Event.Delta != nil && raw.Event.Delta.Text != "" {
				return StreamEvent{
					Kind:      StreamEventDelta,
					SessionID: strings.TrimSpace(raw.SessionID),
					Delta:     raw.Event.Delta.Text,
				}, nil
			}
			if raw.Event.ContentBlock != nil && raw.Event.ContentBlock.Type == "tool_use" && raw.Event.ContentBlock.Name != "" {
				return StreamEvent{
					Kind:        StreamEventToolEvent,
					SessionID:   strings.TrimSpace(raw.SessionID),
					ToolName:    raw.Event.ContentBlock.Name,
					ToolSummary: string(raw.Event.ContentBlock.Input),
				}, nil
			}
		}
		if raw.Delta != "" {
			return StreamEvent{Kind: StreamEventDelta, SessionID: strings.TrimSpace(raw.SessionID), Delta: raw.Delta}, nil
		}
		return StreamEvent{Kind: StreamEventIgnore}, nil

	case "assistant":
		if raw.Message != nil {
			var texts []string
			for _, blk := range raw.Message.Content {
				if blk.Type == "tool_use" && blk.Name != "" {
					return StreamEvent{
						Kind:        StreamEventToolEvent,
						SessionID:   strings.TrimSpace(raw.SessionID),
						ToolName:    blk.Name,
						ToolSummary: string(blk.Input),
					}, nil
				}
				if blk.Type == "text" && blk.Text != "" {
					texts = append(texts, blk.Text)
				}
			}
			if len(texts) > 0 {
				return StreamEvent{
					Kind:      StreamEventDelta,
					SessionID: strings.TrimSpace(raw.SessionID),
					Delta:     strings.Join(texts, ""),
				}, nil
			}
		}
		if raw.Delta != "" {
			return StreamEvent{Kind: StreamEventDelta, SessionID: strings.TrimSpace(raw.SessionID), Delta: raw.Delta}, nil
		}
		return StreamEvent{Kind: StreamEventIgnore}, nil

	case "tool_event", "tool_use":
		if strings.TrimSpace(raw.ToolName) != "" {
			return StreamEvent{
				Kind:        StreamEventToolEvent,
				SessionID:   strings.TrimSpace(raw.SessionID),
				ToolName:    strings.TrimSpace(raw.ToolName),
				ToolSummary: strings.TrimSpace(raw.ToolSummary),
			}, nil
		}
		return StreamEvent{Kind: StreamEventIgnore}, nil

	case "result":
		status := protocol.InputCompleted
		if raw.IsError || raw.StartupFailureReason != "" || strings.HasPrefix(strings.ToLower(raw.Subtype), "error") {
			status = protocol.InputFailed
		}
		errMsg := strings.Join(raw.Errors, "; ")
		if errMsg == "" && status == protocol.InputFailed {
			errMsg = strings.TrimSpace(raw.Result)
		}
		if errMsg == "" && status == protocol.InputFailed {
			errMsg = strings.TrimSpace(raw.Subtype)
		}
		return StreamEvent{
			Kind:                 StreamEventResult,
			SessionID:            strings.TrimSpace(raw.SessionID),
			TurnID:               strings.TrimSpace(raw.UUID),
			ResultStatus:         status,
			Answer:               raw.Result,
			ErrorMessage:         errMsg,
			StartupFailureReason: strings.TrimSpace(raw.StartupFailureReason),
		}, nil

	default:
		return StreamEvent{Kind: StreamEventIgnore}, nil
	}
}
