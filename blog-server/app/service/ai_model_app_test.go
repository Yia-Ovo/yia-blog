package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type modelRouteProvider struct {
	calls    atomic.Int32
	captured chan string
	fail     bool
}

func (p *modelRouteProvider) Reply(ctx context.Context, instructions string, messages []do.AIModelMessage) (string, error) {
	p.calls.Add(1)
	input := instructions
	for _, message := range messages {
		input += "\n" + message.Content
	}
	p.captured <- input
	if p.fail {
		return "", errors.New("synthetic unavailable channel")
	}
	return "模拟答复", nil
}

func TestAIModelUsesProjectSourcesPersistsAndDoesNotFallback(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "completed", true: "failed"}[fail], func(t *testing.T) {
			states := infrarepo.NewAIStateFileRepo(t.TempDir())
			defaultModel := &modelRouteProvider{captured: make(chan string, 1)}
			gemini := &modelRouteProvider{captured: make(chan string, 1), fail: fail}
			domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
			app := NewAIAppService(domain, states, aiTestKnowledge{}, defaultModel, true, "default-test", 50)
			app.ConfigureGemini(gemini, "gemini-test")
			if err := app.SetMemory(context.Background(), 1, "正在准备Go面试", consts.AIContextProject); err != nil {
				t.Fatal(err)
			}
			command := AISendCommand{AdminID: 1, ConversationID: "model-project-chat", RequestID: "model-request-001", Content: "解释项目JWT", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelGemini}
			result, err := app.Send(context.Background(), command)
			if err != nil || result.ModelKey != consts.AIModelGemini {
				t.Fatalf("not routed: %v", err)
			}
			select {
			case input := <-gemini.captured:
				if !strings.Contains(input, "正在准备Go面试") || !strings.Contains(input, ".private/02-面试资料/README.md") || !strings.Contains(input, "解释项目JWT") {
					t.Fatal("project sources missing")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("provider not called")
			}
			deadline := time.Now().Add(2 * time.Second)
			for {
				result, err = app.Conversation(context.Background(), 1, command.ConversationID)
				if err != nil {
					t.Fatal(err)
				}
				if result.Messages[1].Status != "pending" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("task not saved")
				}
				time.Sleep(5 * time.Millisecond)
			}
			expected := "completed"
			if fail {
				expected = "failed"
			}
			if result.Messages[1].Status != expected || defaultModel.calls.Load() != 0 || gemini.calls.Load() != 1 {
				t.Fatal("failed Gemini was rerouted or status incorrect")
			}
			restarted := NewAIAppService(domain, states, aiTestKnowledge{}, defaultModel, true, "default-test", 50)
			restarted.ConfigureGemini(gemini, "gemini-test")
			saved, err := restarted.Conversation(context.Background(), 1, command.ConversationID)
			if err != nil || saved.ModelKey != consts.AIModelGemini {
				t.Fatal("model binding lost after reload")
			}
			command.ModelKey = ""
			if _, err := restarted.Send(context.Background(), command); err != nil || gemini.calls.Load() != 1 {
				t.Fatal("lost receipt retry generated twice")
			}
		})
	}
}
