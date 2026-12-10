package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
	"time"
)

func TestAIModelBindingAndDedupe(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	state := &do.AIState{AdminID: 1}
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	options := []do.AIModelOption{{ID: "default"}, {ID: "gemini"}}
	send := func(key, request string) (*do.AIConversation, bool, error) {
		return domain.PrepareModelContextTurn(state, access, "conversation-model", request, "项目问题", time.Now(), consts.AIContextProject, key, options, nil)
	}
	if _, _, err := send("arbitrary", "request-model-01"); err == nil || len(state.Conversations) != 0 {
		t.Fatal("unconfigured model accepted")
	}
	conversation, created, err := send("gemini", "request-model-01")
	if err != nil || !created || conversation.ModelKey != "gemini" {
		t.Fatalf("model not bound: %v", err)
	}
	if conversation.Messages[0].ModelKey != "gemini" || conversation.Messages[1].ModelKey != "gemini" {
		t.Fatal("request model not stored on both messages")
	}
	if _, created, err := send("", "request-model-01"); err != nil || created || state.Requests != 1 {
		t.Fatal("omitted model did not preserve binding and dedupe")
	}
	if _, _, err := send("default", "request-model-01"); err == nil || state.Requests != 1 {
		t.Fatal("same request changed model")
	}
	if _, _, err := send("default", "request-model-02"); err == nil || conversation.ModelKey != "gemini" {
		t.Fatal("pending generation changed the next model")
	}
	if err := domain.FinishTurn(state, 1, "conversation-model", "request-model-01", "答复", false, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	conversation, created, err = send("default", "request-model-02")
	if err != nil || !created || conversation.ModelKey != "default" || len(conversation.Messages) != 4 || state.Requests != 2 {
		t.Fatalf("model switch lost conversation: %v", err)
	}
	if conversation.Messages[0].ModelKey != "gemini" || conversation.Messages[2].ModelKey != "default" {
		t.Fatal("switch rewrote a previous request model")
	}
	if _, created, err := send("", "request-model-01"); err != nil || created || conversation.ModelKey != "default" || state.Requests != 2 {
		t.Fatal("old omitted-key retry changed current model or quota")
	}
	if _, _, err := send("default", "request-model-01"); err == nil {
		t.Fatal("old request borrowed the current model")
	}
	if err := domain.FinishTurn(state, 1, "conversation-model", "request-model-02", "答复", false, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	options = options[1:]
	if _, _, err := send("", "request-model-03"); err == nil {
		t.Fatal("disabled persisted model fell back to default")
	}
}

func TestAIModelLegacyAndPrivateBoundaries(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	state := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: "legacy-model-chat", ContextMode: "general"}}}
	options := []do.AIModelOption{{ID: "default"}, {ID: "gemini"}}
	access := do.AIAccess{AdminID: 1}
	if _, _, err := domain.PrepareModelContextTurn(state, access, "new-project-chat", "request-model-01", "私有项目", time.Now(), "project", "gemini", options, nil); err == nil {
		t.Fatal("model granted private access")
	}
	conversation, _, err := domain.PrepareModelContextTurn(state, access, "legacy-model-chat", "request-model-01", "提问", time.Now(), "general", "", options, nil)
	if err != nil || conversation.ModelKey != "default" {
		t.Fatal("old clients no longer work")
	}
}

func TestAIModelLegacyRequestsKeepTheirModelAfterSwitch(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	state := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: "legacy-model-chat", ModelKey: "gemini", ContextMode: "general", Messages: []do.AIMessage{
		{ID: "native-history", Role: "user", Content: "native seed", Status: "completed"},
		{ID: "legacy-request-u", RequestID: "legacy-request-01", Role: "user", Content: "old question", Status: "completed"},
		{ID: "legacy-request-a", RequestID: "legacy-request-01", Role: "assistant", Content: "old answer", Status: "completed"},
	}}}}
	access := do.AIAccess{AdminID: 1}
	options := []do.AIModelOption{{ID: "default"}, {ID: "gemini"}}
	conversation, created, err := domain.PrepareModelContextTurn(state, access, "legacy-model-chat", "new-request-0001", "new question", time.Now(), "general", "default", options, nil)
	if err != nil || !created || conversation.ModelKey != "default" || len(conversation.Messages) != 5 {
		t.Fatalf("legacy switch failed: %v", err)
	}
	if conversation.Messages[0].ModelKey != "" || conversation.Messages[1].ModelKey != "gemini" || conversation.Messages[2].ModelKey != "gemini" || conversation.Messages[3].ModelKey != "default" {
		t.Fatal("legacy request binding or native unknown model changed")
	}
	_, created, err = domain.PrepareModelContextTurn(state, access, "legacy-model-chat", "legacy-request-01", "old question", time.Now(), "general", "", options, nil)
	if err != nil || created || conversation.ModelKey != "default" || state.Requests != 1 {
		t.Fatal("legacy retry was replayed or changed subsequent model")
	}
	if _, _, err := domain.PrepareModelContextTurn(state, access, "legacy-model-chat", "legacy-request-01", "old question", time.Now(), "general", "default", options, nil); err == nil {
		t.Fatal("old request reused another model")
	}
}
