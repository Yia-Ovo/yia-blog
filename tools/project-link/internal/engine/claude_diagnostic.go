package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"yia-link/internal/ledger"
)

// ErrTerminalDiagnostic 表示没有 result 结帧的明确终止诊断；用户输入已写入时仍须核对执行结果。
var ErrTerminalDiagnostic = errors.New("terminal engine diagnostic")

type claudeErrorEnvelope struct {
	Type      string          `json:"type"`
	Subtype   string          `json:"subtype"`
	IsError   bool            `json:"is_error"`
	SessionID string          `json:"session_id"`
	Error     json.RawMessage `json:"error"`
	Message   json.RawMessage `json:"message"`
	Errors    []string        `json:"errors"`
	Event     json.RawMessage `json:"event"`
}

// decodeClaudeTerminalLine 只识别明确 error 信封，普通状态、重试日志与模型正文不触发终止。
func decodeClaudeTerminalLine(line []byte) (StreamEvent, bool) {
	var envelope claudeErrorEnvelope
	if json.Unmarshal(line, &envelope) != nil {
		return StreamEvent{}, false
	}
	terminal := strings.EqualFold(envelope.Type, "error") || (strings.EqualFold(envelope.Type, "system") && (strings.EqualFold(envelope.Subtype, "error") || envelope.IsError))
	if strings.EqualFold(envelope.Type, "stream_event") && len(envelope.Event) != 0 {
		var inner claudeErrorEnvelope
		if json.Unmarshal(envelope.Event, &inner) == nil && strings.EqualFold(inner.Type, "error") {
			terminal = true
			envelope.Error, envelope.Message, envelope.Errors = inner.Error, inner.Message, inner.Errors
		}
	}
	if !terminal {
		return StreamEvent{}, false
	}
	message := claudeErrorText(envelope.Error, 0)
	if message == "" {
		message = claudeErrorText(envelope.Message, 0)
	}
	if message == "" && len(envelope.Errors) != 0 {
		message = strings.Join(envelope.Errors, "; ")
	}
	if message == "" {
		message = "Claude Code 返回明确错误，但没有结束结果。"
	}
	message = ledger.RedactSecrets(message)
	if len(message) > maxCapturedStderrBytes {
		message = "Claude Code 返回明确错误，诊断超过展示容量。"
	}
	return StreamEvent{Kind: StreamEventFatal, SessionID: strings.TrimSpace(envelope.SessionID), ErrorMessage: message}, true
}

func claudeErrorText(raw json.RawMessage, depth int) string {
	if len(raw) == 0 || depth > 2 {
		return ""
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var object struct {
		Type    string          `json:"type"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Error   json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &object) != nil {
		return ""
	}
	parts := []string{}
	for _, value := range []string{object.Type, object.Code, object.Message} {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, value)
		}
	}
	if nested := claudeErrorText(object.Error, depth+1); nested != "" {
		parts = append(parts, nested)
	}
	return strings.Join(parts, ": ")
}

// claudeDiagnosticStderr 在有界缓冲外持续识别明确模型错误，普通日志不会占满诊断通知。
type claudeDiagnosticStderr struct {
	buffer  *boundedBuffer
	fatal   chan error
	mu      sync.Mutex
	pending string
}

func (w *claudeDiagnosticStderr) Write(payload []byte) (int, error) {
	count, err := w.buffer.Write(payload)
	w.mu.Lock()
	defer w.mu.Unlock()
	for start := 0; start < len(payload); start += maxCapturedStderrBytes {
		text := w.pending + string(payload[start:min(len(payload), start+maxCapturedStderrBytes)])
		for _, line := range strings.Split(text, "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "[claude-code:") {
				continue
			}
			end := strings.IndexByte(trimmed, ']')
			if end < 0 {
				continue
			}
			kind := strings.TrimPrefix(trimmed[:end], "[claude-code:")
			switch kind {
			case "unrecognized_model", "model_not_found":
				// 只上送错误类别，原诊断里的密钥、路径和参数不进入跨端消息。
				select {
				case w.fatal <- fmt.Errorf("%w: claude-code:%s", ErrTerminalDiagnostic, kind):
				default:
				}
			}
		}
		if newline := strings.LastIndexByte(text, '\n'); newline >= 0 {
			text = text[newline+1:]
		}
		if len(text) > maxCapturedStderrBytes {
			text = text[len(text)-maxCapturedStderrBytes:]
		}
		w.pending = text
	}
	return count, err
}
