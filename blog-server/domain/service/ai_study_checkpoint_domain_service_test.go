package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStudyMemoryStableKeySeparatesUsersProjectsAndTopics(t *testing.T) {
	domain := NewAIStudyMemoryDomainService()
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	key, err := domain.ResolveStudyKey(access, "yia-blog", "")
	if err != nil || key != "yia-blog:gx-police-ai-exam" {
		t.Fatalf("default stable key: %q %v", key, err)
	}
	if repeated, err := domain.ResolveStudyKey(access, "yia-blog", key); err != nil || repeated != key {
		t.Fatalf("canonical key round trip: %q %v", repeated, err)
	}
	if other, err := domain.ResolveStudyKey(access, "yia-blog", "go-interview"); err != nil || other == key {
		t.Fatal("different topic inherited exam identity")
	}
	if _, err := domain.ResolveStudyKey(access, "yia-project", ""); err == nil {
		t.Fatal("unapproved project allowed")
	}
	for _, topic := range []string{"../exam", "other-project:exam", "exam/../../secret", "exam:extra"} {
		if _, err := domain.ResolveStudyKey(access, "yia-blog", topic); err == nil {
			t.Fatalf("invalid topic accepted: %q", topic)
		}
	}
	if _, err := domain.ResolveStudyKey(do.AIAccess{AdminID: 1}, "yia-blog", ""); err == nil {
		t.Fatal("non-private actor resolved study state")
	}
}

func TestStudyMemoryCheckpointIsAtomicAndCarriesCompletedContext(t *testing.T) {
	domain, st, access, now := studyDomainFixture()
	turn := do.AIStudyTurn{RequestID: "study_turn_00000001", ConversationID: "study_chat_00000001", Question: "判断题", Answer: "订正与下一题", CompletedAt: now}
	invalid := turn
	invalid.Answer = ""
	if _, err := domain.SaveCheckpoint(st, access, "save_request_00000001", 0, "摘要", "进度", "", "完整训练档案", []do.AIStudyTurn{invalid}, now); err == nil || st.Revision != 0 {
		t.Fatal("invalid checkpoint partially saved")
	}
	saved, err := domain.SaveCheckpoint(st, access, "save_request_00000001", 0, "摘要", "用户进度", "", "完整训练档案", []do.AIStudyTurn{turn}, now)
	if err != nil || saved.Revision != 1 || len(saved.RecentTurns) != 1 || !strings.Contains(saved.PendingQuestion, "订正与下一题") || saved.Progress != "用户进度" {
		t.Fatalf("checkpoint missing context: %#v %v", saved, err)
	}
	before := *st
	if _, err := domain.SaveCheckpoint(st, access, "save_request_00000001", 0, "摘要", "用户进度", "", "完整训练档案", nil, now.Add(time.Hour)); err != nil || !reflect.DeepEqual(before, *st) {
		t.Fatal("checkpoint retry changed current context")
	}
}

func TestStudyMemoryConversationBindsStableTopicAndTrustedProject(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 1)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	st := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: "study_chat_00000001", OriginLinkID: "study_link_00000001", OriginLinkProjectID: "yia-blog", ContextMode: consts.AIContextProject}}}
	if err := domain.BindStudyConversation(st, access, "study_chat_00000001", "yia-blog:gx-police-ai-exam"); err != nil {
		t.Fatal(err)
	}
	if project, err := domain.SavedStudyProjectID(st, access, "study_link_00000001"); err != nil || project != "yia-blog" {
		t.Fatalf("saved trusted identity: %q %v", project, err)
	}
	assertStudyCode(t, domain.BindStudyConversation(st, access, "study_chat_00000001", "yia-blog:another-topic"), 409)
	st.Conversations[0].OriginLinkProjectID = ""
	if project, err := domain.SavedStudyProjectID(st, access, "study_link_00000001"); err != nil || project != "" {
		t.Fatal("legacy empty project was guessed or blocked live-source verification")
	}
}

func TestStudyMemoryLegacyBindingRequiresVerifiedExistingSource(t *testing.T) {
	domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 1)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	c := do.AIConversation{ID: "study_chat_00000001", OriginLinkID: "study_link_00000001", ContextMode: consts.AIContextProject}
	st := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{c}}
	key := "yia-blog:gx-police-ai-exam"
	if err := domain.BindStudyConversation(st, access, c.ID, key); err == nil {
		t.Fatal("empty legacy project bound without verified source")
	}
	if err := domain.BindStudyConversation(st, access, c.ID, key, "yia-project"); err == nil || st.Conversations[0].OriginLinkProjectID != "" {
		t.Fatal("mismatched verified project changed legacy identity")
	}
	if err := domain.BindStudyConversation(st, access, c.ID, key, "yia-blog"); err != nil || st.Conversations[0].OriginLinkProjectID != "yia-blog" || st.Conversations[0].StudyID != key {
		t.Fatalf("verified legacy upgrade failed: %v", err)
	}
	st.Conversations = nil
	if err := domain.BindStudyConversation(st, access, c.ID, key, "yia-blog"); err == nil || len(st.Conversations) != 0 {
		t.Fatal("verified project revived a deleted conversation")
	}
	st.Conversations = []do.AIConversation{c}
	st.Conversations[0].StudyID = "yia-blog:other-topic"
	if err := domain.BindStudyConversation(st, access, c.ID, key, "yia-blog"); err == nil || st.Conversations[0].OriginLinkProjectID != "" {
		t.Fatal("conflicting topic partially stamped source identity")
	}
}

func TestStudyMemoryWarningRetainsFullAnswersAndIsIdempotent(t *testing.T) {
	for _, size := range []int{10, consts.AIAnswerMaxRunes} {
		domain := NewAIDomainService(nil, do.AIAccessPolicy{}, 1)
		answer := strings.Repeat("字", size)
		st := &do.AIState{AdminID: 1, Conversations: []do.AIConversation{{ID: "study_chat_00000001", OriginLinkID: "study_link_00000001", ContextMode: consts.AIContextProject, UpdateAt: time.Now(), Messages: []do.AIMessage{{RequestID: "study_turn_00000001", Role: consts.AIRoleAssistant, Content: answer, Status: consts.AIStatusCompleted}}}}}
		access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
		if err := domain.StudyPersistenceWarning(st, access, "study_chat_00000001", "study_turn_00000001"); err != nil {
			t.Fatal(err)
		}
		c := &st.Conversations[0]
		if !strings.HasPrefix(c.Messages[0].Content, answer) || (size == consts.AIAnswerMaxRunes && len(c.Messages) != 2) {
			t.Fatal("warning truncated completed answer")
		}
		before := len(c.Messages)
		content := c.Messages[0].Content
		if err := domain.StudyPersistenceWarning(st, access, c.ID, "study_turn_00000001"); err != nil || len(c.Messages) != before || c.Messages[0].Content != content {
			t.Fatal("warning retry duplicated persisted notification")
		}
	}
}

func TestStudyMemoryNativeSourceIDDoesNotNeedCloudConversationIdentity(t *testing.T) {
	domain, st, access, now := studyDomainFixture()
	if _, err := domain.Save(st, access, "save_request_00000001", 0, "摘要", "进度", "", "完整归档", now); err != nil {
		t.Fatal(err)
	}
	turn := do.AIStudyTurn{RequestID: "study_turn_00000001", ConversationID: "native.session-0001", Question: "本机问题", Answer: "本机完整回答", CompletedAt: now}
	if err := domain.AppendTurn(st, access, turn); err != nil || st.RecentTurns[0].ConversationID != turn.ConversationID {
		t.Fatalf("native source rejected or disguised: %v", err)
	}
	for _, id := range []string{"../outside", `native\outside`, "native/other", "x", "native..session"} {
		if ValidStudyConversationID(id) {
			t.Fatalf("invalid native identity allowed: %q", id)
		}
	}
}
