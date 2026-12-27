package service

import (
	"blog-server/domain/do"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func historyTestState() *do.AIStudyMemory {
	return &do.AIStudyMemory{AdminID: 1, ProjectID: "yia-blog", StudyID: "yia-blog:gx-police-ai-exam", OriginLinkID: "history_source_link01", Revision: 3, ArchiveSHA256: strings.Repeat("a", 64)}
}

func historyTestSelection(t *testing.T, query do.AIStudyHistoryQuery) *AIStudyHistorySelection {
	t.Helper()
	value, err := NewAIStudyMemoryDomainService().HistorySelection(historyTestState(), do.AIAccess{AdminID: 1, PrivateKnowledge: true}, query)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func historyTestFinish(t *testing.T, selection *AIStudyHistorySelection) *do.AIStudyHistoryPage {
	t.Helper()
	st := historyTestState()
	page, err := selection.Finish(&do.AIStudyHistorySource{Revision: st.Revision, StudyID: st.StudyID, ArchiveSHA256: st.ArchiveSHA256})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestStudyHistoryParsesNativeFullRecordsAndKeepsAnswerNeighbors(t *testing.T) {
	question := "第42题\n" + strings.Repeat("完整题干", 500) + "\nA.原始选项\nB.最后选项_END"
	answer := "完整批改\n" + strings.Repeat("原解释", 1500) + "ANSWER_END"
	messages := []map[string]any{{"id": "old-source", "role": "assistant", "content": "第2题，远期记录"}, {"id": "middle-source", "role": "user", "content": "历史回复"}, {"id": "question-source", "role": "assistant", "content": question}, {"id": "user-source", "role": "user", "content": "42选B"}, {"id": "answer-source", "role": "assistant", "content": answer}, {"id": "new-source", "role": "assistant", "content": "第43题"}}
	lines := []string{}
	for _, m := range messages {
		raw, _ := json.Marshal(m)
		lines = append(lines, string(raw))
	}
	archive, _ := json.Marshal(struct {
		Files map[string]string `json:"files"`
	}{map[string]string{"native.jsonl": strings.Join(lines, "\n")}})
	selection := historyTestSelection(t, do.AIStudyHistoryQuery{QuestionNumber: 42, Limit: 20})
	if err := selection.ReadArchive(string(archive), "archive-sha"); err != nil {
		t.Fatal(err)
	}
	page := historyTestFinish(t, selection)
	var foundQuestion, foundUser, foundAnswer bool
	for _, b := range page.ArchiveBlocks {
		if b.ID == "question-source" {
			foundQuestion = b.Body == question
		}
		if b.ID == "user-source" {
			foundUser = b.Body == "42选B"
		}
		if b.ID == "answer-source" {
			foundAnswer = b.Body == answer
		}
	}
	if !foundQuestion || !foundUser || !foundAnswer {
		t.Fatal("full question/options/user answer/correction were not preserved")
	}
}

func TestStudyHistoryCursorBindsQueryAndAllCommittedEvents(t *testing.T) {
	add := func(s *AIStudyHistorySelection, late bool) {
		t.Helper()
		for _, id := range []string{"history_request_0001", "history_request_0002", "history_request_0003"} {
			turn := do.AIStudyTurn{RequestID: id, ConversationID: "history_conversation01", Question: "完整问题", Answer: "完整回答", CompletedAt: time.Now()}
			if err := s.AddTurn(turn, "event"); err != nil {
				t.Fatal(err)
			}
			if err := s.AddTurn(turn, "event"); err != nil {
				t.Fatal(err)
			}
		}
		if late {
			if err := s.AddTurn(do.AIStudyTurn{RequestID: "history_late_req0001", Question: "晚到原文", Answer: "不覆盖进度"}, "event"); err != nil {
				t.Fatal(err)
			}
		}
	}
	first := historyTestSelection(t, do.AIStudyHistoryQuery{Limit: 2})
	add(first, false)
	page := historyTestFinish(t, first)
	if len(page.Turns) != 2 || !page.HasMore || page.NextCursor == "" {
		t.Fatal("first page lost records or cursor")
	}
	second := historyTestSelection(t, do.AIStudyHistoryQuery{Limit: 2, Cursor: page.NextCursor})
	add(second, false)
	last := historyTestFinish(t, second)
	if len(last.Turns) != 1 || last.HasMore {
		t.Fatal("pagination repeated or skipped a record")
	}
	changed := historyTestSelection(t, do.AIStudyHistoryQuery{Limit: 2, Cursor: page.NextCursor})
	add(changed, true)
	st := historyTestState()
	if _, err := changed.Finish(&do.AIStudyHistorySource{Revision: st.Revision, StudyID: st.StudyID, ArchiveSHA256: st.ArchiveSHA256}); err == nil {
		t.Fatal("late event reused stale cursor")
	}
	if _, err := NewAIStudyMemoryDomainService().HistorySelection(st, do.AIAccess{AdminID: 1, PrivateKnowledge: true}, do.AIStudyHistoryQuery{Limit: 2, Cursor: page.NextCursor, Query: "different"}); err == nil {
		t.Fatal("changed query accepted cursor")
	}
}

func TestStudyHistoryRejectsForeignOwnerAndReportsWholeOversizedBlock(t *testing.T) {
	if _, err := NewAIStudyMemoryDomainService().HistorySelection(historyTestState(), do.AIAccess{AdminID: 2, PrivateKnowledge: true}, do.AIStudyHistoryQuery{}); err == nil {
		t.Fatal("foreign owner read private history")
	}
	s := historyTestSelection(t, do.AIStudyHistoryQuery{Limit: 2})
	if err := s.AddBlock(do.AIStudyArchiveBlock{ID: "large", Source: "opaque", Body: strings.Repeat("原", AIStudyHistoryMaxPageBytes)}); err != nil {
		t.Fatal(err)
	}
	page := historyTestFinish(t, s)
	if page.Complete || len(page.Unloaded) != 1 || len(page.ArchiveBlocks) != 0 || page.HasMore {
		t.Fatal("oversized original was clipped, hidden or looped")
	}
}

func TestStudyHistoryMarkdownAndKeywordKeepExactFullSection(t *testing.T) {
	raw := "# 原始档案\n说明\n## 第42题\nA.完整选项\nB.最后选项\n用户：B\n批改：完整_END\n## 第43题\n下一题\n"
	s := historyTestSelection(t, do.AIStudyHistoryQuery{Query: "完整_END", Limit: 6})
	if err := s.ReadArchive(raw, "native.md"); err != nil {
		t.Fatal(err)
	}
	page := historyTestFinish(t, s)
	if len(page.ArchiveBlocks) != 1 || page.ArchiveBlocks[0].Body != "## 第42题\nA.完整选项\nB.最后选项\n用户：B\n批改：完整_END\n" {
		t.Fatal("markdown original section was changed")
	}
	numbers := StudyQuestionNumbers("2026-12-27，得分90；第42题；43题；\n44.完整题")
	if len(numbers) != 3 {
		t.Fatal("dates or scores were treated as question numbers")
	}
}
