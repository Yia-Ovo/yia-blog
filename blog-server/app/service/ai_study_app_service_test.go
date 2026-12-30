package service

import (
	appresult "blog-server/app/result"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func assertStudyReplyPrefix(t *testing.T, c *appresult.AIConversation, requestID, prefix string) {
	t.Helper()
	for _, m := range c.Messages {
		if m.ID == requestID+"-a" {
			if m.Status != consts.AIStatusCompleted || !strings.HasPrefix(m.Content, prefix) {
				t.Fatalf("unexpected study reply: %+v", m)
			}
			return
		}
	}
	t.Fatal("study reply missing")
}

type studyProvider struct {
	calls  atomic.Int32
	inputs chan string
}

func (p *studyProvider) Reply(_ context.Context, _ string, messages []do.AIModelMessage) (string, error) {
	p.calls.Add(1)
	var b strings.Builder
	for _, m := range messages {
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}
	p.inputs <- b.String()
	return "依据本轮已完成问答继续训练。", nil
}

func newStudyTestApp(t *testing.T) (*AIAppService, *studyProvider, string, []string) {
	t.Helper()
	domain := domainservice.NewAIDomainService(appAITestAdminDomain(&aiGeneralAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1, 2}, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	p := &studyProvider{inputs: make(chan string, 32)}
	app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), aiTestKnowledge{}, p, true, "main", 50)
	app.ConfigureSol(p, AISolModelName)
	directory := t.TempDir()
	app.ConfigureStudyMemory(infrarepo.NewAIStudyMemoryFileRepo(directory), domainservice.NewAIStudyMemoryDomainService())
	links := infrarepo.NewAIProjectLinkFileRepo(t.TempDir())
	app.ConfigureProjectLinks(links, domainservice.NewAIProjectLinkDomainService(domain))
	ids := []string{"study_source_link_0001", "study_source_link_0002"}
	err := links.Update(context.Background(), 1, func(st *do.ProjectLinkState) error {
		for _, id := range ids {
			st.Links = append(st.Links, do.ProjectLink{LinkID: id, AdminID: 1, ProjectID: "yia-blog", WorkspaceID: "study_workspace_0001", WorkspaceLabel: "公考", Engine: consts.AIProjectLinkEngineCC, NativeSessionID: "study_native_session01", UpdatedAt: time.Now()})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return app, p, directory, ids
}

func seedStudy(t *testing.T, app *AIAppService, link string) *do.AIStudyMemory {
	t.Helper()
	st, err := app.SaveStudy(context.Background(), 1, AIStudySaveCommand{OriginLinkID: link, RequestID: "study_initial_save_01", Archive: "完整原档第一份", Summary: "公考持续学习", Progress: "用户确认：已练逻辑", PendingQuestion: "待答：下一道逻辑题"})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestAIStudySharedAcrossLinksAndModels(t *testing.T) {
	app, sol, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	neon := &studyProvider{inputs: make(chan string, 8)}
	app.ConfigureGemini(neon, "neon-test")
	ctx := context.Background()
	first := AISendCommand{StudyID: "gx-police-ai-exam", AdminID: 1, OriginLinkID: links[0], ConversationID: "study_sol_conversation01", RequestID: "study_sol_request_0001", Content: "先继续逻辑训练", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(ctx, first); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, first)
	if input := <-sol.inputs; !strings.Contains(input, "待答：下一道逻辑题") || strings.Contains(input, "公考持续学习") {
		t.Fatal("latest study checkpoint missing:", input)
	}
	second := first
	second.OriginLinkID, second.ConversationID, second.RequestID, second.ModelKey, second.Content = links[1], "study_neon_conversation1", "study_neon_request_0001", consts.AIModelGemini, "换端继续第二题"
	if _, err := app.Send(ctx, second); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, second)
	if input := <-neon.inputs; !strings.Contains(input, first.Content) || !strings.Contains(input, "依据本轮已完成问答") {
		t.Fatal("new link/model copied stale context:", input)
	}
	left, err := app.Study(ctx, 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	right, err := app.Study(ctx, 1, links[1], left.StudyID)
	if err != nil {
		t.Fatal(err)
	}
	if left.StudyID != "yia-blog:gx-police-ai-exam" || left.StudyID != right.StudyID || left.Revision != right.Revision || len(left.RecentTurns) != 2 || right.OriginLinkID != links[1] {
		t.Fatalf("study identity or latest snapshot mismatch: %+v %+v", left, right)
	}
	if _, err := app.Send(ctx, second); err != nil {
		t.Fatal(err)
	}
	again, err := app.Study(ctx, 1, links[1])
	if err != nil {
		t.Fatal(err)
	}
	if neon.calls.Load() != 1 || sol.calls.Load() != 1 || again.Revision != left.Revision {
		t.Fatal("replayed completed turn changed study or called model")
	}
	second.RequestID, second.ModelKey, second.Content = "study_model_switch_0001", consts.AIModelSol, "同聊天切回Sol继续"
	second.OriginLinkID, second.StudyID = "", ""
	if _, err := app.Send(ctx, second); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, second)
	if sol.calls.Load() != 2 {
		t.Fatal("same study conversation could not switch model")
	}
}

func TestAIStudyCommandSavesActualServerHistoryWithoutModelOrQuota(t *testing.T) {
	app, p, directory, links := newStudyTestApp(t)
	ctx := context.Background()
	cmd := AISendCommand{StudyID: "gx-police-ai-exam", AdminID: 1, OriginLinkID: links[0], ConversationID: "study_command_chat_0001", RequestID: "study_training_req_0001", Content: "实际完成训练问题", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, cmd)
	before, err := app.Study(ctx, 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd.RequestID, cmd.Content = "study_memory_command_01", " 长期记忆化 "
	result, err := app.Send(ctx, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if p.calls.Load() != 1 {
		t.Fatal("memory command reached model")
	}
	assertStudyReplyPrefix(t, result, cmd.RequestID, "已把当前云端")
	after, err := app.Study(ctx, 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision+1 || len(after.RecentTurns) != 1 {
		t.Fatalf("command changed real turn history: %+v", after)
	}
	var archive string
	err = filepath.WalkDir(directory, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && entry.Name() == after.ArchiveSHA256+".txt" {
			raw, e := os.ReadFile(path)
			archive = string(raw)
			return e
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(archive, "实际完成训练问题") || !strings.Contains(archive, "依据本轮已完成问答继续训练。") || strings.Contains(archive, cmd.RequestID) {
		t.Fatal("archive omitted original history or included current memory command:", archive)
	}
	if _, err := app.Send(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	again, err := app.Study(ctx, 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	if again.Revision != after.Revision || p.calls.Load() != 1 {
		t.Fatal("memory replay changed committed revision")
	}
	if err := app.states.Update(ctx, 1, func(st *do.AIState) error {
		if st.Requests != 1 {
			t.Fatalf("deterministic command charged quota: %d", st.Requests)
		}
		return errStudyReadOnly
	}); !errors.Is(err, errStudyReadOnly) {
		t.Fatal(err)
	}
}

type studyFaultRepo struct {
	repo.AIStudyMemoryRepo
	fail atomic.Bool
}

func (r *studyFaultRepo) Update(ctx context.Context, id uint64, key string, change func(*do.AIStudyMemory) error) error {
	return r.AIStudyMemoryRepo.Update(ctx, id, key, func(st *do.AIStudyMemory) error {
		if err := change(st); err != nil {
			return err
		}
		if r.fail.CompareAndSwap(true, false) {
			return errors.New("synthetic study persistence failure")
		}
		return nil
	})
}

func TestAIStudyPersistenceFailureRetainsAnswerAndShowsWarning(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	broken := &studyFaultRepo{AIStudyMemoryRepo: app.studyMemory}
	broken.fail.Store(true)
	app.studyMemory = broken
	cmd := AISendCommand{StudyID: "gx-police-ai-exam", AdminID: 1, OriginLinkID: links[0], ConversationID: "study_failed_chat_0001", RequestID: "study_failed_turn_0001", Content: "保留这轮原回答", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, cmd)
	result, err := app.Conversation(context.Background(), 1, cmd.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	assertStudyReplyPrefix(t, result, cmd.RequestID, "依据本轮已完成问答继续训练。")
	warning := false
	for _, m := range result.Messages {
		warning = warning || strings.Contains(m.Content, "训练接续记忆暂未保存")
	}
	if !warning {
		t.Fatal("study failure hidden from user")
	}
	st, err := app.Study(context.Background(), 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	if st.Revision != 1 || len(st.RecentTurns) != 0 || p.calls.Load() != 1 {
		t.Fatal("failed study update replaced saved checkpoint or retried model")
	}
}

func TestAIStudyRejectsUnknownSourceAndOtherAdmin(t *testing.T) {
	app, _, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	if _, err := app.Study(context.Background(), 1, "forged_study_link_0001"); err == nil {
		t.Fatal("unknown link read shared study")
	}
	if _, err := app.Study(context.Background(), 2, links[0]); err == nil {
		t.Fatal("another admin read private training")
	}
	if _, err := app.Study(context.Background(), 1, links[0], "other-project:gx-police-ai-exam"); err == nil {
		t.Fatal("cross-project study prefix accepted")
	}
}

func TestAIOrdinaryProjectChatDoesNotReadOrWriteExamStudy(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	cmd := AISendCommand{AdminID: 1, OriginLinkID: links[0], ConversationID: "ordinary_project_chat01", RequestID: "ordinary_project_req001", Content: "解释服务端Handler分层", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionGeneration(t, app, cmd)
	if input := <-p.inputs; strings.Contains(input, "公考持续学习") || strings.Contains(input, "待答：下一道逻辑题") {
		t.Fatal("ordinary project received exam memory:", input)
	}
	st, err := app.Study(context.Background(), 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	if st.Revision != 1 || len(st.RecentTurns) != 0 {
		t.Fatal("ordinary project polluted exam memory")
	}
}

func TestAIStudyDeviceTurnAuthenticatesAndDeduplicatesWithoutModel(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	seedStudy(t, app, links[0])
	app.ConfigureBridge(infrarepo.NewAIBridgeFileRepo(t.TempDir()))
	ctx := context.Background()
	pair, err := app.PairBridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	registration, err := app.RegisterBridge(ctx, pair.Code, "训练电脑")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := app.DeviceSaveStudy(ctx, registration.Token, AIStudySaveCommand{OriginLinkID: links[1], StudyID: "gx-police-ai-exam", RequestID: "study_initial_save_01", Archive: "完整原档第一份", Summary: "公考持续学习", Progress: "用户确认：已练逻辑", PendingQuestion: "待答：下一道逻辑题"})
	if err != nil || replay.Revision != 1 || replay.OriginLinkID != links[1] {
		t.Fatalf("cross-device save replay mutated identity or revision: %+v %v", replay, err)
	}
	cmd := AIStudyTurnCommand{ExpectedRevision: 1, OriginLinkID: links[1], StudyID: "gx-police-ai-exam", RequestID: "device_study_request01", ConversationID: "native-session-01", Question: "电脑已完成问题", Answer: "电脑实际完成回答"}
	first, err := app.DeviceStudyTurn(ctx, registration.Token, cmd)
	if err != nil {
		t.Fatal(err)
	}
	second, err := app.DeviceStudyTurn(ctx, registration.Token, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if first.Revision != 2 || second.Revision != first.Revision || len(second.RecentTurns) != 1 || p.calls.Load() != 0 {
		t.Fatal("device replay changed memory or executed model")
	}
	if _, err := app.DeviceStudy(ctx, "1.invalid.invalid", links[1]); err == nil {
		t.Fatal("forged device credential accepted")
	}
	cmd.OriginLinkID = "forged_device_link_001"
	if _, err := app.DeviceStudyTurn(ctx, registration.Token, cmd); err == nil {
		t.Fatal("device forged source accepted")
	}
	if err := app.RevokeBridge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := app.DeviceStudy(ctx, registration.Token, links[1]); err == nil {
		t.Fatal("revoked device read study")
	}
}

func TestAIStudyCommandPersistenceFailureDoesNotClaimSaved(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	before := seedStudy(t, app, links[0])
	broken := &studyFaultRepo{AIStudyMemoryRepo: app.studyMemory}
	broken.fail.Store(true)
	app.studyMemory = broken
	cmd := AISendCommand{StudyID: "gx-police-ai-exam", AdminID: 1, OriginLinkID: links[0], ConversationID: "study_save_fail_chat01", RequestID: "study_save_fail_req001", Content: "长期记忆化", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	result, err := app.Send(context.Background(), cmd)
	if err != nil {
		t.Fatal(err)
	}
	assertActionReply(t, result, cmd.RequestID, consts.AIStatusFailed, "")
	for _, m := range result.Messages {
		if m.ID == cmd.RequestID+"-a" && (!strings.Contains(m.Content, "未能保存") || strings.Contains(m.Content, "已把当前云端")) {
			t.Fatal("failed command claimed persistence:", m.Content)
		}
	}
	after, err := app.Study(context.Background(), 1, links[0])
	if err != nil {
		t.Fatal(err)
	}
	if after.Revision != before.Revision || after.ArchiveSHA256 != before.ArchiveSHA256 || after.Summary != before.Summary || p.calls.Load() != 0 {
		t.Fatal("failed command replaced archive or called model")
	}
}

func TestAIStudySolUnavailableDoesNotUseDefaultModel(t *testing.T) {
	app, p, _, links := newStudyTestApp(t)
	app.ConfigureSol(nil, "")
	cmd := AISendCommand{StudyID: "gx-police-ai-exam", AdminID: 1, OriginLinkID: links[0], ConversationID: "study_sol_missing_chat1", RequestID: "study_sol_missing_req01", Content: "继续训练", ContextMode: consts.AIContextProject, ModelKey: consts.AIModelSol}
	if _, err := app.Send(context.Background(), cmd); err == nil {
		t.Fatal("missing Sol silently used default")
	}
	if p.calls.Load() != 0 {
		t.Fatal("missing Sol called other model")
	}
}
