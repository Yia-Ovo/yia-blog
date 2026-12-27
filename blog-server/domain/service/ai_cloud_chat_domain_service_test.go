package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestCloudChatRestoresOneTopicAcrossLinksAndKeepsOriginals(t *testing.T) {
	s := &AIDomainService{}
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	state := &do.AIState{AdminID: 1}
	source := &do.AIProjectLinkContinuation{AdminID: 1, LinkID: "cloud_source_link0001", ProjectID: "yia-blog", Title: "训练", Messages: []do.AIMessage{{ID: "original_question", Role: "user", Content: "第42题完整选项", Status: "completed"}, {ID: "original_answer", Role: "assistant", Content: "原批改最后一段", Status: "completed"}}}
	now := time.Now()
	first, err := s.OpenCloudChat(state, access, "", "yia-blog:gx-police-ai-exam", source, now)
	if err != nil {
		t.Fatal(err)
	}
	before := append([]do.AIMessage(nil), first.Messages...)
	source.LinkID = "cloud_source_link0002"
	second, err := s.OpenCloudChat(state, access, "", "yia-blog:gx-police-ai-exam", source, now.Add(time.Minute))
	if err != nil || second.ID != first.ID || len(state.Conversations) != 1 || !reflect.DeepEqual(second.Messages, before) {
		t.Fatalf("two devices forked or rewrote originals: %+v %v", state, err)
	}
	other, err := s.OpenCloudChat(state, access, "", "yia-blog:interview", source, now)
	if err != nil || other.ID == first.ID || len(state.Conversations) != 2 {
		t.Fatalf("topics mixed: %+v %v", state, err)
	}
}

func TestCloudChatModelSelectionPreservesRequestsAndRejectsPendingAndForeign(t *testing.T) {
	s := &AIDomainService{}
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	state := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: "cloud_conversation01", ContextMode: consts.AIContextProject, OriginLinkID: "cloud_source_link0001", OriginLinkProjectID: "yia-blog", ModelKey: "sol", Messages: []do.AIMessage{{RequestID: "original_request0001", ModelKey: "sol", Role: "assistant", Status: "completed", Content: "原回答全文"}}}}}
	options := []do.AIModelOption{{ID: "sol"}, {ID: "gemini"}}
	before := append([]do.AIMessage(nil), state.Conversations[0].Messages...)
	c, err := s.SelectCloudChatModel(state, access, state.Conversations[0].ID, "yia-blog", "neon", options, time.Now())
	if err != nil || c.ModelKey != "gemini" || !reflect.DeepEqual(c.Messages, before) {
		t.Fatalf("model selection changed original request: %+v %v", c, err)
	}
	c.Messages = append(c.Messages, do.AIMessage{Status: "pending"})
	if _, err := s.SelectCloudChatModel(state, access, c.ID, "yia-blog", "sol", options, time.Now()); err == nil || c.ModelKey != "gemini" {
		t.Fatal("changed model while pending")
	}
	if _, err := s.CloudChatConversation(state, access, c.ID, "yia-project"); err == nil {
		t.Fatal("foreign project accepted")
	}
	if _, err := s.CloudChatConversation(state, do.AIAccess{AdminID: 2, PrivateKnowledge: true}, c.ID, "yia-blog"); err == nil {
		t.Fatal("foreign account accepted")
	}
}

func TestRegisteredModelAttemptPlanUsesActualRegisteredKeys(t *testing.T) {
	s := &AIDomainService{}
	options := []do.AIModelOption{{ID: "sol"}, {ID: "future", Name: "Future", Model: "future-1"}}
	plan := s.BuildModelAttemptPlan("future", options)
	if !reflect.DeepEqual(plan, []string{"future", "sol"}) {
		t.Fatal(plan)
	}
	if err := s.ValidateModelRegistration(options[1], options[:1]); err != nil {
		t.Fatal(err)
	}
	if err := s.ValidateModelRegistration(do.AIModelOption{ID: "https://bad", Name: "bad", Model: "x"}, options); err == nil {
		t.Fatal("endpoint accepted as model key")
	}
}

func TestRegisteredModelLimitMatchesHealthSlotsWithOnlyOneBuiltin(t *testing.T) {
	s := &AIDomainService{}
	options := []do.AIModelOption{{ID: "default"}}
	for i := 0; i < consts.AIModelHealthMaxChannels-consts.AIModelHealthChannelCount; i++ {
		option := do.AIModelOption{ID: fmt.Sprintf("extra-%d", i), Name: "Extra", Model: "extra-1"}
		if err := s.ValidateModelRegistration(option, options); err != nil {
			t.Fatal(err)
		}
		options = append(options, option)
	}
	if err := s.ValidateModelRegistration(do.AIModelOption{ID: "overflow", Name: "Extra", Model: "extra-1"}, options); err == nil {
		t.Fatal("accepted model without a health slot")
	}
}

func TestCloudChatFixedIDCannotMixTrainingIntoGeneralProjectChat(t *testing.T) {
	s := &AIDomainService{}
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	state := &do.AIState{AdminID: 1}
	source := &do.AIProjectLinkContinuation{AdminID: 1, LinkID: "cloud_source_link0001", ProjectID: "yia-blog", Title: "Project"}
	c, err := s.OpenCloudChat(state, access, "", "", source, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c.StudyID = "yia-blog:gx-police-ai-exam"
	if _, err := s.OpenCloudChat(state, access, "", "", source, time.Now()); err == nil {
		t.Fatal("general chat returned an existing training topic")
	}
}
