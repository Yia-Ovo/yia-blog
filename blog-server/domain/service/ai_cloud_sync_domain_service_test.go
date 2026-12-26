package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func TestAIDomainBuildCloudSyncDeltaFiltersRedactsAndRespectsCursor(t *testing.T) {
	dom := NewAIDomainService(nil, do.AIAccessPolicy{
		AllowedAdminIDs:          []uint64{1},
		PrivateKnowledgeAdminIDs: []uint64{1},
	}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	t0 := time.Date(2026, 12, 20, 1, 0, 0, 0, time.UTC)

	st := &do.AIState{
		AdminID:          1,
		PrivateKnowledge: true,
		Conversations: []do.AIConversation{
			{
				ID: "conv-general", Title: "闲聊", ContextMode: consts.AIContextGeneral, UpdateAt: t0.Add(2 * time.Minute),
				Messages: []do.AIMessage{{ID: "m0", Role: consts.AIRoleUser, Status: consts.AIStatusCompleted, Content: "general chat", CreateAt: t0.Add(2 * time.Minute)}},
			},
			{
				ID: "conv-proj", Title: "公考刷题", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelCC, UpdateAt: t0.Add(5 * time.Minute),
				Messages: []do.AIMessage{
					{ID: "m1", Role: consts.AIRoleUser, Status: consts.AIStatusCompleted, Content: "旧消息", CreateAt: t0},
					{ID: "m2", Role: consts.AIRoleUser, Status: consts.AIStatusCompleted, Content: "第 87 题选 A，sk-secretkey1234567890", CreateAt: t0.Add(3 * time.Minute)},
					{ID: "m3", Role: consts.AIRoleAssistant, Status: consts.AIStatusPending, Content: "pending", CreateAt: t0.Add(4 * time.Minute)},
					{ID: "m4", Role: consts.AIRoleAssistant, Status: consts.AIStatusCompleted, ModelKey: consts.AIModelCC, Content: "正确！下一题第 88 题", CreateAt: t0.Add(5 * time.Minute)},
				},
			},
		},
	}

	view, err := dom.BuildCloudSyncDelta(access, st, t0, 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(view.Conversations) != 1 || view.Conversations[0].ID != "conv-proj" {
		t.Fatalf("expected only project conversation, got %+v", view.Conversations)
	}
	msgs := view.Conversations[0].Messages
	// after 兼容入口现在按会话更新导出完整已完成消息，旧消息由本机 ID 去重。
	if len(msgs) != 3 || msgs[0].ID != "m1" || msgs[1].ID != "m2" || msgs[2].ID != "m4" {
		t.Fatalf("unexpected filtered messages: %+v", msgs)
	}
	if strings.Contains(msgs[1].Content, "sk-secretkey") || !strings.Contains(msgs[1].Content, "[凭据已隐藏]") {
		t.Fatalf("secret not redacted: %q", msgs[1].Content)
	}
	if !view.LatestAt.Equal(t0.Add(5*time.Minute)) || view.HasMore {
		t.Fatalf("unexpected cursor/hasMore: latest=%v hasMore=%v", view.LatestAt, view.HasMore)
	}

	// Non-owner or missing private access fails closed
	if _, err := dom.BuildCloudSyncDelta(do.AIAccess{AdminID: 2, PrivateKnowledge: true}, st, t0, 10); err == nil {
		t.Fatal("expected permission error for mismatched owner")
	}
	if _, err := dom.BuildCloudSyncDelta(do.AIAccess{AdminID: 1, PrivateKnowledge: false}, st, t0, 10); err == nil {
		t.Fatal("expected permission error without private knowledge")
	}
}
