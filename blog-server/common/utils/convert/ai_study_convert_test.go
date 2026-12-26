package convert

import (
	"blog-server/domain/do"
	"encoding/json"
	"strings"
	"testing"
)

func TestStudySnapshotDoesNotExposeArchivesOrInternalIdentity(t *testing.T) {
	st := &do.AIStudyMemory{AdminID: 1, StudyID: "yia-blog:gx-police-ai-exam", ProjectID: "yia-blog", OriginLinkID: "study_link_00000001", Revision: 7, Archive: "private-full-archive", LastSaveRequestID: "private-request", LastSaveHash: "private-hash", Summary: "最新摘要"}
	raw, err := json.Marshal(AIStudyMemoryToDTO(st, "gpt-6.1-sol"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, private := range []string{"private-full-archive", "private-request", "private-hash", "admin_id", "last_save", "\"archive\":"} {
		if strings.Contains(text, private) {
			t.Fatalf("snapshot leaked %q: %s", private, text)
		}
	}
	if !strings.Contains(text, `"study_id":"yia-blog:gx-police-ai-exam"`) || !strings.Contains(text, `"recent_turns":[]`) {
		t.Fatal("stable identity or explicit empty snapshot missing:", text)
	}
}

func TestStudyConversationBindingSurvivesModelRoundTrip(t *testing.T) {
	st := do.AIState{AdminID: 1, PrivateKnowledge: true, Conversations: []do.AIConversation{{ID: "study_cloud_chat_0001", ContextMode: "project", StudyID: "yia-blog:gx-police-ai-exam", OriginLinkID: "study_link_00000001", OriginLinkProjectID: "yia-blog"}}}
	roundtrip := AIModelToState(AIStateToModel(&st))
	c := roundtrip.Conversations[0]
	if c.StudyID != st.Conversations[0].StudyID || c.OriginLinkProjectID != "yia-blog" || AIConversationToDTO(c, false).StudyID != c.StudyID {
		t.Fatal("study binding lost during storage/DTO conversion")
	}
}

func TestStudySnapshotArchiveOnlyReceiptIsExplicitAndTransient(t *testing.T) {
	st := &do.AIStudyMemory{StudyID: "yia-blog:gx-police-ai-exam", ArchivedOnly: true, ArchiveOnlyTurns: []do.AIStudyTurn{{Question: "private-late-question", Answer: "private-late-answer"}}}
	raw, err := json.Marshal(AIStudyMemoryToDTO(st, "gpt-6.1-sol"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.Contains(text, `"archived_only":true`) || strings.Contains(text, "private-late") || strings.Contains(text, "archive_only_turns") {
		t.Fatal("archive-only receipt missing or private events exposed:", text)
	}
	st.ArchivedOnly = false
	raw, err = json.Marshal(AIStudyMemoryToDTO(st, "gpt-6.1-sol"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "archived_only") {
		t.Fatal("normal snapshot contains archive-only receipt")
	}
}
