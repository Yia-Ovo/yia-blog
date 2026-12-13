package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
	"time"
)

func TestCCModelUsesConfiguredWhitelistAndPreservesNeonRequests(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	state := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: "legacy-neon-chat", ModelKey: consts.AIModelGemini, ContextMode: consts.AIContextGeneral, Messages: []do.AIMessage{
		{ID: "legacy-neon-u", RequestID: "legacy-neon-request", Role: consts.AIRoleUser, Content: "old question", Status: consts.AIStatusCompleted},
		{ID: "legacy-neon-a", RequestID: "legacy-neon-request", Role: consts.AIRoleAssistant, Content: "old answer", Status: consts.AIStatusCompleted},
	}}}}
	access := do.AIAccess{AdminID: 1}
	options := []do.AIModelOption{{ID: consts.AIModelDefault}, {ID: consts.AIModelGemini}, {ID: consts.AIModelCC}}
	send := func(key, id, content string) (*do.AIConversation, bool, error) {
		return domain.PrepareModelContextTurn(state, access, "legacy-neon-chat", id, content, time.Now(), consts.AIContextGeneral, key, options, nil)
	}
	conversation, created, err := send(consts.AIModelCC, "new-cc-request-001", "new question")
	if err != nil || !created || conversation.ModelKey != consts.AIModelCC || len(conversation.Messages) != 4 || conversation.Messages[0].ModelKey != consts.AIModelGemini || conversation.Messages[2].ModelKey != consts.AIModelCC {
		t.Fatalf("CC changed the legacy Neon request binding: %v", err)
	}
	if _, created, err := send("", "legacy-neon-request", "old question"); err != nil || created || conversation.ModelKey != consts.AIModelCC || state.Requests != 1 {
		t.Fatal("legacy retry was replayed or changed the current CC model")
	}
	if _, _, err := send(consts.AIModelCC, "legacy-neon-request", "old question"); err == nil {
		t.Fatal("legacy request borrowed the new CC model")
	}
	if err := domain.FinishTurn(state, 1, conversation.ID, "new-cc-request-001", "CC answer", false, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	options = options[:2]
	if _, _, err := send("", "disabled-cc-request", "next"); err == nil || state.Requests != 1 {
		t.Fatal("disabled current CC fell back to another model")
	}
}

func TestCCModelCannotGrantOwnershipOrPrivatePermission(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	state := &do.AIState{AdminID: 1}
	options := []do.AIModelOption{{ID: consts.AIModelCC}}
	if _, _, err := domain.PrepareModelContextTurn(state, do.AIAccess{AdminID: 2}, "cc-other-admin-001", "cc-other-request", "hello", time.Now(), consts.AIContextGeneral, consts.AIModelCC, options, nil); err == nil || len(state.Conversations) != 0 {
		t.Fatal("CC choice bypassed state ownership")
	}
	if _, _, err := domain.PrepareModelContextTurn(state, do.AIAccess{AdminID: 1}, "cc-private-chat-001", "cc-private-request", "private", time.Now(), consts.AIContextProject, consts.AIModelCC, options, nil); err == nil || len(state.Conversations) != 0 {
		t.Fatal("CC choice granted private project access")
	}
	if _, _, err := domain.PrepareModelContextTurn(state, do.AIAccess{AdminID: 1}, "cc-disabled-chat", "cc-disabled-request", "hello", time.Now(), consts.AIContextGeneral, consts.AIModelCC, nil, nil); err == nil || len(state.Conversations) != 0 {
		t.Fatal("unconfigured CC bypassed model whitelist")
	}
}
