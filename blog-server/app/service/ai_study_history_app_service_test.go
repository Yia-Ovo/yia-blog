package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestAIStudyHistoryRetrievesOldNativeQuestionForActualModelContext(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	question := "第42题\n" + strings.Repeat("完整题干", 500) + "\nA.完整第一选项\nB.最后选项_OLD_QUESTION_END"
	answer := "你的答案B，批改如下\n" + strings.Repeat("原始批改", 1000) + "OLD_ANSWER_END"
	rows := []map[string]string{{"id": "old_question_msg", "role": "assistant", "content": question}, {"id": "old_user_msg", "role": "user", "content": "42选B"}, {"id": "old_answer_msg", "role": "assistant", "content": answer}}
	lines := []string{}
	for _, r := range rows {
		raw, _ := json.Marshal(r)
		lines = append(lines, string(raw))
	}
	archive, _ := json.Marshal(struct {
		Files map[string]string `json:"files"`
	}{map[string]string{"native.jsonl": strings.Join(lines, "\n")}})
	ctx := context.Background()
	if _, err := app.SaveStudy(ctx, 1, AIStudySaveCommand{OriginLinkID: links[0], RequestID: "study_history_seed01", Archive: string(archive), Summary: "SUMMARY_MUST_NOT_REPLACE_ORIGINAL", PendingQuestion: "第165题\n当前完整待答"}); err != nil {
		t.Fatal(err)
	}
	page, err := app.StudyHistory(ctx, 1, AIStudyHistoryCommand{OriginLinkID: links[0], Query: do.AIStudyHistoryQuery{QuestionNumber: 42, Limit: 20}})
	if err != nil || len(page.ArchiveBlocks) != 3 {
		t.Fatalf("native original not queryable: %v", err)
	}
	if _, err := app.StudyHistory(ctx, 2, AIStudyHistoryCommand{OriginLinkID: links[0], Query: do.AIStudyHistoryQuery{QuestionNumber: 42}}); err == nil {
		t.Fatal("other admin queried private original")
	}
	cmd := AISendCommand{AdminID: 1, StudyID: "gx-police-ai-exam", OriginLinkID: links[0], ConversationID: "history_actual_chat01", RequestID: "history_model_req001", Content: "请回顾第42题，核对原选项和批改", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, cmd)
	prompt := <-p.inputs
	if !strings.Contains(prompt, question) || !strings.Contains(prompt, answer) || !strings.Contains(prompt, "42选B") || strings.Contains(prompt, "SUMMARY_MUST_NOT_REPLACE_ORIGINAL") {
		t.Fatal("actual model did not receive full queried native original")
	}
}

func TestAIStudyHistoryRejectsInvalidDeviceCredentialWithoutReadingArchive(t *testing.T) {
	app, _, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	if _, err := app.DeviceStudyHistory(context.Background(), "invalid", AIStudyHistoryCommand{OriginLinkID: links[0]}); err == nil {
		t.Fatal("unpaired device read private original")
	}
}
