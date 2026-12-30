package convert_test

import (
	legacy "blog-server/common/utils/convert"
	"blog-server/domain/do"
	infraconvert "blog-server/infra/convert"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestAIStateMappingPreservesStoredBytesAndRestoredState(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	states := []do.AIState{
		{AdminID: 1},
		{AdminID: 2, PrivateKnowledge: true, Memory: "项目原文", GeneralMemory: "通用原文", Day: "2026-01-02",
			Conversations: []do.AIConversation{{ID: "synthetic-chat", ContextMode: "project", StudyID: "synthetic-study", OriginLinkID: "synthetic-link", OriginLinkProjectID: "synthetic-project", OriginLinkContext: "原文来源", OriginLinkUpdatedAt: at, UpdateAt: at,
				Messages: []do.AIMessage{{ID: "synthetic-message", RequestID: "synthetic-request", Role: "user", Content: "完整原文", CreateAt: at, Sources: []do.AISource{}, Attachments: []do.AIAttachment{{Name: "原文.txt", MediaType: "text/plain", Data: "附件内容"}}}}}}},
	}
	for _, state := range states {
		old := legacy.AIStateToModel(&state)
		fresh := infraconvert.AIStateToModel(&state)
		oldBytes, err := json.Marshal(old)
		if err != nil {
			t.Fatal(err)
		}
		newBytes, err := json.Marshal(fresh)
		if err != nil {
			t.Fatal(err)
		}
		if string(oldBytes) != string(newBytes) {
			t.Fatalf("stored state format changed\nold=%s\nnew=%s", oldBytes, newBytes)
		}
		if !reflect.DeepEqual(legacy.AIModelToState(old), infraconvert.AIModelToState(fresh)) {
			t.Fatal("restored state changed")
		}
	}
}

func TestStudyEventMappingPreservesOriginalFields(t *testing.T) {
	source := do.AIStudyTurn{RequestID: "synthetic-request", ConversationID: "synthetic-conversation", Question: "完整问题", Answer: "完整回答", CompletedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	if !reflect.DeepEqual(legacy.AIStudyTurnToModel(source), infraconvert.AIStudyTurnToModel(source)) {
		t.Fatal("study event format changed")
	}
}
