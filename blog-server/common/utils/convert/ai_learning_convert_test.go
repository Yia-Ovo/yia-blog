package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestLearningAndProjectContinuationPersistWithoutExposingPrivateContext(t *testing.T) {
	score := 90
	review := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	original := do.AIState{AdminID: 1, PrivateKnowledge: true, Memory: "已有记忆", LearningRecords: []do.AILearningRecord{{ID: "learning_record_0001", Question: "问题", Answer: "回答", Correction: "订正", Score: &score, NextStep: "下一题", ReviewAt: &review, UpdatedAt: review}}, Conversations: []do.AIConversation{{ID: "cloud_conversation_0001", ContextMode: "project", OriginLinkID: "link_continuation_0001", OriginLinkContext: "PRIVATE_CONTEXT_NOT_FOR_BROWSER", OriginLinkUpdatedAt: review}}}
	raw, err := json.Marshal(AIStateToModel(&original))
	if err != nil {
		t.Fatal(err)
	}
	var persisted model.AIStateModel
	if err = json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	restored := AIModelToState(persisted)
	if len(restored.LearningRecords) != 1 || restored.LearningRecords[0].NextStep != "下一题" || *restored.LearningRecords[0].Score != 90 || !restored.LearningRecords[0].ReviewAt.Equal(review) {
		t.Fatalf("learning did not survive persistence: %+v", restored.LearningRecords)
	}
	if restored.Memory != "已有记忆" || restored.Conversations[0].OriginLinkContext != original.Conversations[0].OriginLinkContext {
		t.Fatal("existing memory/continuation lost")
	}
	view := AIConversationToDTO(restored.Conversations[0], true)
	raw, err = json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "PRIVATE_CONTEXT_NOT_FOR_BROWSER") || !strings.Contains(string(raw), "origin_link_id") || !strings.Contains(string(raw), "origin_link_updated_at") {
		t.Fatalf("private context exposed or metadata absent: %s", raw)
	}
	record := AILearningRecordToDTO(restored.LearningRecords[0])
	*record.Score = 10
	if *restored.LearningRecords[0].Score != 90 {
		t.Fatal("DTO mutated persisted score")
	}
}

func TestLearningFieldsAreBackwardCompatibleWithVersionThreeState(t *testing.T) {
	old := model.AIStateModel{Version: 3, AdminID: 1, PrivateKnowledge: true, Memory: "项目记忆", GeneralMemory: "通用记忆", Conversations: []model.AIConversationModel{{ID: "conversation_old_0001", ContextMode: "project"}}}
	state := AIModelToState(old)
	if len(state.LearningRecords) != 0 || state.Memory != old.Memory || state.GeneralMemory != old.GeneralMemory || state.Conversations[0].OriginLinkID != "" {
		t.Fatal("legacy state changed")
	}
}
