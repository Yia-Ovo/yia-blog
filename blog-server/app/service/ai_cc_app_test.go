package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"strings"
	"testing"
)

func TestCCUsesProjectSourcesPersistsAndDoesNotFallback(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "completed", true: "failed"}[fail], func(t *testing.T) {
			directory := t.TempDir()
			states := infrarepo.NewAIStateFileRepo(directory)
			defaultModel := &modelRouteProvider{captured: make(chan string, 1)}
			neon := &modelRouteProvider{captured: make(chan string, 1)}
			cc := &modelRouteProvider{captured: make(chan string, 1), fail: fail}
			domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
			app := NewAIAppService(domain, states, aiTestKnowledge{}, defaultModel, true, "default-test", 50)
			app.ConfigureGemini(neon, "neon-test")
			app.ConfigureCC(cc, "cc-test")
			if err := app.SetMemory(context.Background(), 1, "正在准备Go面试", consts.AIContextProject); err != nil {
				t.Fatal(err)
			}
			command := AISendCommand{AdminID: 1, ConversationID: "cc-project-chat-001", RequestID: "cc-project-request", Content: "解释项目JWT", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelCC}
			if value, err := app.Send(context.Background(), command); err != nil || value.ModelKey != consts.AIModelCC {
				t.Fatalf("CC was not selected: %v", err)
			}
			value := waitAIModelTurn(t, app, command)
			expected := consts.AIStatusCompleted
			if fail {
				expected = consts.AIStatusFailed
			}
			if value.Messages[1].Status != expected || cc.calls.Load() != 1 || neon.calls.Load() != 0 || defaultModel.calls.Load() != 0 {
				t.Fatal("CC completion failed or request was rerouted to another model")
			}
			input := <-cc.captured
			if !strings.Contains(input, "正在准备Go面试") || !strings.Contains(input, ".private/02-面试资料/README.md") || !strings.Contains(input, command.Content) {
				t.Fatal("CC did not receive authorized project context")
			}
			restarted := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(directory), aiTestKnowledge{}, defaultModel, true, "default-test", 50)
			restarted.ConfigureGemini(neon, "neon-test")
			restarted.ConfigureCC(cc, "cc-test")
			saved, err := restarted.Conversation(context.Background(), 1, command.ConversationID)
			if err != nil || saved.ModelKey != consts.AIModelCC || saved.Messages[0].ModelKey != consts.AIModelCC || saved.Messages[1].ModelKey != consts.AIModelCC {
				t.Fatal("CC binding did not survive real file reload")
			}
			command.ModelKey = ""
			if _, err := restarted.Send(context.Background(), command); err != nil || cc.calls.Load() != 1 || neon.calls.Load() != 0 || defaultModel.calls.Load() != 0 {
				t.Fatal("CC lost-receipt retry generated another answer or changed model")
			}
		})
	}
}

func TestCCNeonSwitchPreservesLegacyConversationAndRequestBindings(t *testing.T) {
	directory := t.TempDir()
	defaultModel := &modelRouteProvider{captured: make(chan string, 1)}
	neon := &modelRouteProvider{captured: make(chan string, 2)}
	cc := &modelRouteProvider{captured: make(chan string, 2)}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(directory), aiTestKnowledge{}, defaultModel, true, "default-test", 50)
	app.ConfigureGemini(neon, "neon-test")
	app.ConfigureCC(cc, "cc-test")
	first := AISendCommand{AdminID: 1, ConversationID: "cc-neon-same-chat", RequestID: "legacy-neon-request", Content: "legacy Neon question", ContextMode: consts.AIContextGeneral, ModelKey: consts.AIModelGemini}
	if _, err := app.Send(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	firstValue := waitAIModelTurn(t, app, first)
	second := first
	second.RequestID, second.Content, second.ModelKey = "new-cc-request-001", "CC follow-up", consts.AIModelCC
	if _, err := app.Send(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	value := waitAIModelTurn(t, app, second)
	if value.ID != first.ConversationID || value.Title != first.Content || len(value.Messages) != 4 || value.ModelKey != consts.AIModelCC {
		t.Fatal("CC switch replaced the existing Neon conversation")
	}
	for index, key := range []string{consts.AIModelGemini, consts.AIModelGemini, consts.AIModelCC, consts.AIModelCC} {
		if value.Messages[index].ModelKey != key {
			t.Fatal("switch rewrote a historical request model")
		}
	}
	if input := <-cc.captured; !strings.Contains(input, first.Content) || !strings.Contains(input, firstValue.Messages[1].Content) || !strings.Contains(input, second.Content) {
		t.Fatal("CC did not receive retained Neon history")
	}
	restarted := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(directory), aiTestKnowledge{}, defaultModel, true, "default-test", 50)
	restarted.ConfigureGemini(neon, "neon-test")
	restarted.ConfigureCC(cc, "cc-test")
	if value, err := restarted.Send(context.Background(), first); err != nil || value.ModelKey != consts.AIModelCC || len(value.Messages) != 4 || neon.calls.Load() != 1 || cc.calls.Load() != 1 {
		t.Fatal("legacy Neon retry replayed or changed the current CC model")
	}
	first.ModelKey = consts.AIModelCC
	if _, err := restarted.Send(context.Background(), first); err == nil || neon.calls.Load() != 1 || cc.calls.Load() != 1 {
		t.Fatal("legacy request reused another model")
	}
	third := second
	third.RequestID, third.Content, third.ModelKey = "omitted-cc-request", "old client continuation", ""
	if _, err := restarted.Send(context.Background(), third); err != nil {
		t.Fatal(err)
	}
	if value := waitAIModelTurn(t, restarted, third); value.ModelKey != consts.AIModelCC || cc.calls.Load() != 2 || value.Messages[4].ModelKey != consts.AIModelCC {
		t.Fatal("omitted-key request lost the current CC binding")
	}
	fourth := third
	fourth.RequestID, fourth.Content, fourth.ModelKey = "return-neon-request", "Neon again", consts.AIModelGemini
	if _, err := restarted.Send(context.Background(), fourth); err != nil {
		t.Fatal(err)
	}
	if value := waitAIModelTurn(t, restarted, fourth); value.ModelKey != consts.AIModelGemini || len(value.Messages) != 8 || value.Messages[2].ModelKey != consts.AIModelCC || neon.calls.Load() != 2 || defaultModel.calls.Load() != 0 {
		t.Fatal("return to Neon lost CC history or used the default provider")
	}
}

func TestCCDoesNotGrantPrivateContextOrBypassAdminAccess(t *testing.T) {
	knowledge := &aiNoKnowledge{}
	defaultModel := &modelRouteProvider{captured: make(chan string, 1)}
	cc := &modelRouteProvider{captured: make(chan string, 1)}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(&aiGeneralAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), knowledge, defaultModel, true, "default-test", 50)
	app.ConfigureCC(cc, "cc-test")
	if err := app.SetMemory(context.Background(), 1, "OWNER-PRIVATE-INTERVIEW-MEMORY", consts.AIContextProject); err != nil {
		t.Fatal(err)
	}
	if err := app.SetMemory(context.Background(), 1, "OWNER-GENERAL-MEMORY", consts.AIContextGeneral); err != nil {
		t.Fatal(err)
	}
	command := AISendCommand{AdminID: 1, ConversationID: "owner-general-cc-chat", RequestID: "owner-general-cc-request", Content: "general question", ContextMode: consts.AIContextGeneral, ModelKey: consts.AIModelCC}
	if _, err := app.Send(context.Background(), command); err != nil {
		t.Fatal(err)
	}
	value := waitAIModelTurn(t, app, command)
	input := <-cc.captured
	if !strings.Contains(input, "OWNER-GENERAL-MEMORY") || strings.Contains(input, "OWNER-PRIVATE-INTERVIEW-MEMORY") || strings.Contains(input, ".private/") || knowledge.calls.Load() != 0 {
		t.Fatal("general CC request read private project context")
	}
	for _, message := range value.Messages {
		if len(message.Sources) != 0 {
			t.Fatal("general CC response contains private sources")
		}
	}
	command.AdminID, command.RequestID = 2, "denied-cc-request"
	if _, err := app.Send(context.Background(), command); err == nil || cc.calls.Load() != 1 || defaultModel.calls.Load() != 0 {
		t.Fatal("CC choice bypassed administrator authorization")
	}
}

func TestDisabledCCDoesNotFallBackToAnotherConfiguredModel(t *testing.T) {
	defaultModel := &modelRouteProvider{captured: make(chan string, 1)}
	neon := &modelRouteProvider{captured: make(chan string, 1)}
	domain := domainservice.NewAIDomainService(domainservice.NewAdminDomainService(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), aiTestKnowledge{}, defaultModel, true, "default-test", 50)
	app.ConfigureGemini(neon, "neon-test")
	command := AISendCommand{AdminID: 1, ConversationID: "disabled-cc-chat", RequestID: "disabled-cc-request", Content: "hello", ContextMode: consts.AIContextGeneral, ModelKey: consts.AIModelCC}
	if _, err := app.Send(context.Background(), command); err == nil || defaultModel.calls.Load() != 0 || neon.calls.Load() != 0 {
		t.Fatal("disabled CC was accepted or rerouted")
	}
}
