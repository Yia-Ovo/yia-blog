package convert

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"encoding/json"
	"testing"
)

func TestAIMessageModelBindingSurvivesStorageAndDTO(t *testing.T) {
	state := do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: "model-roundtrip", ContextMode: "general", ModelKey: "gemini", Messages: []do.AIMessage{
		{ID: "native", Role: "user", Content: "unknown native model"},
		{ID: "first-u", RequestID: "first-request", ModelKey: "default", Role: "user", Content: "first"},
		{ID: "first-a", RequestID: "first-request", ModelKey: "default", Role: "assistant", Content: "answer"},
		{ID: "second-u", RequestID: "second-request", ModelKey: "gemini", Role: "user", Content: "follow-up"},
	}}}}
	data, err := json.Marshal(AIStateToModel(&state))
	if err != nil {
		t.Fatal(err)
	}
	var stored model.AIStateModel
	if err := json.Unmarshal(data, &stored); err != nil {
		t.Fatal(err)
	}
	loaded := AIModelToState(stored)
	response := AIConversationToDTO(loaded.Conversations[0], true)
	for index, want := range []string{"", "default", "default", "gemini"} {
		if loaded.Conversations[0].Messages[index].ModelKey != want || response.Messages[index].ModelKey != want {
			t.Fatalf("message %d model dropped", index)
		}
	}
	if response.ModelKey != "gemini" || loaded.Conversations[0].Messages[1].RequestID != "first-request" {
		t.Fatal("conversation model or request identity changed")
	}
	legacy := AIModelToState(model.AIStateModel{Version: 3, AdminID: 1, Conversations: []model.AIConversationModel{{ID: "legacy", ContextMode: "general", Messages: []model.AIMessageModel{{ID: "native", Role: "user"}}}}})
	if legacy.Conversations[0].Messages[0].ModelKey != "" {
		t.Fatal("legacy native model was invented while reading")
	}
}
