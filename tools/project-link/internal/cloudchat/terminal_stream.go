package cloudchat

import (
	"context"
	"fmt"
	"io"
	"strings"

	"yia-link/internal/protocol"
	"yia-link/internal/terminal"
)

type streamingClient interface {
	SubscribeCloudChat(context.Context, string, string, func(protocol.CloudStreamUpdate)) error
}

type terminalStream struct {
	out     io.Writer
	session *Session
	color   bool
	clean   bool
	turns   map[string]*terminalStreamTurn
}

type terminalStreamTurn struct {
	renderer   *terminal.StreamMarkdownRenderer
	text       strings.Builder
	model      string
	lastStatus string
	finished   bool
	finalShown bool
}

func (s *terminalStream) turn(id, model string) *terminalStreamTurn {
	if id == "" {
		return nil
	}
	if value := s.turns[id]; value != nil {
		if model != "" {
			value.model = model
		}
		return value
	}
	if len(s.turns) >= 32 {
		for key, value := range s.turns {
			if value.finished {
				delete(s.turns, key)
				break
			}
		}
		if len(s.turns) >= 32 {
			return nil
		}
	}
	value := &terminalStreamTurn{model: model}
	s.turns[id] = value
	return value
}

func (s *terminalStream) append(value *terminalStreamTurn, text string) {
	if value == nil || text == "" || value.text.Len()+len(text) > 128<<10 {
		return
	}
	if value.renderer == nil {
		_, _ = fmt.Fprintf(s.out, "\n● %s\n", s.session.modelLabel(value.model))
		value.renderer = terminal.NewStreamMarkdownRendererWithStyle(s.out, s.color, rendererEngine(value.model), s.clean)
	}
	value.text.WriteString(text)
	value.renderer.WriteDelta(text)
}

func (s *terminalStream) receive(update protocol.CloudStreamUpdate) bool {
	if snapshot := update.Snapshot; snapshot != nil {
		if !snapshot.Active || snapshot.RequestID == "" {
			return false
		}
		value := s.turn(snapshot.RequestID, snapshot.ModelKey)
		if value != nil && !value.finalShown && strings.HasPrefix(snapshot.Content, value.text.String()) {
			s.append(value, strings.TrimPrefix(snapshot.Content, value.text.String()))
		}
		return true
	}
	event := update.Event
	if event == nil {
		return false
	}
	value := s.turn(event.RequestID, event.ModelKey)
	if value == nil {
		return false
	}
	if value.finalShown {
		return false
	}
	switch event.Type {
	case "delta":
		s.append(value, event.Delta)
	case "status":
		if event.Message != "" && event.Message != value.lastStatus {
			_, _ = fmt.Fprintf(s.out, "\n└ %s\n", event.Message)
			value.lastStatus = event.Message
		}
	case "done", "error":
		if value.renderer != nil {
			value.renderer.Flush()
		}
		value.finished = true
		if event.Type == "error" && event.Message != "" {
			_, _ = fmt.Fprintf(s.out, "\n└ %s\n", event.Message)
		}
	}
	return event.Type != "delta"
}

// finish 使用已保存原文补齐断流尾部；不把整段已显示正文重复打印一次。
func (s *terminalStream) finish(message protocol.CloudMessage) bool {
	id := message.ClientRequestID
	if id == "" && strings.HasSuffix(message.ID, "-a") {
		id = strings.TrimSuffix(message.ID, "-a")
	}
	value := s.turns[id]
	if value != nil && value.finalShown {
		return true
	}
	if value == nil || value.text.Len() == 0 {
		if message.Status == "completed" || message.Status == "failed" {
			value = s.turn(id, message.ModelKey)
			if value != nil {
				value.text.WriteString(message.Content)
				value.finished, value.finalShown = true, true
			}
		}
		return false
	}
	if message.Status == "pending" {
		return true
	}
	if strings.HasPrefix(message.Content, value.text.String()) {
		s.append(value, strings.TrimPrefix(message.Content, value.text.String()))
	} else if strings.TrimSpace(message.Content) != strings.TrimSpace(value.text.String()) {
		_, _ = fmt.Fprintln(s.out, "\n└ 服务器已保存最终原文；可在共享聊天中核对完整结果。")
	}
	if value.renderer != nil {
		value.renderer.Flush()
	}
	value.finished = true
	value.finalShown = true
	return true
}
