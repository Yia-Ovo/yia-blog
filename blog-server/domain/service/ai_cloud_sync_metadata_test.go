package service

import (
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func TestCloudSyncMetadataSnapshotIncludesChangesAndClearsDeletedState(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	score := 90
	state := &do.AIState{
		AdminID: 1, Memory: "下一题：128；sk-secretkey1234567890", GeneralMemory: "通用资料不能回同步",
		LearningRecords: []do.AILearningRecord{{
			ID: "learning_record_0001", Question: "上一题", Answer: strings.Repeat("文", 12000),
			Correction: "订正", NextStep: "下一题", Score: &score, UpdatedAt: now,
		}},
	}
	view, err := domain.BuildCloudSyncDelta(access, state, now.Add(time.Hour), 1)
	if err != nil || !view.MetadataComplete || len(view.LearningRecords) != 1 || len(view.Conversations) != 0 {
		t.Fatalf("current metadata must be independent of question cursor: %+v %v", view, err)
	}
	if len([]rune(view.LearningRecords[0].Answer)) != 12000 || strings.Contains(view.ProjectMemory, "sk-secret") || strings.Contains(view.ProjectMemory, "通用资料") {
		t.Fatal("snapshot truncated records, leaked credentials, or exported general memory")
	}
	*view.LearningRecords[0].Score = 10
	if *state.LearningRecords[0].Score != 90 {
		t.Fatal("snapshot aliased persisted score")
	}
	updated := state.LearningRecords[0]
	updated.Correction, updated.NextStep = "新的订正", "复测"
	if _, err := domain.SaveLearningRecord(state, access, updated, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	view, err = domain.BuildCloudSyncDelta(access, state, now.Add(time.Hour), 1)
	if err != nil || view.LearningRecords[0].Correction != "新的订正" || view.LearningRecords[0].NextStep != "复测" {
		t.Fatal("saved corrections did not appear without a new cloud message", err)
	}
	if err := domain.DeleteLearningRecord(state, access, updated.ID); err != nil {
		t.Fatal(err)
	}
	state.Memory = ""
	view, err = domain.BuildCloudSyncDelta(access, state, now.Add(time.Hour), 1)
	if err != nil || !view.MetadataComplete || view.LearningRecords == nil || len(view.LearningRecords) != 0 || view.ProjectMemory != "" {
		t.Fatalf("empty current state must clear the local snapshot: %+v %v", view, err)
	}
}

func TestLearningAnswerUnicodeBoundaryPreservesFullAnswer(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	state := &do.AIState{AdminID: 1}
	record := do.AILearningRecord{ID: "learning_record_0001", Question: "问题", Answer: strings.Repeat("𠮷", 12000)}
	saved, err := domain.SaveLearningRecord(state, access, record, time.Now())
	if err != nil || saved.Answer != record.Answer {
		t.Fatal("12000-rune model answer could not be saved intact", err)
	}
	record.Answer += "𠮷"
	if _, err := domain.SaveLearningRecord(state, access, record, time.Now()); err == nil || state.LearningRecords[0].Answer != saved.Answer {
		t.Fatal("oversized answer must fail without changing the stored record")
	}
}
