package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func originalText(size int, body, tail string) string {
	return strings.Repeat(body, size-utf8.RuneCountInString(tail)) + tail
}
func originalMemory(turns ...do.AIStudyTurn) *do.AIStudyMemory {
	return &do.AIStudyMemory{AdminID: 1, StudyID: "project:original-study", ProjectID: "project", OriginLinkID: "original_source_link01", Revision: 4, Summary: "SUMMARY_MUST_NOT_ENTER_PROMPT", Progress: "PROGRESS_MUST_NOT_ENTER_PROMPT", RecentTurns: turns}
}
func originalTurn(id, question, answer string, second int) do.AIStudyTurn {
	return do.AIStudyTurn{RequestID: id, ConversationID: "original_conversation01", Question: question, Answer: answer, CompletedAt: time.Date(2026, 12, 27, 1, 0, second, 0, time.UTC)}
}

func TestAIStudyOriginalContextKeepsFullQuestionOptionsAndAnswerTail(t *testing.T) {
	question := originalText(4000, "题", "\nA.原始第一选项\nB.原始第二选项\nC.原始第三选项\nD.题干末尾的最后选项")
	answer := originalText(12000, "答", "原回答最后一段必须保留_END")
	st := originalMemory(originalTurn("original_full_request01", question, answer, 1))
	st.PendingQuestion = "SYNTHETIC_PENDING_MUST_NOT_REPLACE_ORIGINAL"
	text := aiStudyContext(st)
	if !strings.Contains(text, question) || !strings.Contains(text, answer) || utf8.RuneCountInString(text) > aiStudyOriginalContextMaxRunes {
		t.Fatal("complete maximum-size question/answer was shortened or rejected")
	}
	for _, forbidden := range []string{st.Summary, st.Progress, st.PendingQuestion, "提示摘录"} {
		if strings.Contains(text, forbidden) {
			t.Fatal("nonoriginal summary/checkpoint entered prompt:", forbidden)
		}
	}
}

func TestAIStudyOriginalContextDropsWholeOlderGroupAndReportsRange(t *testing.T) {
	old := originalTurn("original_old_request01", originalText(4000, "旧", "OLD_QUESTION_END"), originalText(12000, "旧", "OLD_ANSWER_END"), 1)
	latest := originalTurn("original_new_request01", originalText(4000, "新", "NEW_QUESTION_END"), originalText(12000, "新", "NEW_ANSWER_END"), 2)
	text := aiStudyContext(originalMemory(old, latest))
	if strings.Contains(text, "OLD_QUESTION_END") || strings.Contains(text, "OLD_ANSWER_END") || !strings.Contains(text, latest.Question) || !strings.Contains(text, latest.Answer) {
		t.Fatal("budget mixed partial older and newer groups")
	}
	if !strings.Contains(text, "已装载1组，未装载1组") || !strings.Contains(text, "可用第2至2组") {
		t.Fatal("loaded and missing original range was not reported")
	}
}

func TestAIStudyOriginalContextKeepsOriginalOrderAndWholePending(t *testing.T) {
	text := aiStudyContext(originalMemory(originalTurn("original_order_req01", "FIRST_QUESTION", "FIRST_ANSWER", 1), originalTurn("original_order_req02", "SECOND_QUESTION", "SECOND_ANSWER", 2)))
	if strings.Index(text, "FIRST_QUESTION") >= strings.Index(text, "SECOND_QUESTION") {
		t.Fatal("original conversation order changed")
	}
	st := originalMemory()
	st.PendingQuestion = "\n完整待答文件开头\n" + originalText(11900, "问", "\nA.完整选项\nB.最后一个完整选项_PENDING_END\n")
	text = aiStudyContext(st)
	if !strings.Contains(text, st.PendingQuestion) || strings.Contains(text, st.Summary) || strings.Contains(text, st.Progress) {
		t.Fatal("pending file was shortened or replaced with summary")
	}
	st.PendingQuestion = ""
	if text = aiStudyContext(st); !strings.Contains(text, "没有问答原文或待答原文") || strings.Contains(text, st.Summary) {
		t.Fatal("missing original fell back to a summary")
	}
	st.PendingQuestion = "【最近已完成问答接续参考；完整原文已归档】SYNTHETIC_CHECKPOINT"
	if text = aiStudyContext(st); strings.Contains(text, "SYNTHETIC_CHECKPOINT") || !strings.Contains(text, "不是完整问答原文") {
		t.Fatal("synthetic pending was treated as original")
	}
}

func TestAIStudyOriginalContextMergesUnsyncedAIStateAndPrefersStoredOriginal(t *testing.T) {
	stamp := time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC)
	answer := originalText(6000, "答", "UNSYNCED_ORIGINAL_ANSWER_END")
	c := do.AIConversation{ID: "unsynced_original_chat01", Messages: []do.AIMessage{
		{RequestID: "unsynced_original_req01", Role: consts.AIRoleUser, Status: consts.AIStatusCompleted, Content: "UNSYNCED_ORIGINAL_QUESTION", CreateAt: stamp},
		{RequestID: "unsynced_original_req01", Role: consts.AIRoleAssistant, Status: consts.AIStatusCompleted, Content: answer, CreateAt: stamp},
		{RequestID: "duplicate_original_req01", Role: consts.AIRoleUser, Status: consts.AIStatusCompleted, Content: "DUPLICATE_QUESTION", CreateAt: stamp},
		{RequestID: "duplicate_original_req01", Role: consts.AIRoleAssistant, Status: consts.AIStatusCompleted, Content: "OLD_DUPLICATE_COPY", CreateAt: stamp},
		{RequestID: "current_original_req01", Role: consts.AIRoleUser, Status: consts.AIStatusCompleted, Content: "CURRENT_REQUEST_NOT_HISTORY", CreateAt: stamp},
		{RequestID: "current_original_req01", Role: consts.AIRoleAssistant, Status: consts.AIStatusCompleted, Content: "CURRENT_ANSWER_NOT_HISTORY", CreateAt: stamp},
	}}
	stored := originalMemory(originalTurn("duplicate_original_req01", "DUPLICATE_QUESTION", "STORED_AUTHORITATIVE_ANSWER", 1))
	text, err := (&AIAppService{}).studyOriginalContext(context.Background(), do.AIAccess{AdminID: 1, PrivateKnowledge: true}, stored, c, "current_original_req01")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, answer) || !strings.Contains(text, "STORED_AUTHORITATIVE_ANSWER") || strings.Contains(text, "OLD_DUPLICATE_COPY") || strings.Contains(text, "CURRENT_REQUEST_NOT_HISTORY") || strings.Count(text, "DUPLICATE_QUESTION") != 1 {
		t.Fatal("merged original was lost, duplicated, or replaced")
	}
	if len(stored.RecentTurns) != 1 || c.Messages[1].Content != answer {
		t.Fatal("prompt merge mutated persistent source")
	}
}

func TestAIStudyOriginalContextReReadsOldSeedWithoutRewritingSnapshot(t *testing.T) {
	app, _, _, links := newStudyTestApp(t)
	ctx := context.Background()
	stamp := time.Now().UTC()
	question := originalText(4000, "题", "OLD_SEED_QUESTION_OPTIONS_END")
	answer := originalText(12000, "答", "OLD_SEED_FULL_ANSWER_END")
	id := "original_native_req01"
	if err := app.projectLinks.Update(ctx, 1, func(st *do.ProjectLinkState) error {
		st.Inputs = []do.ProjectLinkInput{{LinkID: links[0], AdminID: 1, RequestID: id, Sequence: 1, Content: question, Answer: answer, Status: consts.AIProjectLinkInputCompleted, CreatedAt: stamp, UpdatedAt: stamp}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	oldQuestion, oldAnswer := "旧题片段…（已截取，原记录仍保留）", "旧答片段…（已截取，原记录仍保留）"
	c := do.AIConversation{ID: "old_seed_original_chat01", ContextMode: consts.AIContextProject, OriginLinkID: links[0], OriginLinkProjectID: "yia-blog", Messages: []do.AIMessage{{ID: "link-" + id + "-u", Role: consts.AIRoleUser, Status: consts.AIStatusCompleted, Content: oldQuestion, CreateAt: stamp}, {ID: "link-" + id + "-a", Role: consts.AIRoleAssistant, Status: consts.AIStatusCompleted, Content: oldAnswer, CreateAt: stamp}}}
	stored := originalMemory()
	stored.ProjectID, stored.StudyID, stored.OriginLinkID = "yia-blog", "yia-blog:gx-police-ai-exam", links[0]
	access, err := app.access(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	text, err := app.studyOriginalContext(ctx, access, stored, c, "current_seed_request01")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, question) || !strings.Contains(text, answer) || strings.Contains(text, oldQuestion) || c.Messages[0].Content != oldQuestion {
		t.Fatal("old seed was not recovered from owned originals or snapshot was overwritten")
	}
	if err := app.projectLinks.Update(ctx, 1, func(st *do.ProjectLinkState) error { st.Links = nil; return nil }); err != nil {
		t.Fatal(err)
	}
	text, err = app.studyOriginalContext(ctx, access, stored, c, "current_seed_request02")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, answer) || strings.Contains(text, oldAnswer) || !strings.Contains(text, "未能补全的1组未装载") {
		t.Fatal("deleted original source was invented or clipped seed was presented as complete")
	}
}

type originalPromptProvider struct {
	answer string
	inputs chan string
	calls  int
}

func (p *originalPromptProvider) Reply(_ context.Context, _ string, messages []do.AIModelMessage) (string, error) {
	p.calls++
	var b strings.Builder
	for _, m := range messages {
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}
	p.inputs <- b.String()
	return p.answer, nil
}

func TestAIStudyAutomaticOriginalSaveNeedsNoManualSummaryAndPromptKeepsTail(t *testing.T) {
	app, _, directory, links := newStudyTestApp(t)
	ctx := context.Background()
	question := originalText(4000, "题", "\nA.原始选项\nB.最后选项_AUTOMATIC_QUESTION_END")
	answer := originalText(12000, "答", "AUTOMATIC_FULL_ANSWER_END")
	p := &originalPromptProvider{answer: answer, inputs: make(chan string, 4)}
	app.ConfigureSol(p, AISolModelName)
	if err := app.SetMemory(ctx, 1, "MANUAL_BACKGROUND_NOT_ORIGINAL", consts.AIContextProject); err != nil {
		t.Fatal(err)
	}
	cmd := AISendCommand{AdminID: 1, StudyID: "gx-police-ai-exam", OriginLinkID: links[0], ConversationID: "automatic_original_chat1", RequestID: "automatic_original_req1", Content: question, ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, cmd)
	<-p.inputs
	cmd.RequestID, cmd.Content = "automatic_original_req2", "继续下一题，保留完整原题和原答"
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, cmd)
	prompt := <-p.inputs
	if !strings.Contains(prompt, question) || !strings.Contains(prompt, answer) || strings.Count(prompt, question) != 1 || strings.Contains(prompt, "MANUAL_BACKGROUND_NOT_ORIGINAL") || strings.Contains(prompt, "长期记忆（由当前用户维护）") {
		t.Fatal("actual model prompt lost original tails or used truncated/summary copies")
	}
	cmd.RequestID, cmd.Content = "automatic_original_save1", "长期记忆化"
	result, err := app.Send(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	assertStudyReplyPrefix(t, result, cmd.RequestID, "已把当前云端")
	st, err := app.Study(ctx, 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	var messages []do.AIMessage
	if err := filepath.WalkDir(directory, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || entry.Name() != st.ArchiveSHA256+".txt" {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var saved struct {
			Messages []do.AIMessage `json:"messages"`
		}
		if err := json.Unmarshal(raw, &saved); err != nil {
			return err
		}
		messages = saved.Messages
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(messages) < 2 || messages[0].Content != question || messages[1].Content != answer || p.calls != 2 {
		t.Fatal("automatic save required manual fields, shortened originals, or invoked an extra model")
	}
}
