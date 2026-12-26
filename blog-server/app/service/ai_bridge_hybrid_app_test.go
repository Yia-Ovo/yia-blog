package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type bridgeHybridProvider struct {
	calls   atomic.Int32
	input   chan string
	release chan struct{}
	fail    bool
}

func (p *bridgeHybridProvider) Reply(ctx context.Context, _ string, messages []do.AIModelMessage) (string, error) {
	p.calls.Add(1)
	text := ""
	for _, message := range messages {
		text += message.Content + "\n"
	}
	p.input <- text
	select {
	case <-p.release:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if p.fail {
		return "", errors.New("synthetic provider failure")
	}
	return "离线回答已经保存。", nil
}

type bridgeHybridFaultRepo struct {
	repo.AIBridgeRepo
	failNext       atomic.Bool
	completionOnly bool
}

type bridgeHybridCountingState struct {
	repo.AIStateRepo
	calls atomic.Int32
}

func (r *bridgeHybridCountingState) Update(ctx context.Context, id uint64, change func(*do.AIState) error) error {
	r.calls.Add(1)
	return r.AIStateRepo.Update(ctx, id, change)
}

func (r *bridgeHybridFaultRepo) Update(ctx context.Context, id uint64, change func(*do.AIBridgeState) error) error {
	return r.AIBridgeRepo.Update(ctx, id, func(st *do.AIBridgeState) error {
		if err := change(st); err != nil {
			return err
		}
		matches := !r.completionOnly
		for _, job := range st.Jobs {
			matches = matches || job.Executor == consts.AIBridgeExecutorAPI && job.Status == consts.AIBridgeCompleted
		}
		if matches && r.failNext.CompareAndSwap(true, false) {
			return errors.New("synthetic bridge save failure")
		}
		return nil
	})
}

func bridgeHybridApp(t *testing.T, provider *bridgeHybridProvider, dailyLimit int) (*AIAppService, *infrarepo.AIBridgeFileRepo, string, do.AIImportedThread) {
	t.Helper()
	domain := domainservice.NewAIDomainService(appAITestAdminDomain(&aiGeneralAdmins{}), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, dailyLimit)
	app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), aiTestKnowledge{}, provider, true, "synthetic-model", dailyLimit, infrarepo.NewAIImportFileRepo(t.TempDir()))
	bridge := infrarepo.NewAIBridgeFileRepo(t.TempDir())
	app.ConfigureBridge(bridge)
	ctx := context.Background()
	pair, err := app.PairBridge(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	registration, err := app.RegisterBridge(ctx, pair.Code, "测试电脑")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	imported := do.AIImportedThread{ID: "thread-00000000001", Title: "算法训练", Workspace: "yia-blog", UpdatedAt: now, Archived: unarchivedImportFlag(), CatalogUpdatedAt: now, Messages: []do.AIMessage{
		{ID: "desktop-question", Role: consts.AIRoleUser, Content: "刚同步的电脑问题", CreateAt: now.Add(-time.Minute)},
		{ID: "desktop-answer", Role: consts.AIRoleAssistant, Content: "刚同步的电脑答案", CreateAt: now.Add(-30 * time.Second)},
	}}
	if err = app.SyncBridgeThread(ctx, registration.Token, imported); err != nil {
		t.Fatal(err)
	}
	if err = app.SetMemory(ctx, 1, "离线项目记忆", consts.AIContextProject); err != nil {
		t.Fatal(err)
	}
	if err = bridge.Update(ctx, 1, func(st *do.AIBridgeState) error { st.Device.LastSeen = now.Add(-time.Hour); return nil }); err != nil {
		t.Fatal(err)
	}
	return app, bridge, registration.Token, imported
}

func waitBridgeHybrid(t *testing.T, app *AIAppService, requestID, want string) {
	t.Helper()
	expires := time.Now().Add(3 * time.Second)
	for time.Now().Before(expires) {
		view, err := app.Bridge(context.Background(), 1)
		if err != nil {
			t.Fatal(err)
		}
		for _, job := range view.Jobs {
			if job.ID == requestID && job.Status == want {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("background result was not persisted")
}

func TestBridgeHybridOfflineAnswerPersistsAcrossHeartbeatSnapshotAndRestart(t *testing.T) {
	provider := &bridgeHybridProvider{input: make(chan string, 1), release: make(chan struct{})}
	app, _, token, imported := bridgeHybridApp(t, provider, 50)
	hub := infrarepo.NewAIStreamHub()
	app.ConfigureStreamHub(hub)
	streamID := bridgeAPIConversationID(imported.ID)
	sub, _, err := hub.Subscribe(1, streamID)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	ctx, cancel := context.WithCancel(context.Background())
	job, err := app.SendBridge(ctx, 1, "request-offline-01", imported.ID, "手机离线新问题")
	cancel()
	if err != nil || job.Executor != consts.AIBridgeExecutorAPI || job.Status != consts.AIBridgeRunning {
		t.Fatalf("job=%+v err=%v", job, err)
	}
	select {
	case input := <-provider.input:
		for _, expected := range []string{"离线项目记忆", "刚同步的电脑答案", "手机离线新问题"} {
			if !strings.Contains(input, expected) {
				t.Fatalf("missing context %q", expected)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("offline API did not start")
	}
	if claim, err := app.ClaimBridge(context.Background(), token); err != nil || claim != nil {
		t.Fatal("API request was claimed by returning desktop")
	}
	if retry, err := app.SendBridge(context.Background(), 1, job.ID, imported.ID, job.Content); err != nil || retry.Executor != consts.AIBridgeExecutorAPI {
		t.Fatal("lost receipt or heartbeat changed the executor")
	}
	close(provider.release)
	waitBridgeHybrid(t, app, job.ID, consts.AIBridgeCompleted)
	check, snapshot, err := hub.Subscribe(1, streamID)
	if err != nil {
		t.Fatal(err)
	}
	check.Close()
	if snapshot.Active || snapshot.RequestID != job.ID {
		t.Fatalf("bridge stream used a temporary model context ID: %+v", snapshot)
	}
	terminal, deltas := 0, 0
drainStream:
	for {
		select {
		case event := <-sub.Events():
			if event.ConversationID != streamID || event.RequestID != job.ID {
				t.Fatalf("bridge stream identity changed: %+v", event)
			}
			if event.Type == do.AIStreamEventDone || event.Type == do.AIStreamEventError {
				terminal++
			}
			if event.Type == do.AIStreamEventDelta {
				deltas++
			}
		default:
			break drainStream
		}
	}
	if terminal != 1 || deltas != 1 {
		t.Fatalf("bridge stream got terminal=%d deltas=%d", terminal, deltas)
	}
	imported.UpdatedAt = time.Now().Add(time.Second)
	imported.Messages = []do.AIMessage{{ID: "new-desktop-only", Role: consts.AIRoleAssistant, Content: "替换后的电脑快照", CreateAt: imported.UpdatedAt}}
	if err := app.SyncBridgeThread(context.Background(), token, imported); err != nil {
		t.Fatal(err)
	}
	second := NewAIAppService(app.domain, app.states, aiTestKnowledge{}, provider, true, "synthetic-model", 50, app.imports)
	second.ConfigureBridge(app.bridge)
	history, err := second.BridgeOfflineHistory(context.Background(), token, imported.ID)
	if err != nil || len(history.Jobs) != 1 || history.Jobs[0].Answer != "离线回答已经保存。" {
		t.Fatalf("history lost after desktop snapshot or app restart: %+v %v", history, err)
	}
	if claim, err := second.ClaimBridge(context.Background(), token); err != nil || claim != nil {
		t.Fatal("completed offline request was replayed after restart")
	}
	if _, err := second.BridgeOfflineHistory(context.Background(), token+"invalid", imported.ID); err == nil {
		t.Fatal("unauthorized archive read accepted")
	}
	if _, err := second.SendBridge(context.Background(), 1, job.ID, imported.ID, job.Content); err != nil || provider.calls.Load() != 1 {
		t.Fatal("duplicate result invoked API twice")
	}
}

func TestBridgeHybridFailedProviderAndQuotaDoNotReplay(t *testing.T) {
	provider := &bridgeHybridProvider{input: make(chan string, 1), release: make(chan struct{}), fail: true}
	close(provider.release)
	app, _, _, imported := bridgeHybridApp(t, provider, 1)
	job, err := app.SendBridge(context.Background(), 1, "request-offline-01", imported.ID, "问题")
	if err != nil {
		t.Fatal(err)
	}
	waitBridgeHybrid(t, app, job.ID, consts.AIBridgeFailed)
	if _, err = app.SendBridge(context.Background(), 1, job.ID, imported.ID, job.Content); err != nil || provider.calls.Load() != 1 {
		t.Fatal("failed request repeated model call")
	}
	expires := time.Now().Add(time.Second)
	for len(app.worker) != 0 && time.Now().Before(expires) {
		time.Sleep(time.Millisecond)
	}
	_, err = app.SendBridge(context.Background(), 1, "request-offline-02", imported.ID, "新的问题")
	errno, ok := err.(common.Errno)
	if !ok || errno.Code != 429 || errno.Msg != "今日 AI 使用次数已达上限。" || provider.calls.Load() != 1 {
		t.Fatal("offline route bypassed model quota")
	}
}

func TestBridgeHybridPartialIntentSaveDoesNotStartOrRepeatModel(t *testing.T) {
	provider := &bridgeHybridProvider{input: make(chan string, 1), release: make(chan struct{})}
	app, bridge, _, imported := bridgeHybridApp(t, provider, 50)
	fault := &bridgeHybridFaultRepo{AIBridgeRepo: bridge}
	fault.failNext.Store(true)
	app.ConfigureBridge(fault)
	if _, err := app.SendBridge(context.Background(), 1, "request-offline-01", imported.ID, "问题"); err == nil {
		t.Fatal("bridge persistence failure ignored")
	}
	if provider.calls.Load() != 0 || len(app.worker) != 0 {
		t.Fatal("partially saved intent launched model or leaked worker")
	}
	job, err := app.SendBridge(context.Background(), 1, "request-offline-01", imported.ID, "问题")
	if err != nil || job.Status != consts.AIBridgeUncertain || provider.calls.Load() != 0 || len(app.worker) != 0 {
		t.Fatalf("partial intent was automatically restarted: %+v %v", job, err)
	}
}

func TestBridgeHybridLostResultReceiptRecoversSavedAnswerWithoutModelCall(t *testing.T) {
	provider := &bridgeHybridProvider{input: make(chan string, 1), release: make(chan struct{})}
	app, bridge, token, imported := bridgeHybridApp(t, provider, 50)
	fault := &bridgeHybridFaultRepo{AIBridgeRepo: bridge, completionOnly: true}
	app.ConfigureBridge(fault)
	job, err := app.SendBridge(context.Background(), 1, "request-offline-01", imported.ID, "问题")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.input:
	case <-time.After(time.Second):
		t.Fatal("model did not start")
	}
	fault.failNext.Store(true)
	close(provider.release)
	expires := time.Now().Add(3 * time.Second)
	for len(app.worker) != 0 && time.Now().Before(expires) {
		time.Sleep(10 * time.Millisecond)
	}
	if fault.failNext.Load() || len(app.worker) != 0 {
		t.Fatal("synthetic lost receipt was not reached")
	}
	history, err := app.BridgeOfflineHistory(context.Background(), token, imported.ID)
	if err != nil || len(history.Jobs) != 1 || history.Jobs[0].ID != job.ID || history.Jobs[0].Answer != "离线回答已经保存。" {
		t.Fatalf("offline history did not recover the saved result: %+v %v", history, err)
	}
	waitBridgeHybrid(t, app, job.ID, consts.AIBridgeCompleted)
	if provider.calls.Load() != 1 {
		t.Fatal("receipt recovery invoked model again")
	}
}

func TestBridgeHybridOfflineHistoryReconcilesAllResultsFromOneStateRead(t *testing.T) {
	provider := &bridgeHybridProvider{input: make(chan string, 1), release: make(chan struct{})}
	app, bridge, token, imported := bridgeHybridApp(t, provider, 50)
	now := time.Now()
	jobs := []do.AIBridgeJob{}
	messages := []do.AIMessage{}
	for i := range 3 {
		id := fmt.Sprintf("request-offline-%02d", i)
		jobs = append(jobs, do.AIBridgeJob{ID: id, ThreadID: imported.ID, Content: "问题", Executor: consts.AIBridgeExecutorAPI, Status: consts.AIBridgeRunning, CreatedAt: now, LeaseUntil: now.Add(time.Minute)})
		messages = append(messages, do.AIMessage{RequestID: id, Role: consts.AIRoleUser, Content: "问题"}, do.AIMessage{RequestID: id, Role: consts.AIRoleAssistant, Content: "已保存的答案", Status: consts.AIStatusCompleted})
	}
	if err := app.states.Update(context.Background(), 1, func(state *do.AIState) error {
		state.Conversations = []do.AIConversation{{ID: bridgeAPIConversationID(imported.ID), OriginImportID: imported.ID, ContextMode: consts.AIContextProject, Messages: messages}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := bridge.Update(context.Background(), 1, func(state *do.AIBridgeState) error { state.Jobs = jobs; return nil }); err != nil {
		t.Fatal(err)
	}
	counting := &bridgeHybridCountingState{AIStateRepo: app.states}
	app.states = counting
	history, err := app.BridgeOfflineHistory(context.Background(), token, imported.ID)
	if err != nil || len(history.Jobs) != 3 || counting.calls.Load() != 1 || provider.calls.Load() != 0 {
		t.Fatalf("repeated state reads or model calls: jobs=%+v reads=%d err=%v", history, counting.calls.Load(), err)
	}
}

func TestBridgeHybridNextQuestionIncludesAnswerAfterLostResultReceipt(t *testing.T) {
	provider := &bridgeHybridProvider{input: make(chan string, 2), release: make(chan struct{})}
	close(provider.release)
	app, bridge, _, imported := bridgeHybridApp(t, provider, 50)
	fault := &bridgeHybridFaultRepo{AIBridgeRepo: bridge, completionOnly: true}
	fault.failNext.Store(true)
	app.ConfigureBridge(fault)
	t.Cleanup(func() {
		deadline := time.Now().Add(3 * time.Second)
		for len(app.worker) != 0 && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
	})
	first, err := app.SendBridge(context.Background(), 1, "request-offline-01", imported.ID, "上一条问题")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-provider.input:
	case <-time.After(time.Second):
		t.Fatal("first model request did not start")
	}
	deadline := time.Now().Add(3 * time.Second)
	for len(app.worker) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if fault.failNext.Load() || len(app.worker) != 0 {
		t.Fatal("synthetic completion receipt failure was not reached")
	}
	// 只读原仓储，不调用会自动补回回执的网页查询或电脑领取入口。
	if err := bridge.Update(context.Background(), 1, func(state *do.AIBridgeState) error {
		if len(state.Jobs) != 1 || state.Jobs[0].ID != first.ID || state.Jobs[0].Status != consts.AIBridgeRunning || state.Jobs[0].Answer != "" {
			t.Fatalf("completion receipt was unexpectedly saved: %+v", state.Jobs)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	second, err := app.SendBridge(context.Background(), 1, "request-offline-02", imported.ID, "接着上一条的问题")
	if err != nil || second.Executor != consts.AIBridgeExecutorAPI {
		t.Fatalf("next offline question failed: %+v %v", second, err)
	}
	select {
	case input := <-provider.input:
		for _, expected := range []string{first.Content, "离线回答已经保存。", second.Content} {
			if !strings.Contains(input, expected) {
				t.Fatalf("next question missed saved context %q: %s", expected, input)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("second model request did not start")
	}
	waitBridgeHybrid(t, app, second.ID, consts.AIBridgeCompleted)
	if provider.calls.Load() != 2 {
		t.Fatal("receipt recovery repeated an earlier model request")
	}
}
