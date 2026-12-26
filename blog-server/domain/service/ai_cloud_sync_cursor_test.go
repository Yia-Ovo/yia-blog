package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func TestCloudSyncCursorSameTimestampPagesKeepEveryConversation(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	state := &do.AIState{AdminID: 1}
	for _, id := range []string{"conversation-c", "conversation-a", "conversation-b"} {
		state.Conversations = append(state.Conversations, do.AIConversation{
			ID: id, ContextMode: consts.AIContextProject, UpdateAt: now,
			Messages: []do.AIMessage{{ID: id + "-u", Role: consts.AIRoleUser, Content: id, Status: consts.AIStatusCompleted, CreateAt: now.Add(-time.Hour)}},
		})
	}
	cursor, latest := "", time.Time{}
	for _, expected := range []string{"conversation-a", "conversation-b", "conversation-c"} {
		page, err := domain.BuildCloudSyncDelta(access, state, latest, 1, cursor)
		if err != nil || len(page.Conversations) != 1 || page.Conversations[0].ID != expected || page.Cursor == "" || page.Cursor == cursor {
			t.Fatalf("tied timestamp page lost or repeated a conversation: %+v %v", page, err)
		}
		cursor, latest = page.Cursor, page.LatestAt
	}
	last, err := domain.BuildCloudSyncDelta(access, state, latest, 1, cursor)
	if err != nil || last.HasMore || len(last.Conversations) != 0 || last.Cursor != cursor {
		t.Fatalf("last cursor did not settle: %+v %v", last, err)
	}
}

func TestCloudSyncCursorCompletionExportsOriginalTimestampAndFullAnswer(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	state := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{
		ID: "conversation-pending", ContextMode: consts.AIContextProject, UpdateAt: now,
		Messages: []do.AIMessage{
			{ID: "request-user", Role: consts.AIRoleUser, Content: "问题", Status: consts.AIStatusCompleted, CreateAt: now},
			{ID: "request-answer", Role: consts.AIRoleAssistant, Status: consts.AIStatusPending, CreateAt: now},
		},
	}}}
	first, err := domain.BuildCloudSyncDelta(access, state, time.Time{}, 1)
	if err != nil || len(first.Conversations) != 1 || len(first.Conversations[0].Messages) != 1 {
		t.Fatal("initial completed question was not exported", err)
	}
	answer := strings.Repeat("𠮷", 12000)
	state.Conversations[0].Messages[1].Status = consts.AIStatusCompleted
	state.Conversations[0].Messages[1].Content = answer
	state.Conversations[0].UpdateAt = now.Add(time.Minute)
	second, err := domain.BuildCloudSyncDelta(access, state, first.LatestAt, 1, first.Cursor)
	if err != nil || len(second.Conversations) != 1 || len(second.Conversations[0].Messages) != 2 {
		t.Fatalf("later answer with unchanged CreateAt was skipped: %+v %v", second, err)
	}
	reply := second.Conversations[0].Messages[1]
	if reply.Content != answer || !reply.CreateAt.Equal(now) || reply.ID != "request-answer" {
		t.Fatal("full conversation export truncated the stored answer or changed its original identity")
	}
}

func TestCloudSyncCursorOrdersConversationUpdatesAndRejectsInvalidCursor(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	state := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{
		{ID: "later-update", ContextMode: consts.AIContextProject, UpdateAt: now.Add(time.Hour), Messages: []do.AIMessage{{ID: "old-message", Role: consts.AIRoleUser, Content: "旧消息的新会话版本", CreateAt: now}}},
		{ID: "earlier-update", ContextMode: consts.AIContextProject, UpdateAt: now.Add(time.Minute), Messages: []do.AIMessage{{ID: "newer-message", Role: consts.AIRoleUser, Content: "较早更新", CreateAt: now.Add(time.Minute)}}},
	}}
	first, err := domain.BuildCloudSyncDelta(access, state, time.Time{}, 1)
	if err != nil || first.Conversations[0].ID != "earlier-update" {
		t.Fatal("conversation update ordering failed", err)
	}
	second, err := domain.BuildCloudSyncDelta(access, state, first.LatestAt, 1, first.Cursor)
	if err != nil || len(second.Conversations) != 1 || second.Conversations[0].Messages[0].ID != "old-message" {
		t.Fatal("advancing cursor skipped a message whose CreateAt predates the previous page", err)
	}
	if _, err := domain.BuildCloudSyncDelta(access, state, time.Time{}, 1, "invalid/cursor"); err == nil {
		t.Fatal("malformed composite cursor was accepted")
	}
}
