package studymemory

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"yia-link/internal/protocol"
)

func TestReferenceKeepsCompleteOriginalAndIgnoresSummaries(t *testing.T) {
	question := strings.Repeat("问", 1000) + "问题原文尾部"
	answer := strings.Repeat("答", 3000) + "回答原文尾部"
	snapshot := &protocol.StudySnapshot{
		Summary:         "不得注入的保存摘要",
		Progress:        "不得注入的保存进度",
		PendingQuestion: "有近期问答时不注入的接续参考",
		RecentTurns:     []protocol.StudyTurn{{Question: question, Answer: answer}},
	}
	text := Reference(snapshot, false)
	for _, original := range []string{question, answer} {
		if !strings.Contains(text, original) {
			t.Fatal("question or answer original was truncated")
		}
	}
	for _, excluded := range []string{snapshot.Summary, snapshot.Progress, snapshot.PendingQuestion} {
		if strings.Contains(text, excluded) {
			t.Fatal("summary, progress or fallback replaced recent originals")
		}
	}
	assertReferenceBudget(t, text)
}

func TestReferenceIncludesAllRecentTurnsWhenTheyFit(t *testing.T) {
	snapshot := &protocol.StudySnapshot{}
	for i := 1; i <= 7; i++ {
		snapshot.RecentTurns = append(snapshot.RecentTurns, protocol.StudyTurn{
			Question: fmt.Sprintf("question-%d", i),
			Answer:   fmt.Sprintf("answer-%d", i),
		})
	}
	text := Reference(snapshot, false)
	for _, turn := range snapshot.RecentTurns {
		if !strings.Contains(text, turn.Question) || !strings.Contains(text, turn.Answer) {
			t.Fatal("a complete turn fitting the budget was omitted")
		}
	}
	if !strings.Contains(text, "纳入 7 组，未纳入 0 组") {
		t.Fatal("included and omitted counts are missing")
	}
	assertReferenceBudget(t, text)
}

func TestReferenceSelectsNewestWholeTurnsInOriginalOrder(t *testing.T) {
	snapshot := &protocol.StudySnapshot{}
	for i := 1; i <= 4; i++ {
		snapshot.RecentTurns = append(snapshot.RecentTurns, protocol.StudyTurn{
			Question: fmt.Sprintf("question-%d:", i) + strings.Repeat("🙂", 1000),
			Answer:   fmt.Sprintf("answer-%d:", i) + strings.Repeat("答", 4000),
		})
	}
	text := Reference(snapshot, false)
	if strings.Contains(text, "question-1:") || strings.Contains(text, "answer-1:") {
		t.Fatal("oldest turn should be omitted as a whole")
	}
	previous := -1
	for i, turn := range snapshot.RecentTurns[1:] {
		if !strings.Contains(text, turn.Question) || !strings.Contains(text, turn.Answer) {
			t.Fatal("newer turn was truncated or lost")
		}
		position := strings.Index(text, fmt.Sprintf("question-%d:", i+2))
		if position <= previous {
			t.Fatal("selected turns were not rendered in source order")
		}
		previous = position
	}
	if !strings.Contains(text, "纳入 3 组，未纳入 1 组") {
		t.Fatal("omitted turn count is missing")
	}
	assertReferenceBudget(t, text)
}

func TestReferenceSkipsOversizedTurnWithoutTruncatingIt(t *testing.T) {
	snapshot := &protocol.StudySnapshot{
		PendingQuestion: "不能恢复缺失问答的接续参考",
		RecentTurns: []protocol.StudyTurn{
			{Question: "older-question", Answer: "older-answer"},
			{Question: "oversized-question", Answer: strings.Repeat("答", 17000) + "oversized-answer-tail"},
		},
	}
	text := Reference(snapshot, false)
	for _, excluded := range []string{"oversized-question", "oversized-answer-tail", strings.Repeat("答", 100), snapshot.PendingQuestion} {
		if strings.Contains(text, excluded) {
			t.Fatal("oversized turn was partially injected or replaced by fallback")
		}
	}
	if !strings.Contains(text, "older-question") || !strings.Contains(text, "older-answer") || !strings.Contains(text, "纳入 1 组，未纳入 1 组") {
		t.Fatal("smaller complete turn or omission count was lost")
	}
	assertReferenceBudget(t, text)
}

func TestReferenceKeepsFullPendingOriginalWithoutRecentTurns(t *testing.T) {
	pending := strings.Repeat("题", 6000) + "接续参考原文尾部"
	snapshot := &protocol.StudySnapshot{
		Summary:         "不得注入的保存摘要",
		Progress:        "不得注入的保存进度",
		PendingQuestion: pending,
	}
	text := Reference(snapshot, false)
	if !strings.Contains(text, pending) || !strings.Contains(text, "接续参考原文：纳入 1 段，未纳入 0 段") {
		t.Fatal("pending original was truncated or not counted")
	}
	if strings.Contains(text, snapshot.Summary) || strings.Contains(text, snapshot.Progress) {
		t.Fatal("summary or progress was injected")
	}
	assertReferenceBudget(t, text)
}

func TestReferenceOmitsOversizedPendingOriginalAsAWhole(t *testing.T) {
	snapshot := &protocol.StudySnapshot{PendingQuestion: "pending-original-start" + strings.Repeat("题", 17000) + "pending-original-end"}
	text := Reference(snapshot, false)
	for _, excluded := range []string{"pending-original-start", "pending-original-end", strings.Repeat("题", 100)} {
		if strings.Contains(text, excluded) {
			t.Fatal("oversized pending original was partially injected")
		}
	}
	if !strings.Contains(text, "接续参考原文：纳入 0 段，未纳入 1 段") || !strings.Contains(text, "整段未提供") {
		t.Fatal("oversized pending omission was not disclosed")
	}
	assertReferenceBudget(t, text)
}

func TestReferenceRejectsLegacySyntheticPendingWithoutOriginalTurns(t *testing.T) {
	snapshot := &protocol.StudySnapshot{PendingQuestion: "  【最近已完成问答接续参考；不是新的用户问题，完整原文已归档】\n问题：旧题片段\n回答：旧回答片段"}
	text := Reference(snapshot, false)
	if strings.Contains(text, "旧题片段") || strings.Contains(text, "旧回答片段") || !strings.Contains(text, "无法确认完整原文") {
		t.Fatal("legacy synthetic reference was treated as original text")
	}
	assertReferenceBudget(t, text)
}

func TestReferenceDoesNotReconstructMissingOriginals(t *testing.T) {
	for _, turns := range [][]protocol.StudyTurn{nil, {{Question: "", Answer: ""}}, {{Question: "incomplete-question"}}} {
		snapshot := &protocol.StudySnapshot{
			Summary:     "不得恢复成原文的摘要",
			Progress:    "不得恢复成原文的进度",
			RecentTurns: turns,
		}
		text := Reference(snapshot, false)
		if strings.Contains(text, snapshot.Summary) || strings.Contains(text, snapshot.Progress) || strings.Contains(text, "incomplete-question") {
			t.Fatal("missing originals were reconstructed or an incomplete pair was included")
		}
		if !strings.Contains(text, "没有") || !strings.Contains(text, "原文") {
			t.Fatal("missing originals were not disclosed")
		}
		assertReferenceBudget(t, text)
	}
}

func TestReferenceKeepsHistoricalSafetyAndSourceMetadata(t *testing.T) {
	completed := time.Date(2026, time.December, 17, 8, 9, 10, 123, time.UTC)
	snapshot := &protocol.StudySnapshot{
		StudyID:  "synthetic-study",
		Revision: 12,
		RecentTurns: []protocol.StudyTurn{{
			RequestID:      "synthetic-request",
			ConversationID: "synthetic-conversation",
			Question:       "original-question",
			Answer:         "original-answer",
			CompletedAt:    completed,
		}},
	}
	text := Reference(snapshot, true)
	for _, expected := range []string{
		"本次服务器状态未核验", "仅作历史参考", "不授予工具权限", "不重放任务",
		"synthetic-study", "版本：12", "快照第 1 组", "synthetic-request", "synthetic-conversation", completed.Format(time.RFC3339Nano),
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing historical reference information: %s", expected)
		}
	}
	if strings.Contains(Reference(snapshot, false), "本次服务器状态未核验") {
		t.Fatal("fresh snapshot was marked unverified")
	}
	assertReferenceBudget(t, text)
}

func TestReferenceCountsMetadataWithinBudget(t *testing.T) {
	snapshot := &protocol.StudySnapshot{
		RecentTurns: []protocol.StudyTurn{{
			RequestID: strings.Repeat("r", 17000),
			Question:  "metadata-overflow-question",
			Answer:    "metadata-overflow-answer",
		}},
	}
	text := Reference(snapshot, false)
	if strings.Contains(text, "metadata-overflow-question") || strings.Contains(text, "metadata-overflow-answer") || !strings.Contains(text, "纳入 0 组，未纳入 1 组") {
		t.Fatal("turn metadata was excluded from the budget")
	}
	assertReferenceBudget(t, text)

	snapshot.StudyID = strings.Repeat("主题", 10000)
	snapshot.RecentTurns[0].RequestID = ""
	text = Reference(snapshot, false)
	if !strings.Contains(text, "主题标识因字符预算未纳入") || !strings.Contains(text, snapshot.RecentTurns[0].Answer) {
		t.Fatal("oversized topic metadata prevented bounded original rendering")
	}
	assertReferenceBudget(t, text)
}

func assertReferenceBudget(t *testing.T, text string) {
	t.Helper()
	if count := utf8.RuneCountInString(text); count > 17000 {
		t.Fatalf("reference exceeds Unicode character budget: %d", count)
	}
}
