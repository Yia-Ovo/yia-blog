package service

import (
	"blog-server/api/dto"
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

func waitAIModelTurn(t *testing.T, app *AIAppService, cmd AISendCommand) *dto.AIConversation {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		value, err := app.Conversation(context.Background(), cmd.AdminID, cmd.ConversationID)
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range value.Messages {
			if message.ID == cmd.RequestID+"-a" && message.Status != consts.AIStatusPending {
				return value
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("model turn did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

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

func TestAIModelSwitchPreservesConversationAndOriginalRetry(t *testing.T) {
	states := infrarepo.NewAIStateFileRepo(t.TempDir())
	defaultModel := &modelRouteProvider{captured: make(chan string, 2)}
	gemini := &modelRouteProvider{captured: make(chan string, 2)}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, states, aiTestKnowledge{}, defaultModel, true, "default-test", 50)
	app.ConfigureGemini(gemini, "gemini-test")
	first := AISendCommand{AdminID: 1, ConversationID: "same-model-chat-01", RequestID: "first-model-request", Content: "first question", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	firstValue := waitAIModelTurn(t, app, first)
	second := first
	second.RequestID, second.Content, second.ModelKey = "second-model-request", "follow-up question", consts.AIModelGemini
	if _, err := app.Send(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	value := waitAIModelTurn(t, app, second)
	if value.ID != first.ConversationID || value.Title != first.Content || value.ModelKey != consts.AIModelGemini || len(value.Messages) != 4 {
		t.Fatal("switch discarded conversation")
	}
	for index, key := range []string{"default", "default", "gemini", "gemini"} {
		if value.Messages[index].ModelKey != key {
			t.Fatal("per-request provider was not persisted")
		}
	}
	if input := <-gemini.captured; !strings.Contains(input, first.Content) || !strings.Contains(input, firstValue.Messages[1].Content) || !strings.Contains(input, second.Content) {
		t.Fatal("new model did not receive retained history")
	}
	restarted := NewAIAppService(domain, states, aiTestKnowledge{}, defaultModel, true, "default-test", 50)
	restarted.ConfigureGemini(gemini, "gemini-test")
	retried, err := restarted.Send(context.Background(), first)
	if err != nil || retried.ModelKey != consts.AIModelGemini || len(retried.Messages) != 4 || defaultModel.calls.Load() != 1 || gemini.calls.Load() != 1 {
		t.Fatalf("old retry replayed or changed current model: %v", err)
	}
	first.ModelKey = consts.AIModelGemini
	if _, err := restarted.Send(context.Background(), first); err == nil || defaultModel.calls.Load() != 1 || gemini.calls.Load() != 1 {
		t.Fatal("same request accepted another model")
	}
	third := second
	third.RequestID, third.Content, third.ModelKey = "third-model-request", "old client follow-up", ""
	if _, err := restarted.Send(context.Background(), third); err != nil {
		t.Fatal(err)
	}
	if value = waitAIModelTurn(t, restarted, third); value.ModelKey != consts.AIModelGemini || gemini.calls.Load() != 2 || value.Messages[4].ModelKey != consts.AIModelGemini {
		t.Fatal("omitted-key new request did not use current model")
	}
}

func TestAIModelSwitchRejectsPendingGeneration(t *testing.T) {
	states := infrarepo.NewAIStateFileRepo(t.TempDir())
	provider := &aiTestProvider{release: make(chan struct{}), contextText: make(chan string, 1)}
	released := false
	t.Cleanup(func() {
		if !released {
			close(provider.release)
		}
	})
	gemini := &modelRouteProvider{captured: make(chan string, 1)}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, states, aiTestKnowledge{}, provider, true, "default-test", 50)
	app.ConfigureGemini(gemini, "gemini-test")
	first := AISendCommand{AdminID: 1, ConversationID: "pending-model-chat", RequestID: "pending-first-request", Content: "first", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.contextText:
	case <-time.After(2 * time.Second):
		t.Fatal("provider did not start")
	}
	second := first
	second.RequestID, second.ModelKey = "pending-second-request", consts.AIModelGemini
	if _, err := app.Send(context.Background(), second); err == nil {
		t.Fatal("pending model switch accepted")
	}
	value, err := app.Conversation(context.Background(), 1, first.ConversationID)
	if err != nil || len(value.Messages) != 2 || value.ModelKey != consts.AIModelDefault || gemini.calls.Load() != 0 {
		t.Fatal("pending turn was changed")
	}
	close(provider.release)
	released = true
	waitAIModelTurn(t, app, first)
}

func TestAIOwnerGeneralModelSwitchDoesNotReadProjectKnowledge(t *testing.T) {
	states := infrarepo.NewAIStateFileRepo(t.TempDir())
	knowledge := &aiNoKnowledge{}
	defaultModel := &modelRouteProvider{captured: make(chan string, 1)}
	gemini := &modelRouteProvider{captured: make(chan string, 1)}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(&aiGeneralAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, states, knowledge, defaultModel, true, "default-test", 50)
	app.ConfigureGemini(gemini, "gemini-test")
	if err := app.SetMemory(context.Background(), 1, "OWNER-PRIVATE-INTERVIEW-MEMORY", consts.AIContextProject); err != nil {
		t.Fatal(err)
	}
	if err := app.SetMemory(context.Background(), 1, "OWNER-GENERAL-MEMORY", consts.AIContextGeneral); err != nil {
		t.Fatal(err)
	}
	command := AISendCommand{AdminID: 1, ConversationID: "owner-general-chat", RequestID: "owner-default-request", Content: "general question", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	waitAIModelTurn(t, app, command)
	command.RequestID, command.ModelKey = "owner-gemini-request", consts.AIModelGemini
	if _, err := app.Send(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	value := waitAIModelTurn(t, app, command)
	for _, input := range []string{<-defaultModel.captured, <-gemini.captured} {
		if !strings.Contains(input, "OWNER-GENERAL-MEMORY") || strings.Contains(input, "OWNER-PRIVATE-INTERVIEW-MEMORY") || strings.Contains(input, ".private/") {
			t.Fatal("owner general request included private context")
		}
	}
	if knowledge.calls.Load() != 0 || value.ContextMode != consts.AIContextGeneral {
		t.Fatal("general mode accessed private repository")
	}
	for _, message := range value.Messages {
		if len(message.Sources) != 0 {
			t.Fatal("general response contains private sources")
		}
	}
}
