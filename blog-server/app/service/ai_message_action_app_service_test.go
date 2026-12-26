package service

import (
	"blog-server/api/dto"
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// actionLateProvider 模拟上游收到取消后仍然返回，验证本地终态不能被迟到结果覆盖。
type actionLateProvider struct {
	entered chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func (p *actionLateProvider) Reply(context.Context, string, []do.AIModelMessage) (string, error) {
	p.calls.Add(1)
	p.entered <- struct{}{}
	<-p.release
	return "取消之后返回的迟到答案", nil
}

type actionWaitingKnowledge struct{ entered, release chan struct{} }

func (k *actionWaitingKnowledge) Info(context.Context) (int, error) { return 1, nil }
func (k *actionWaitingKnowledge) Search(context.Context, string) ([]do.AISource, error) {
	k.entered <- struct{}{}
	<-k.release
	return nil, nil
}

func newMessageActionApp(t *testing.T, provider *actionLateProvider, knowledge *actionWaitingKnowledge) *AIAppService {
	t.Helper()
	domain := domainservice.NewAIDomainService(appAITestAdminDomain(&aiGeneralAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1, 2}, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	if knowledge != nil {
		return NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), knowledge, provider, true, "test-model", 50)
	}
	return NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), aiTestKnowledge{}, provider, true, "test-model", 50)
}

func waitMessageActionSignal(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatalf("%s did not occur", name)
	}
}

func releaseActionChannel(t *testing.T, signal chan struct{}) {
	t.Helper()
	t.Cleanup(func() {
		select {
		case <-signal:
		default:
			close(signal)
		}
	})
}

func waitMessageActionGeneration(t *testing.T, app *AIAppService, cmd AISendCommand) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		app.generationMu.Lock()
		_, running := app.generations[generationKey(cmd.AdminID, cmd.ConversationID, cmd.RequestID)]
		app.generationMu.Unlock()
		if !running && len(app.worker) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("cancelled generation did not release control")
		}
		time.Sleep(time.Millisecond)
	}
}

func assertActionReply(t *testing.T, value *dto.AIConversation, requestID, status, content string) {
	t.Helper()
	for _, m := range value.Messages {
		if m.ID == requestID+"-a" {
			if m.Status != status || (content != "" && m.Content != content) {
				t.Fatalf("unexpected reply: %+v", m)
			}
			return
		}
	}
	t.Fatal("reply is missing")
}

func messageActionDTO(value *do.AIConversation) *dto.AIConversation {
	result := convert.AIConversationToDTO(*value, true)
	return &result
}

func TestAIMessageActionWithdrawBeforeModelStart(t *testing.T) {
	provider := &actionLateProvider{entered: make(chan struct{}, 2), release: make(chan struct{})}
	knowledge := &actionWaitingKnowledge{entered: make(chan struct{}, 1), release: make(chan struct{})}
	releaseActionChannel(t, provider.release)
	releaseActionChannel(t, knowledge.release)
	app := newMessageActionApp(t, provider, knowledge)
	cmd := AISendCommand{AdminID: 1, ConversationID: "action-withdraw-chat", RequestID: "action-withdraw-req", Content: "原始问题", ContextMode: consts.AIContextProject}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionSignal(t, knowledge.entered, "retrieval before model")
	app.generationMu.Lock()
	control := app.generations[generationKey(1, cmd.ConversationID, cmd.RequestID)]
	registered := control != nil && !control.started
	app.generationMu.Unlock()
	if !registered {
		t.Fatal("Send returned before registering the pending generation")
	}
	actionValue, err := app.MessageAction(context.Background(), AIMessageActionCommand{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-u", Action: "withdraw"})
	close(knowledge.release)
	close(provider.release)
	if err != nil {
		t.Fatal(err)
	}
	value := messageActionDTO(actionValue)
	assertActionReply(t, value, cmd.RequestID, consts.AIStatusCancelled, "尚未开始生成，已撤回。")
	if value.Messages[0].Status != consts.AIStatusWithdrawn || value.Messages[0].Content != cmd.Content {
		t.Fatal("withdraw lost the original question")
	}
	waitMessageActionGeneration(t, app, cmd)
	value, err = app.Conversation(context.Background(), 1, cmd.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	assertActionReply(t, value, cmd.RequestID, consts.AIStatusCancelled, "尚未开始生成，已撤回。")
	if provider.calls.Load() != 0 {
		t.Fatal("withdrawn request still called the model")
	}
	overview, err := app.Overview(context.Background(), 1)
	if err != nil || overview.Used != 1 {
		t.Fatalf("withdraw silently changed request accounting: %+v %v", overview, err)
	}
}

func TestAIMessageActionStopRejectsLateAnswerAndRetriesWithNewRequest(t *testing.T) {
	provider := &actionLateProvider{entered: make(chan struct{}, 3), release: make(chan struct{})}
	releaseActionChannel(t, provider.release)
	app := newMessageActionApp(t, provider, nil)
	cmd := AISendCommand{AdminID: 1, ConversationID: "action-stop-chat-01", RequestID: "action-stop-req-001", Content: "原始问题", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionSignal(t, provider.entered, "model start")
	if _, err := app.MessageAction(context.Background(), AIMessageActionCommand{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-u", Action: "withdraw"}); err == nil {
		t.Fatal("started request was withdrawn")
	}
	action := AIMessageActionCommand{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-a", Action: "stop"}
	actionValue, err := app.MessageAction(context.Background(), action)
	close(provider.release)
	if err != nil {
		t.Fatal(err)
	}
	value := messageActionDTO(actionValue)
	cancelled := value.Messages[1].Content
	waitMessageActionGeneration(t, app, cmd)
	value, err = app.Conversation(context.Background(), 1, cmd.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	assertActionReply(t, value, cmd.RequestID, consts.AIStatusCancelled, cancelled)
	if _, err := app.MessageAction(context.Background(), action); err != nil {
		t.Fatal("duplicate stop was not idempotent", err)
	}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal("lost-receipt retry failed", err)
	}
	if provider.calls.Load() != 1 {
		t.Fatal("same request replayed a cancelled model call")
	}
	overview, err := app.Overview(context.Background(), 1)
	if err != nil || overview.Used != 1 {
		t.Fatalf("same request changed quota: %+v %v", overview, err)
	}
	retry := cmd
	retry.RequestID = "action-new-request01"
	if _, err := app.Send(context.Background(), retry); err != nil {
		t.Fatal(err)
	}
	value = waitAIModelTurn(t, app, retry)
	waitMessageActionGeneration(t, app, retry)
	if len(value.Messages) != 4 || value.ModelKey != consts.AIModelDefault || provider.calls.Load() != 2 {
		t.Fatalf("new request changed bindings or history: %+v calls=%d", value, provider.calls.Load())
	}
	assertActionReply(t, value, cmd.RequestID, consts.AIStatusCancelled, cancelled)
	assertActionReply(t, value, retry.RequestID, consts.AIStatusCompleted, "取消之后返回的迟到答案")
	overview, err = app.Overview(context.Background(), 1)
	if err != nil || overview.Used != 2 {
		t.Fatalf("new request quota: %+v %v", overview, err)
	}
	if _, err := app.Send(context.Background(), retry); err != nil || provider.calls.Load() != 2 {
		t.Fatal("stable retry generated a third reply", err)
	}
}

func TestAIMessageActionRejectsUnknownOwnerMessageAndPendingDeletion(t *testing.T) {
	provider := &actionLateProvider{entered: make(chan struct{}, 1), release: make(chan struct{})}
	releaseActionChannel(t, provider.release)
	app := newMessageActionApp(t, provider, nil)
	cmd := AISendCommand{AdminID: 1, ConversationID: "action-owner-chat01", RequestID: "action-owner-req001", Content: "原始问题", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionSignal(t, provider.entered, "model start")
	for _, action := range []AIMessageActionCommand{
		{AdminID: 2, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-a", Action: "stop"},
		{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: "unrelated-message-id", Action: "stop"},
		{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-a", Action: "delete"},
	} {
		if _, err := app.MessageAction(context.Background(), action); err == nil {
			t.Fatalf("invalid action accepted: %+v", action)
		}
	}
	if err := app.DeleteConversation(context.Background(), 1, cmd.ConversationID); err == nil {
		t.Fatal("pending conversation was deleted")
	}
	value, err := app.Conversation(context.Background(), 1, cmd.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	assertActionReply(t, value, cmd.RequestID, consts.AIStatusPending, "")
	if _, err := app.MessageAction(context.Background(), AIMessageActionCommand{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-a", Action: "stop"}); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	waitMessageActionGeneration(t, app, cmd)
	if err := app.DeleteConversation(context.Background(), 1, cmd.ConversationID); err != nil {
		t.Fatal("cancelled conversation could not be deleted", err)
	}
	if _, err := app.Conversation(context.Background(), 1, cmd.ConversationID); err == nil {
		t.Fatal("deleted conversation was recreated by late generation")
	}
}

func TestAIMessageActionStopEmitsOnlyOneTerminalStreamEvent(t *testing.T) {
	provider := &actionLateProvider{entered: make(chan struct{}, 1), release: make(chan struct{})}
	releaseActionChannel(t, provider.release)
	app := newMessageActionApp(t, provider, nil)
	hub := infrarepo.NewAIStreamHub()
	app.ConfigureStreamHub(hub)
	cmd := AISendCommand{AdminID: 1, ConversationID: "action-stream-chat01", RequestID: "action-stream-req01", Content: "原始问题", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	waitMessageActionSignal(t, provider.entered, "model start")
	hub.PublishDelta(1, cmd.ConversationID, cmd.RequestID, consts.AIModelDefault, "模型已经输出的片段")
	sub, snapshot, err := hub.Subscribe(1, cmd.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	if snapshot.Content != "模型已经输出的片段" {
		t.Fatal("partial stream snapshot was not captured")
	}
	actionValue, err := app.MessageAction(context.Background(), AIMessageActionCommand{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-a", Action: "stop"})
	if err != nil {
		t.Fatal(err)
	}
	value := messageActionDTO(actionValue)
	assertActionReply(t, value, cmd.RequestID, consts.AIStatusCancelled, "模型已经输出的片段")
	if _, err := app.MessageAction(context.Background(), AIMessageActionCommand{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-a", Action: "stop"}); err != nil {
		t.Fatal("lost-receipt stop retry failed", err)
	}
	close(provider.release)
	waitMessageActionGeneration(t, app, cmd)
	terminal := 0
	for {
		select {
		case event := <-sub.Events():
			if event.Type == do.AIStreamEventDone || event.Type == do.AIStreamEventError {
				terminal++
			}
			if event.Type == do.AIStreamEventDelta {
				t.Fatal("late answer reached the cancelled stream")
			}
		default:
			if terminal != 1 {
				t.Fatalf("cancelled stream received %d terminal events, want 1", terminal)
			}
			return
		}
	}
}

func TestAIMessageActionBeforeGenerationStartsDoesNotLeaveActiveStream(t *testing.T) {
	for _, test := range []struct {
		name, action  string
		registerFirst bool
	}{{"withdraw-before-goroutine", "withdraw", true}, {"stop-before-goroutine", "stop", true}, {"stop-before-registration", "stop", false}} {
		t.Run(test.name, func(t *testing.T) {
			provider := &actionLateProvider{entered: make(chan struct{}, 1), release: make(chan struct{})}
			close(provider.release)
			app := newMessageActionApp(t, provider, nil)
			hub := infrarepo.NewAIStreamHub()
			app.ConfigureStreamHub(hub)
			cmd := AISendCommand{AdminID: 1, ConversationID: "action-start-race-chat01", RequestID: "action-start-race-req01", Content: "原始问题", ContextMode: consts.AIContextGeneral}
			access, err := app.access(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			var conversation do.AIConversation
			if err := app.update(context.Background(), access, func(state *do.AIState) error {
				value, _, err := app.domain.PrepareModelContextTurn(state, access, cmd.ConversationID, cmd.RequestID, cmd.Content, time.Now(), cmd.ContextMode, cmd.ModelKey, app.modelOptions(), nil)
				if err == nil {
					conversation = *value
					conversation.Messages = append([]do.AIMessage(nil), value.Messages...)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			// 精确停在 Send 保存轮次之后、启动 generate 协程之前。
			app.worker <- struct{}{}
			if test.registerFirst {
				cmd.generationControl = app.registerGeneration(1, cmd.ConversationID, cmd.RequestID)
			}
			sub, _, err := hub.Subscribe(1, cmd.ConversationID)
			if err != nil {
				t.Fatal(err)
			}
			defer sub.Close()
			action := AIMessageActionCommand{AdminID: 1, ConversationID: cmd.ConversationID, MessageID: cmd.RequestID + "-u", Action: test.action}
			if _, err := app.MessageAction(context.Background(), action); err != nil {
				t.Fatal(err)
			}
			if !test.registerFirst {
				cmd.generationControl = app.registerGeneration(1, cmd.ConversationID, cmd.RequestID)
			}
			go app.generate(cmd, conversation, "", false)
			waitMessageActionGeneration(t, app, cmd)
			if _, err := app.MessageAction(context.Background(), action); err != nil {
				t.Fatal(err)
			}
			check, snapshot, err := hub.Subscribe(1, cmd.ConversationID)
			if err != nil {
				t.Fatal(err)
			}
			check.Close()
			if snapshot.Active || snapshot.RequestID != cmd.RequestID || provider.calls.Load() != 0 {
				t.Fatalf("cancelled generation restarted: snapshot=%+v calls=%d", snapshot, provider.calls.Load())
			}
			terminal := 0
			for {
				select {
				case event := <-sub.Events():
					if event.Type == do.AIStreamEventDone || event.Type == do.AIStreamEventError {
						terminal++
					}
					if event.Type == do.AIStreamEventDelta {
						t.Fatal("cancelled generation emitted content")
					}
				default:
					if terminal != 1 {
						t.Fatalf("got %d terminal events, want 1", terminal)
					}
					return
				}
			}
		})
	}
}
