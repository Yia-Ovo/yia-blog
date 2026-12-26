package service

import (
	"blog-server/domain/do"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func studyRevisionCurrent(st *do.AIStudyMemory) do.AIStudyMemory {
	result := *st
	result.RecentTurns = slices.Clone(st.RecentTurns)
	result.ArchiveOnlyTurns, result.ArchivedOnly = nil, false
	return result
}

func TestStudyMemoryRevisionStaleTurnKeepsNewerPhoneProgress(t *testing.T) {
	domain, st, access, now := studyDomainFixture()
	if _, err := domain.Save(st, access, "save_request_00000001", 0, "用户摘要", "用户确认进度", "原待答", "完整归档", now); err != nil {
		t.Fatal(err)
	}
	phone := do.AIStudyTurn{RequestID: "phone_turn_00000001", ConversationID: "cloud_chat_00000001", Question: "手机新问题", Answer: "手机最新下一题", CompletedAt: now.Add(time.Minute)}
	if err := domain.AppendTurnAtRevision(st, access, phone, 1); err != nil {
		t.Fatal(err)
	}
	before := studyRevisionCurrent(st)
	pc := do.AIStudyTurn{RequestID: "pc_late_turn_000001", ConversationID: "native.session-0001", Question: "此前本机问题", Answer: "此前本机完整回答", CompletedAt: now.Add(24 * time.Hour)}
	if err := domain.AppendTurnAtRevision(st, access, pc, 1); err != nil {
		t.Fatal(err)
	}
	if !st.ArchivedOnly || len(st.ArchiveOnlyTurns) != 1 || st.ArchiveOnlyTurns[0].Answer != pc.Answer || !reflect.DeepEqual(before, studyRevisionCurrent(st)) {
		t.Fatalf("late reply changed current progress: %#v", st)
	}
	pc.CompletedAt = pc.CompletedAt.Add(time.Hour)
	if err := domain.AppendTurnAtRevision(st, access, pc, 1); err != nil || len(st.ArchiveOnlyTurns) != 1 {
		t.Fatalf("time-only stale retry is not idempotent: %v", err)
	}
	pc.Answer = "同请求的新内容"
	assertStudyCode(t, domain.AppendTurnAtRevision(st, access, pc, 1), 409)
	if !reflect.DeepEqual(before, studyRevisionCurrent(st)) {
		t.Fatal("conflicting stale retry modified current")
	}
	result := studyMemoryClone(st)
	if len(result.ArchiveOnlyTurns) != 0 || !result.ArchivedOnly {
		t.Fatal("write-only late events leaked into response state")
	}
}

func TestStudyMemoryRevisionFutureRejectedAndEqualAdvances(t *testing.T) {
	domain, st, access, now := studyDomainFixture()
	if _, err := domain.Save(st, access, "save_request_00000001", 0, "摘要", "进度", "待答", "完整归档", now); err != nil {
		t.Fatal(err)
	}
	turn := do.AIStudyTurn{RequestID: "phone_turn_00000001", ConversationID: "cloud_chat_00000001", Question: "新问题", Answer: "新订正和下一题", CompletedAt: now.Add(time.Minute)}
	before := studyRevisionCurrent(st)
	assertStudyCode(t, domain.AppendTurnAtRevision(st, access, turn, 2), 409)
	if !reflect.DeepEqual(before, studyRevisionCurrent(st)) || st.ArchivedOnly {
		t.Fatal("future base revision changed current")
	}
	if err := domain.AppendTurnAtRevision(st, access, turn, 1); err != nil || st.Revision != 2 || len(st.RecentTurns) != 1 || !strings.Contains(st.PendingQuestion, turn.Answer) || st.ArchivedOnly {
		t.Fatalf("equal revision did not advance: %#v %v", st, err)
	}
	before = studyRevisionCurrent(st)
	turn.CompletedAt = now.Add(time.Hour)
	if err := domain.AppendTurnAtRevision(st, access, turn, 2); err != nil || !reflect.DeepEqual(before, studyRevisionCurrent(st)) {
		t.Fatalf("equal retry changed semantic event: %v", err)
	}
	if err := domain.AppendTurnAtRevision(st, access, turn, 1); err != nil || !st.ArchivedOnly || len(st.ArchiveOnlyTurns) != 0 || !reflect.DeepEqual(before, studyRevisionCurrent(st)) {
		t.Fatalf("recent stale retry changed current: %v", err)
	}
	turn.Answer = "改写手机答案"
	assertStudyCode(t, domain.AppendTurnAtRevision(st, access, turn, 1), 409)
}

func TestStudyMemoryRevisionStaleTurnStillRequiresOwnershipAndCompleteInput(t *testing.T) {
	domain, st, access, now := studyDomainFixture()
	if _, err := domain.Save(st, access, "save_request_00000001", 0, "摘要", "进度", "待答", "完整归档", now); err != nil {
		t.Fatal(err)
	}
	turn := do.AIStudyTurn{RequestID: "pc_late_turn_000001", ConversationID: "native.session-0001", Question: "本机问题", Answer: "本机回答", CompletedAt: now}
	for _, actor := range []do.AIAccess{{AdminID: 2, PrivateKnowledge: true}, {AdminID: 1}} {
		assertStudyCode(t, domain.AppendTurnAtRevision(st, actor, turn, 0), 403)
	}
	invalid := turn
	invalid.Answer = strings.Repeat("字", 12001)
	assertStudyCode(t, domain.AppendTurnAtRevision(st, access, invalid, 0), 400)
	if len(st.ArchiveOnlyTurns) != 0 || st.ArchivedOnly {
		t.Fatal("invalid late event was staged")
	}
	st.OriginLinkID = ""
	assertStudyCode(t, domain.AppendTurnAtRevision(st, access, turn, 0), 400)
}
