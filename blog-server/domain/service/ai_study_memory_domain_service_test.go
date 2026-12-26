package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"reflect"
	"strings"
	"testing"
	"time"
)

func studyDomainFixture() (*AIStudyMemoryDomainService, *do.AIStudyMemory, do.AIAccess, time.Time) {
	return NewAIStudyMemoryDomainService(), &do.AIStudyMemory{AdminID: 1, StudyID: "yia-blog:gx-police-ai-exam", ProjectID: "yia-blog", OriginLinkID: "study_link_00000001"}, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC)
}

func assertStudyCode(t *testing.T, err error, code int) {
	t.Helper()
	value, ok := err.(common.Errno)
	if !ok || value.Code != code {
		t.Fatalf("want code %d, got %v", code, err)
	}
}

func TestStudyMemoryCommandOnlyMatchesWholeCurrentInput(t *testing.T) {
	s, _, _, _ := studyDomainFixture()
	for _, content := range []string{"长期记忆化", " \n长期记忆化\t"} {
		if !s.IsMemoryCommand(content, false) {
			t.Fatalf("did not match standalone command: %q", content)
		}
	}
	for _, content := range []string{"请长期记忆化", "“长期记忆化”", "长期记忆化\n继续刷题", "> 长期记忆化", "用户：长期记忆化"} {
		if s.IsMemoryCommand(content, false) {
			t.Fatalf("matched historical or non-command input: %q", content)
		}
	}
	if s.IsMemoryCommand("长期记忆化", true) {
		t.Fatal("attachment message triggered save")
	}
}

func TestStudyMemorySaveOwnershipVersionAndIdempotency(t *testing.T) {
	s, st, access, now := studyDomainFixture()
	for _, forbidden := range []do.AIAccess{{AdminID: 2, PrivateKnowledge: true}, {AdminID: 1}} {
		_, err := s.Save(st, forbidden, "save_request_00000001", 0, "摘要", "进度", "待答", "完整训练归档", now)
		assertStudyCode(t, err, 403)
	}
	saved, err := s.Save(st, access, "save_request_00000001", 0, " 摘要 ", "进度", "待答", "完整训练归档", now)
	if err != nil || saved.Revision != 1 || saved.Archive != "" || st.Archive != "完整训练归档" || saved.Summary != "摘要" {
		t.Fatalf("save: %#v %v", saved, err)
	}
	before := *st
	again, err := s.Save(st, access, "save_request_00000001", 0, "摘要", "进度", "待答", "完整训练归档", now.Add(time.Minute))
	if err != nil || again.Revision != 1 || !reflect.DeepEqual(before, *st) {
		t.Fatalf("same request changed saved state: %#v %v", st, err)
	}
	_, err = s.Save(st, access, "save_request_00000001", 1, "伪造的新摘要", "进度", "待答", "完整训练归档", now)
	assertStudyCode(t, err, 409)
	_, err = s.Save(st, access, "save_request_00000002", 0, "旧手机摘要", "进度", "待答", "完整训练归档", now)
	assertStudyCode(t, err, 409)
	if !reflect.DeepEqual(before, *st) {
		t.Fatal("rejected save mutated state")
	}
	saved.RecentTurns = append(saved.RecentTurns, do.AIStudyTurn{Question: "修改返回值"})
	if len(st.RecentTurns) != 0 {
		t.Fatal("saved result aliases current turns")
	}
}

func TestStudyMemorySaveRejectsOversizeInsteadOfTruncating(t *testing.T) {
	for _, field := range []string{"summary", "progress", "pending", "archive", "utf8", "empty"} {
		t.Run(field, func(t *testing.T) {
			s, st, access, now := studyDomainFixture()
			summary, progress, pending, archive := "摘要", "进度", "待答", "完整正文"
			switch field {
			case "summary":
				summary = strings.Repeat("中", AIStudySummaryMaxRunes+1)
			case "progress":
				progress = strings.Repeat("中", AIStudyProgressMaxRunes+1)
			case "pending":
				pending = strings.Repeat("中", AIStudyPendingMaxRunes+1)
			case "archive":
				archive = strings.Repeat("a", AIStudyArchiveMaxBytes+1)
			case "utf8":
				archive = string([]byte{0xff})
			case "empty":
				archive = " \n"
			}
			_, err := s.Save(st, access, "save_request_00000001", 0, summary, progress, pending, archive, now)
			assertStudyCode(t, err, 400)
			if st.Revision != 0 || st.Archive != "" {
				t.Fatal("invalid save changed state")
			}
		})
	}
}

func TestStudyMemoryAppendPreservesSevenCompletePairs(t *testing.T) {
	s, st, access, now := studyDomainFixture()
	if _, err := s.Save(st, access, "save_request_00000001", 0, "摘要", "进度", "待答", "归档", now); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		turn := do.AIStudyTurn{RequestID: "turn_request_0000000" + string(rune('a'+i)), ConversationID: "study_chat_00000001", Question: "完整问题", Answer: "完整答案", CompletedAt: now.Add(time.Duration(i+1) * time.Minute)}
		if err := s.AppendTurn(st, access, turn); err != nil {
			t.Fatal(err)
		}
	}
	if len(st.RecentTurns) != 7 || st.Revision != 11 || st.RecentTurns[0].RequestID != "turn_request_0000000d" || st.LastSaveRequestID != "save_request_00000001" {
		t.Fatalf("unexpected bounded state: %#v", st)
	}
	turn := st.RecentTurns[6]
	turn.CompletedAt = now.Add(24 * time.Hour)
	if err := s.AppendTurn(st, access, turn); err != nil || st.Revision != 11 {
		t.Fatalf("time-only retry failed: %v", err)
	}
	turn.Answer = "不同答案"
	assertStudyCode(t, s.AppendTurn(st, access, turn), 409)
	// 手机问答不会清掉最近保存请求的幂等依据。
	if _, err := s.Save(st, access, "save_request_00000001", 0, "摘要", "进度", "待答", "归档", now); err != nil || st.Revision != 11 {
		t.Fatalf("save retry after turns: %v", err)
	}
}

func TestStudyMemoryCommandReceiptDoesNotChargeModelQuota(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 0)
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Now()
	st := &do.AIState{AdminID: 1, Day: "old", Requests: 50, RecentRequests: []time.Time{now}, Conversations: []do.AIConversation{{ID: "study_chat_00000001", OriginLinkID: "study_link_00000001", ContextMode: consts.AIContextProject}}}
	c, created, err := s.PrepareStudyMemoryCommand(st, access, "study_chat_00000001", "save_command_00000001", "长期记忆化", now)
	if err != nil || !created || len(c.Messages) != 2 || st.Requests != 50 || st.Day != "old" || len(st.RecentRequests) != 1 {
		t.Fatalf("quota-free command: %#v %v", st, err)
	}
	if _, created, err := s.PrepareStudyMemoryCommand(st, access, c.ID, "save_command_00000001", "长期记忆化", now); err != nil || created || len(c.Messages) != 2 {
		t.Fatalf("retry created duplicate command: %v", err)
	}
	if _, _, err := s.PrepareStudyMemoryCommand(st, access, c.ID, "save_command_00000002", "长期记忆化", now); err == nil {
		t.Fatal("parallel command bypassed pending turn")
	}
	if err := s.FinishTurn(st, 1, c.ID, "save_command_00000001", "训练记忆已保存到服务器。", false, nil, now); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.SavedStudySource(st, access, c.OriginLinkID); err != nil || !ok {
		t.Fatalf("saved source not recognized: %v", err)
	}
	c.SharedRecordID = "shared_record_00000001"
	if ok, err := s.SavedStudySource(st, access, c.OriginLinkID); err != nil || ok {
		t.Fatal("mixed source admitted as study source")
	}
}
