package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
	"time"
)

func messageActionDomainFixture() (*AIDomainService, *do.AIState, do.AIAccess, time.Time) {
	now := time.Now().UTC()
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	state := &do.AIState{AdminID: 1, PrivateKnowledge: true, Day: now.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02"), Requests: 1, Conversations: []do.AIConversation{{ID: "action-domain-chat01", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelCC, OriginLinkID: "action-origin-link01", OriginLinkContext: "原项目参考", Messages: []do.AIMessage{
		{ID: "action-domain-req01-u", RequestID: "action-domain-req01", Role: consts.AIRoleUser, Content: "原始问题", ModelKey: consts.AIModelCC, Status: consts.AIStatusCompleted, CreateAt: now},
		{ID: "action-domain-req01-a", RequestID: "action-domain-req01", Role: consts.AIRoleAssistant, ModelKey: consts.AIModelCC, Status: consts.AIStatusPending, CreateAt: now},
	}}}}
	return s, state, access, now
}

func TestAIMessageActionDomainStopIsIdempotentAndLateCompletionDoesNotMutate(t *testing.T) {
	s, state, access, now := messageActionDomainFixture()
	request, err := s.CancelMessageTurn(state, access, "action-domain-chat01", "action-domain-req01-u", "stop", " 已输出的片段 ", true, now)
	if err != nil || request != "action-domain-req01" {
		t.Fatal("stop failed", request, err)
	}
	conversation := &state.Conversations[0]
	if conversation.Messages[0].Content != "原始问题" || conversation.Messages[1].Content != "已输出的片段" || conversation.Messages[1].Status != consts.AIStatusCancelled {
		t.Fatal("stop lost user input or partial output")
	}
	if err = s.FinishTurnWithOutcome(state, 1, conversation.ID, request, "迟到正文", false, consts.AIModelGemini, true, nil, now.Add(time.Second)); err != nil {
		t.Fatal("late finish should be an idempotent no-op", err)
	}
	if conversation.Messages[1].Content != "已输出的片段" || conversation.Messages[1].ModelKey != consts.AIModelCC || state.Requests != 1 {
		t.Fatal("late completion changed cancelled reply or accounting")
	}
	if _, err = s.CancelMessageTurn(state, access, conversation.ID, "action-domain-req01-a", "stop", "新片段", true, now.Add(time.Second)); err != nil || conversation.Messages[1].Content != "已输出的片段" {
		t.Fatal("duplicate stop overwrote cancelled output")
	}
}

func TestAIMessageActionDomainWithdrawOnlyBeforeStartedAndPreservesBinding(t *testing.T) {
	s, state, access, now := messageActionDomainFixture()
	if _, err := s.CancelMessageTurn(state, access, "action-domain-chat01", "action-domain-req01-u", "withdraw", "", true, now); err == nil {
		t.Fatal("started work could be withdrawn")
	}
	if state.Conversations[0].Messages[1].Status != consts.AIStatusPending {
		t.Fatal("failed withdraw mutated pending work")
	}
	if _, err := s.CancelMessageTurn(state, access, "action-domain-chat01", "action-domain-req01-u", "withdraw", "", false, now); err != nil {
		t.Fatal(err)
	}
	old := state.Conversations[0]
	if old.Messages[0].Status != consts.AIStatusWithdrawn || old.Messages[0].Content != "原始问题" || old.Messages[1].Status != consts.AIStatusCancelled {
		t.Fatal("withdraw did not retain the original question")
	}
	options := []do.AIModelOption{{ID: consts.AIModelCC}}
	retry, created, err := s.PrepareModelContextTurn(state, access, old.ID, "action-new-domain01", "原始问题", now.Add(time.Second), consts.AIContextProject, "", options, nil)
	if err != nil || !created || retry.OriginLinkID != old.OriginLinkID || retry.OriginLinkContext != old.OriginLinkContext || retry.ModelKey != consts.AIModelCC || len(retry.Messages) != 4 || state.Requests != 2 {
		t.Fatalf("new request changed source/model/quota: %+v %v", retry, err)
	}
	if retry.Messages[2].RequestID != "action-new-domain01" || retry.Messages[2].ModelKey != consts.AIModelCC {
		t.Fatal("retry did not establish a new bound request")
	}
	same, created, err := s.PrepareModelContextTurn(state, access, old.ID, "action-new-domain01", "原始问题", now.Add(2*time.Second), consts.AIContextProject, "", options, nil)
	if err != nil || created || len(same.Messages) != 4 || state.Requests != 2 {
		t.Fatal("stable retry duplicated messages or quota", err)
	}
}

func TestAIMessageActionDomainRejectsUnknownAndWrongOwnerWithoutMutation(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		admin                         uint64
		private                       bool
		conversation, message, action string
	}{
		{"wrong owner", 2, true, "action-domain-chat01", "action-domain-req01-a", "stop"},
		{"private denied", 1, false, "action-domain-chat01", "action-domain-req01-a", "stop"},
		{"wrong conversation", 1, true, "another-conversation", "action-domain-req01-a", "stop"},
		{"unknown message", 1, true, "action-domain-chat01", "unknown-message", "stop"},
		{"unsupported action", 1, true, "action-domain-chat01", "action-domain-req01-a", "delete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, state, _, now := messageActionDomainFixture()
			if _, err := s.CancelMessageTurn(state, do.AIAccess{AdminID: tc.admin, PrivateKnowledge: tc.private}, tc.conversation, tc.message, tc.action, "", false, now); err == nil {
				t.Fatal("unauthorized action accepted")
			}
			if state.Conversations[0].Messages[1].Status != consts.AIStatusPending || state.Requests != 1 {
				t.Fatal("rejected action mutated the state")
			}
		})
	}
}

func TestAIMessageActionDomainPendingConversationCannotBeDeleted(t *testing.T) {
	s, state, access, now := messageActionDomainFixture()
	if err := s.DeleteConversation(state, 1, "action-domain-chat01"); err == nil || len(state.Conversations) != 1 {
		t.Fatal("pending conversation was removed")
	}
	if _, err := s.CancelMessageTurn(state, access, "action-domain-chat01", "action-domain-req01-a", "stop", "", true, now); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConversation(state, 2, "action-domain-chat01"); err == nil || len(state.Conversations) != 1 {
		t.Fatal("wrong owner deleted the conversation")
	}
	if err := s.DeleteConversation(state, 1, "action-domain-chat01"); err != nil || len(state.Conversations) != 0 {
		t.Fatal("cancelled conversation could not be removed", err)
	}
}
