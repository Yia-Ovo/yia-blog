package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"testing"
	"time"
)

func TestAIStudyLegacySnapshotBindsVerifiedProjectWithoutReplacingHistory(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	ctx := context.Background()
	cmd := AISendCommand{AdminID: 1, OriginLinkID: links[0], ConversationID: "legacy_study_chat001", RequestID: "legacy_study_req0001", Content: "旧云端已完成训练历史", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, cmd)
	if err := app.states.Update(ctx, 1, func(st *do.AIState) error { st.Conversations[0].OriginLinkProjectID = ""; return nil }); err != nil {
		t.Fatal(err)
	}
	cmd.StudyID, cmd.RequestID, cmd.Content = "gx-police-ai-exam", "legacy_study_req0002", "核验来源后继续训练"
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal("legacy owned source did not upgrade:", err)
	}
	waitMessageActionGeneration(t, app, cmd)
	c, err := app.Conversation(ctx, 1, cmd.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	if c.StudyID != "yia-blog:gx-police-ai-exam" || len(c.Messages) != 4 || c.Messages[0].Content != "旧云端已完成训练历史" || p.calls.Load() != 2 {
		t.Fatalf("legacy binding replaced history or reran model: %+v", c)
	}
	if err := app.states.Update(ctx, 1, func(st *do.AIState) error {
		if st.Conversations[0].OriginLinkProjectID != "yia-blog" {
			t.Fatal("verified project identity was not persisted")
		}
		return errStudyReadOnly
	}); err != errStudyReadOnly {
		t.Fatal(err)
	}
}

func TestAIStudyDeletedSourceSnapshotAllowsAdminContinuationButRejectsDevice(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	token := studyDeviceToken(t, app)
	ctx := context.Background()
	cmd := AISendCommand{AdminID: 1, StudyID: "gx-police-ai-exam", OriginLinkID: links[0], ConversationID: "deleted_study_chat01", RequestID: "deleted_study_req001", Content: "原来源最后一轮训练", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, cmd)
	access, err := app.access(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.projectLinks.Update(ctx, 1, func(st *do.ProjectLinkState) error {
		return app.projectLinkDomain.DeleteLinkByAdmin(st, access, links[0], time.Now())
	}); err != nil {
		t.Fatal(err)
	}
	before, err := app.Study(ctx, 1, links[0])
	if err != nil {
		t.Fatal("saved admin snapshot depended on deleted source:", err)
	}
	if _, err := app.DeviceStudy(ctx, token, links[0]); err == nil {
		t.Fatal("device used a cloud snapshot instead of real link authorization")
	}
	if _, err := app.DeviceSaveStudy(ctx, token, AIStudySaveCommand{OriginLinkID: links[0], StudyID: before.StudyID, RequestID: "deleted_study_save01", ExpectedRevision: before.Revision, Archive: "不得写入的原档"}); err == nil {
		t.Fatal("device saved through deleted source")
	}
	if _, err := app.DeviceStudyTurn(ctx, token, AIStudyTurnCommand{ExpectedRevision: before.Revision, OriginLinkID: links[0], StudyID: before.StudyID, RequestID: "deleted_device_req01", ConversationID: "native-deleted-session", Question: "设备旧问题", Answer: "设备旧回答"}); err == nil {
		t.Fatal("device appended through deleted source")
	}
	if fresh, err := app.DeviceStudy(ctx, token, links[1]); err != nil || fresh.Revision != before.Revision {
		t.Fatalf("fresh real source did not read same study: %+v %v", fresh, err)
	}
	cmd.StudyID, cmd.OriginLinkID, cmd.RequestID, cmd.Content = "", "", "deleted_study_req002", "原Link清理后仍用最新共同记忆继续"
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal("saved cloud binding could not continue:", err)
	}
	waitMessageActionGeneration(t, app, cmd)
	after, err := app.Study(ctx, 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision+1 || len(after.RecentTurns) != 2 || p.calls.Load() != 2 {
		t.Fatal("continued study lost history or executed model more than once")
	}
}
