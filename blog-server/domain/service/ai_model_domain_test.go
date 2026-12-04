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
	if _, created, err := send("", "request-model-01"); err != nil || created || state.Requests != 1 {
		t.Fatal("omitted model did not preserve binding and dedupe")
	}
	if _, _, err := send("default", "request-model-01"); err == nil || state.Requests != 1 {
		t.Fatal("same request changed model")
	}
	if err := domain.FinishTurn(state, 1, "conversation-model", "request-model-01", "答复", false, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := send("default", "request-model-02"); err == nil {
		t.Fatal("existing conversation changed model")
	}
	options = options[:1]
	if _, _, err := send("", "request-model-02"); err == nil {
		t.Fatal("disabled persisted model fell back to default")
	}
}

func TestAIModelLegacyAndPrivateBoundaries(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	state := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: "legacy-model-chat", ContextMode: "general"}}}
	options := []do.AIModelOption{{ID: "default"}, {ID: "gemini"}}
	access := do.AIAccess{AdminID: 1}
	if _, _, err := domain.PrepareModelContextTurn(state, access, "legacy-model-chat", "request-model-01", "提问", time.Now(), "general", "gemini", options, nil); err == nil {
		t.Fatal("legacy chat silently changed provider")
	}
	if _, _, err := domain.PrepareModelContextTurn(state, access, "new-project-chat", "request-model-01", "私有项目", time.Now(), "project", "gemini", options, nil); err == nil {
		t.Fatal("model granted private access")
	}
	conversation, _, err := domain.PrepareModelContextTurn(state, access, "legacy-model-chat", "request-model-01", "提问", time.Now(), "general", "", options, nil)
	if err != nil || conversation.ModelKey != "default" {
		t.Fatal("old clients no longer work")
	}
}
