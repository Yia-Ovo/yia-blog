package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func TestLearningRecordsPreserveUserDecisionsAndOwnership(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 10)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	st := &do.AIState{AdminID: 1}
	score := 80
	review := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	v := do.AILearningRecord{ID: "learning_record_0001", Question: "问题", Answer: "回答", Correction: "订正", Score: &score, NextStep: "下一题", ReviewAt: &review}
	saved, err := s.SaveLearningRecord(st, access, v, review)
	if err != nil || saved.UpdatedAt != review {
		t.Fatalf("save: %+v %v", saved, err)
	}
	score = 10
	*saved.Score = 20
	got, err := s.LearningRecords(st, access, "")
	if err != nil || len(got) != 1 || *got[0].Score != 80 {
		t.Fatalf("record aliased mutable input: %+v %v", got, err)
	}
	if _, err = s.LearningRecords(st, do.AIAccess{AdminID: 2, PrivateKnowledge: true}, ""); err == nil {
		t.Fatal("wrong owner read records")
	}
	if _, err = s.LearningRecords(st, do.AIAccess{AdminID: 1}, ""); err == nil {
		t.Fatal("nonprivate user read records")
	}
	invalid := 101
	v.Score = &invalid
	if _, err = s.SaveLearningRecord(st, access, v, review); err == nil || len(st.LearningRecords) != 1 {
		t.Fatal("invalid score mutated records")
	}
	if err = s.DeleteLearningRecord(st, access, v.ID); err != nil || len(st.LearningRecords) != 0 {
		t.Fatal("delete failed")
	}
}
func TestProjectContinuationUsesCompletedHistoryWithoutChangingTasks(t *testing.T) {
	ai := NewAIDomainService(nil, do.AIAccessPolicy{}, 10)
	domain := NewAIProjectLinkDomainService(ai)
	now := time.Now().UTC()
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	linkID := "link_continuation_0001"
	source := &do.ProjectLinkState{AdminID: 1, Links: []do.ProjectLink{{LinkID: linkID, AdminID: 1, ProjectID: "yia-blog", WorkspaceID: "workspace_main_0001", Engine: consts.AIProjectLinkEngineCC, NativeSessionID: "session_native_0001", WorkspaceLabel: "main", UpdatedAt: now}}, Inputs: []do.ProjectLinkInput{
		{LinkID: linkID, AdminID: 1, RequestID: "completed_request_0001", Sequence: 1, Status: consts.AIProjectLinkInputCompleted, Content: "上一题", Answer: "原答案", UpdatedAt: now},
		{LinkID: linkID, AdminID: 1, RequestID: "uncertain_request_0001", Sequence: 2, Status: consts.AIProjectLinkInputUncertain, Content: "未知写任务", UpdatedAt: now},
	}}
	context, err := domain.BuildProjectLinkContinuation(source, access, linkID, now)
	if err != nil || len(context.Messages) != 2 || !strings.Contains(context.Context, "待核对") {
		t.Fatalf("context: %+v %v", context, err)
	}
	if source.Inputs[1].ReviewedAt != nil || source.Inputs[1].Status != consts.AIProjectLinkInputUncertain {
		t.Fatal("continuation changed original task")
	}
	st := &do.AIState{AdminID: 1}
	if err = ai.SeedProjectLinkConversation(st, access, "cloud_conversation_0001", context); err != nil {
		t.Fatal(err)
	}
	st.Conversations[0].Messages = append(st.Conversations[0].Messages, do.AIMessage{Content: "新云端回答"})
	context.Messages[0].Content = "更新的原记录"
	if err = ai.SeedProjectLinkConversation(st, access, "cloud_conversation_0001", context); err != nil || len(st.Conversations[0].Messages) != 3 || st.Conversations[0].Messages[0].Content != "上一题" {
		t.Fatal("retry overwrote cloud history")
	}
	context.LinkID = "different_link_0001"
	if err = ai.SeedProjectLinkConversation(st, access, "cloud_conversation_0001", context); err == nil {
		t.Fatal("source silently changed")
	}
}

func TestLearningLimitsAndDeletedConversationKeepRecordsIndependent(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 10)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Now().UTC()
	cid := "learning_conversation_0001"
	st := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: cid}}}
	record := do.AILearningRecord{ID: "learning_record_0001", ConversationID: cid, Question: "问题", NextStep: "复测"}
	if _, err := s.SaveLearningRecord(st, access, record, now); err != nil {
		t.Fatal(err)
	}
	st.Conversations = nil
	record.Correction = "补充订正"
	if _, err := s.SaveLearningRecord(st, access, record, now); err != nil {
		t.Fatal("deleted conversation prevented editing saved progress:", err)
	}
	list, err := s.LearningRecords(st, access, cid)
	if err != nil || len(list) != 1 || list[0].Correction != "补充订正" {
		t.Fatal("saved progress disappeared")
	}
	record.ID = "new_learning_record_0001"
	if _, err := s.SaveLearningRecord(st, access, record, now); err == nil {
		t.Fatal("new record accepted unverified conversation source")
	}
	record.ConversationID = ""
	record.Question = strings.Repeat("文", 4001)
	if _, err := s.SaveLearningRecord(st, access, record, now); err == nil {
		t.Fatal("overlong question accepted")
	}
	record.Question = "新问题"
	for len(st.LearningRecords) < aiLearningMaxRecords {
		st.LearningRecords = append(st.LearningRecords, do.AILearningRecord{ID: "existing_record_0001", Question: "旧问题"})
	}
	if _, err := s.SaveLearningRecord(st, access, record, now); err == nil {
		t.Fatal("record capacity exceeded")
	}
}
