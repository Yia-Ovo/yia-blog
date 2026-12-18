package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"yia-link/internal/protocol"
)

// AgyCodec 实现 Neon（agy 1.6.0）的 stream-json 协议薄编解码器（严格按 M0 6.1/6.2 实测）：
// - 严禁传 -p / --print（agy 的 -p 强制要求字符串参数）；
// - 启动参数：agy [--no-server|--server] [--resume <id>] --input-format stream-json --output-format stream-json；
// - 输入顶层判别键为 "event":"user"；
// - 启动即等待 {"event":"init","conversation_id":"..."} 并校验 conversation_id 与目标一致；
// - 解析嵌套 result.result 并再次校验 conversation_id 一致。
type AgyCodec struct {
	UseServer bool
}

// NewAgyCodec 创建 AgyCodec；默认使用 --no-server。
func NewAgyCodec(useServer bool) *AgyCodec {
	return &AgyCodec{UseServer: useServer}
}

func (c *AgyCodec) Engine() string {
	return protocol.EngineNeon
}

func (c *AgyCodec) DefaultCommand() string {
	return "agy"
}

func (c *AgyCodec) BuildArgs(sessionID string) []string {
	args := make([]string, 0, 7)
	if c.UseServer {
		args = append(args, "--server")
	} else {
		args = append(args, "--no-server")
	}
	if id := strings.TrimSpace(sessionID); id != "" {
		args = append(args, "--resume", id)
	}
	args = append(args, "--input-format", "stream-json", "--output-format", "stream-json")
	return args
}

func (c *AgyCodec) Handshake(ctx context.Context, proc *ndjsonProcess, targetSessionID string) (string, error) {
	for {
		line, err := proc.readLine(ctx)
		if err != nil {
			return "", fmt.Errorf("agy init handshake failed: %w", err)
		}
		ev, decErr := c.DecodeLine(line)
		if decErr != nil {
			continue
		}
		switch ev.Kind {
		case StreamEventInit:
			if targetSessionID != "" && ev.SessionID != targetSessionID {
				return "", fmt.Errorf("%w: agy init conversation_id=%q != target %q", ErrSessionIDMismatch, ev.SessionID, targetSessionID)
			}
			return ev.SessionID, nil
		case StreamEventResult:
			if ev.StartupFailureReason == "resume_target_not_found" {
				return "", fmt.Errorf("%w: %s", ErrResumeTargetNotFound, ev.ErrorMessage)
			}
			if ev.ResultStatus == protocol.InputFailed {
				return "", fmt.Errorf("agy startup error: %s", ev.ErrorMessage)
			}
		}
	}
}

type agyUserInput struct {
	Event   string            `json:"event"`
	Message agyUserInputEntry `json:"message"`
}

type agyUserInputEntry struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (c *AgyCodec) EncodeUserMessage(content string) ([]byte, error) {
	if strings.TrimSpace(content) == "" {
		return nil, errors.New("empty user content")
	}
	return json.Marshal(agyUserInput{
		Event: "user",
		Message: agyUserInputEntry{
			Role:    "user",
			Content: content,
		},
	})
}

type agyStreamLine struct {
	Event          string           `json:"event"`
	ConversationID string           `json:"conversation_id"`
	Delta          string           `json:"delta"`
	Text           string           `json:"text"`
	ToolName       string           `json:"tool_name"`
	Name           string           `json:"name"`
	ToolSummary    string           `json:"tool_summary"`
	Summary        string           `json:"summary"`
	TurnID         string           `json:"turn_id"`
	Tool           *agyToolPayload  `json:"tool"`
	Message        *agyMessageBlock `json:"message"`
	Result         *agyNestedResult `json:"result"`
}

type agyToolPayload struct {
	Name    string          `json:"name"`
	Summary string          `json:"summary"`
	Args    json.RawMessage `json:"args"`
}

type agyMessageBlock struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type agyNestedResult struct {
	ConversationID string `json:"conversation_id"`
	Status         string `json:"status"`
	Response       string `json:"response"`
	Error          string `json:"error"`
	FinishedReason string `json:"finished_reason"`
	TurnID         string `json:"turn_id"`
}

func (c *AgyCodec) DecodeLine(line []byte) (StreamEvent, error) {
	var raw agyStreamLine
	if err := json.Unmarshal(line, &raw); err != nil {
		return StreamEvent{}, err
	}
	switch strings.ToLower(strings.TrimSpace(raw.Event)) {
	case "init":
		return StreamEvent{
			Kind:      StreamEventInit,
			SessionID: strings.TrimSpace(raw.ConversationID),
		}, nil

	case "delta", "assistant_delta", "text_delta", "assistant", "message":
		delta := raw.Delta
		if delta == "" {
			delta = raw.Text
		}
		if delta == "" && raw.Message != nil {
			delta = raw.Message.Content
		}
		if delta == "" {
			return StreamEvent{Kind: StreamEventIgnore}, nil
		}
		return StreamEvent{
			Kind:      StreamEventDelta,
			SessionID: strings.TrimSpace(raw.ConversationID),
			Delta:     delta,
		}, nil

	case "tool_event", "tool_use", "tool_call", "tool_result":
		toolName := strings.TrimSpace(raw.ToolName)
		if toolName == "" {
			toolName = strings.TrimSpace(raw.Name)
		}
		summary := strings.TrimSpace(raw.ToolSummary)
		if summary == "" {
			summary = strings.TrimSpace(raw.Summary)
		}
		if raw.Tool != nil {
			if toolName == "" {
				toolName = strings.TrimSpace(raw.Tool.Name)
			}
			if summary == "" {
				summary = strings.TrimSpace(raw.Tool.Summary)
			}
			if summary == "" && len(raw.Tool.Args) > 0 {
				summary = string(raw.Tool.Args)
			}
		}
		if toolName == "" {
			return StreamEvent{Kind: StreamEventIgnore}, nil
		}
		return StreamEvent{
			Kind:        StreamEventToolEvent,
			SessionID:   strings.TrimSpace(raw.ConversationID),
			ToolName:    toolName,
			ToolSummary: summary,
		}, nil

	case "result":
		if raw.Result == nil {
			return StreamEvent{
				Kind:         StreamEventResult,
				SessionID:    strings.TrimSpace(raw.ConversationID),
				ResultStatus: protocol.InputFailed,
				ErrorMessage: "agy result event missing nested result object",
			}, nil
		}
		convID := strings.TrimSpace(raw.Result.ConversationID)
		if convID == "" {
			convID = strings.TrimSpace(raw.ConversationID)
		}
		turnID := strings.TrimSpace(raw.Result.TurnID)
		if turnID == "" {
			turnID = strings.TrimSpace(raw.TurnID)
		}
		status := protocol.InputCompleted
		if strings.EqualFold(raw.Result.Status, "ERROR") ||
			strings.EqualFold(raw.Result.FinishedReason, "error") ||
			strings.TrimSpace(raw.Result.Error) != "" {
			status = protocol.InputFailed
		}
		return StreamEvent{
			Kind:         StreamEventResult,
			SessionID:    convID,
			TurnID:       turnID,
			ResultStatus: status,
			Answer:       raw.Result.Response,
			ErrorMessage: strings.TrimSpace(raw.Result.Error),
		}, nil

	default:
		return StreamEvent{Kind: StreamEventIgnore}, nil
	}
}
