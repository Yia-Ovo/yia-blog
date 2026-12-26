package do

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func studyStorageFixture() AIStudyMemory {
	now := time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
	return AIStudyMemory{AdminID: 1, StudyID: "yia-blog:gx-police-ai-exam", ProjectID: "yia-blog", OriginLinkID: "study_link_00000001", Revision: 1, Summary: "摘要", Progress: "进度", PendingQuestion: "待答", ArchiveSHA256: strings.Repeat("a", 64), UpdatedAt: now, LastSaveRequestID: "save_request_00000001", LastSaveHash: strings.Repeat("b", 64), RecentTurns: []AIStudyTurn{{RequestID: "study_turn_00000001", ConversationID: "native.session-001", Question: "完整问题", Answer: "完整订正", CompletedAt: now}}}
}

func TestStudyMemoryStorageConversationFormatPreservesNativeIdentifiers(t *testing.T) {
	for _, id := range []string{"native01", "native.session-001", ".native-session", "cloud_chat_00000001", strings.Repeat("a", 128)} {
		if !ValidAIStudyStorageConversationID(id) {
			t.Fatalf("valid native/cloud storage identifier rejected: %q", id)
		}
	}
	for _, id := range []string{"", "short01", strings.Repeat("a", 129), "../native", "native..session", "native/session", `native\session`, "C:session", "原生会话标识"} {
		if ValidAIStudyStorageConversationID(id) {
			t.Fatalf("unsafe storage identifier accepted: %q", id)
		}
	}
}

func TestStudyMemoryStorageSnapshotKeepsFullBoundedData(t *testing.T) {
	state := studyStorageFixture()
	state.Summary = strings.Repeat("摘", AIStudySummaryMaxRunes)
	state.Progress = strings.Repeat("进", AIStudyProgressMaxRunes)
	state.PendingQuestion = strings.Repeat("题", AIStudyPendingMaxRunes)
	state.RecentTurns[0].Question = strings.Repeat("问", 4000)
	state.RecentTurns[0].Answer = strings.Repeat("答", 12000)
	for i := 1; i < AIStudyRecentMaxTurns; i++ {
		turn := state.RecentTurns[0]
		turn.RequestID = fmt.Sprintf("study_turn_%08d", i+1)
		state.RecentTurns = append(state.RecentTurns, turn)
	}
	if err := ValidateAIStudyMemoryStorage(&state); err != nil {
		t.Fatalf("full-capacity data rejected: %v", err)
	}
	if len([]rune(state.RecentTurns[0].Answer)) != 12000 {
		t.Fatal("schema validation truncated stored answer")
	}
	initial := AIStudyMemory{AdminID: 1, StudyID: "other-project:exam-topic", ProjectID: "other-project"}
	if err := ValidateAIStudyMemoryStorage(&initial); err != nil {
		t.Fatalf("uninitialized storage schema confused format with project authorization: %v", err)
	}
}

func TestStudyMemoryStorageRejectsCorruptSnapshots(t *testing.T) {
	mutations := map[string]func(*AIStudyMemory){
		"owner":       func(s *AIStudyMemory) { s.AdminID = 0 },
		"key":         func(s *AIStudyMemory) { s.StudyID = "yia-blog:../exam" },
		"project":     func(s *AIStudyMemory) { s.ProjectID = "other-project" },
		"origin":      func(s *AIStudyMemory) { s.OriginLinkID = "../outside" },
		"hash":        func(s *AIStudyMemory) { s.ArchiveSHA256 = "missing" },
		"receipt":     func(s *AIStudyMemory) { s.LastSaveRequestID = "missing" },
		"timestamp":   func(s *AIStudyMemory) { s.UpdatedAt = time.Time{} },
		"summary":     func(s *AIStudyMemory) { s.Summary = strings.Repeat("字", AIStudySummaryMaxRunes+1) },
		"progress":    func(s *AIStudyMemory) { s.Progress = strings.Repeat("字", AIStudyProgressMaxRunes+1) },
		"pending":     func(s *AIStudyMemory) { s.PendingQuestion = strings.Repeat("字", AIStudyPendingMaxRunes+1) },
		"utf8":        func(s *AIStudyMemory) { s.Summary = string([]byte{0xff}) },
		"answer":      func(s *AIStudyMemory) { s.RecentTurns[0].Answer = strings.Repeat("字", 12001) },
		"empty":       func(s *AIStudyMemory) { s.RecentTurns[0].Question = " \n" },
		"native_path": func(s *AIStudyMemory) { s.RecentTurns[0].ConversationID = "native/other" },
		"duplicate":   func(s *AIStudyMemory) { s.RecentTurns = append(s.RecentTurns, s.RecentTurns[0]) },
		"turn_count": func(s *AIStudyMemory) {
			for i := 1; i <= AIStudyRecentMaxTurns; i++ {
				turn := s.RecentTurns[0]
				turn.RequestID = fmt.Sprintf("study_turn_%08d", i+1)
				s.RecentTurns = append(s.RecentTurns, turn)
			}
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			state := studyStorageFixture()
			mutate(&state)
			if err := ValidateAIStudyMemoryStorage(&state); err == nil {
				t.Fatal("corrupt stored data accepted")
			}
		})
	}
	if err := ValidateAIStudyMemoryStorage(nil); err == nil {
		t.Fatal("missing snapshot accepted")
	}
}
