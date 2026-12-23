package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	infrarepo "blog-server/infra/repo"
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type scriptStreamingProvider struct {
	mu      sync.Mutex
	calls   int
	handler func(attempt int, ctx context.Context, onDelta func(string)) (string, error)
}

func (p *scriptStreamingProvider) Reply(ctx context.Context, instructions string, messages []do.AIModelMessage) (string, error) {
	return p.ReplyStream(ctx, instructions, messages, nil)
}

func (p *scriptStreamingProvider) ReplyStream(ctx context.Context, _ string, _ []do.AIModelMessage, onDelta func(string)) (string, error) {
	p.mu.Lock()
	p.calls++
	attempt := p.calls
	fn := p.handler
	p.mu.Unlock()
	return fn(attempt, ctx, onDelta)
}

func (p *scriptStreamingProvider) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}

func TestAIReliabilityStreamingFailoverRefundAndConcurrency(t *testing.T) {
	ctx := context.Background()

	// 1. 跨通道自动 Failover（Neon 超时无输出 -> 自动切 CC 流式吐字 -> 落盘 model_key=cc）
	t.Run("cross-channel failover streams deltas and stamps actual model key", func(t *testing.T) {
		states := infrarepo.NewAIStateFileRepo(t.TempDir())
		hub := infrarepo.NewAIStreamHub()
		domain := domainservice.NewAIDomainService(appAITestAdminDomain(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 10)
		defProvider := &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
			return "default-unused", nil
		}}
		geminiProvider := &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
			return "", &repo.AIModelError{Kind: repo.AIModelErrorTimeout}
		}}
		ccProvider := &scriptStreamingProvider{handler: func(_ int, _ context.Context, onDelta func(string)) (string, error) {
			if onDelta != nil {
				onDelta("备用")
				onDelta("答复")
			}
			return "备用答复", nil
		}}
		app := NewAIAppService(domain, states, aiTestKnowledge{}, defProvider, true, "sol-model", 10)
		app.ConfigureGemini(geminiProvider, "neon-model")
		app.ConfigureCC(ccProvider, "cc-model")
		app.ConfigureStreamHub(hub)

		convID := "failover-conv-0001"
		reqID := "failover-req-00001"
		sub, _, err := hub.Subscribe(1, convID)
		if err != nil {
			t.Fatalf("Subscribe: %v", err)
		}
		defer sub.Close()

		if _, err := app.Send(ctx, AISendCommand{
			AdminID: 1, ConversationID: convID, RequestID: reqID,
			Content: "测试跨通道切换", ContextMode: consts.AIContextGeneral, ModelKey: consts.AIModelGemini,
		}); err != nil {
			t.Fatalf("Send: %v", err)
		}

		var gotStatus, gotDone bool
		var streamed strings.Builder
		deadline := time.After(3 * time.Second)
		for !gotDone {
			select {
			case ev := <-sub.Events():
				switch ev.Type {
				case do.AIStreamEventStatus:
					gotStatus = true
				case do.AIStreamEventDelta:
					streamed.WriteString(ev.Delta)
				case do.AIStreamEventDone:
					gotDone = true
				}
			case <-deadline:
				t.Fatal("timed out waiting for SSE failover events")
			}
		}
		if !gotStatus || streamed.String() != "备用答复" {
			t.Fatalf("unexpected streamed sequence: status=%v text=%q", gotStatus, streamed.String())
		}
		conv := waitAIConversationCompleted(t, app, convID, 1)
		if conv.Messages[1].Status != consts.AIStatusCompleted || conv.Messages[1].Content != "备用答复" {
			t.Fatalf("unexpected saved reply: %+v", conv.Messages[1])
		}
		view, err := app.Conversation(ctx, 1, convID)
		if err != nil || view.Messages[1].ModelKey != consts.AIModelCC {
			t.Fatalf("expected actual failover model_key=cc, got %+v err=%v", view, err)
		}
		if geminiProvider.count() != 1 || ccProvider.count() != 1 || defProvider.count() != 0 {
			t.Fatalf("unexpected provider call counts: gemini=%d cc=%d default=%d", geminiProvider.count(), ccProvider.count(), defProvider.count())
		}
	})

	// 2. 单通道瞬时 503 自动重试成功
	t.Run("single-channel retries once on transient 503", func(t *testing.T) {
		states := infrarepo.NewAIStateFileRepo(t.TempDir())
		domain := domainservice.NewAIDomainService(appAITestAdminDomain(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 10)
		provider := &scriptStreamingProvider{handler: func(attempt int, _ context.Context, onDelta func(string)) (string, error) {
			if attempt == 1 {
				return "", &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: 503}
			}
			if onDelta != nil {
				onDelta("重试成功")
			}
			return "重试成功", nil
		}}
		app := NewAIAppService(domain, states, aiTestKnowledge{}, provider, true, "sol-model", 10)
		if _, err := app.Send(ctx, AISendCommand{
			AdminID: 1, ConversationID: "retry-conv-000001", RequestID: "retry-req-00000001",
			Content: "重试测试", ContextMode: consts.AIContextGeneral,
		}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		conv := waitAIConversationCompleted(t, app, "retry-conv-000001", 1)
		if conv.Messages[1].Status != consts.AIStatusCompleted || conv.Messages[1].Content != "重试成功" || provider.count() != 2 {
			t.Fatalf("unexpected retry outcome: msg=%+v calls=%d", conv.Messages[1], provider.count())
		}
	})

	// 3. 全部通道零正文超时失败 -> 自动回滚每日额度，并提示未消耗额度
	t.Run("all-channel zero-output timeout refunds daily quota", func(t *testing.T) {
		states := infrarepo.NewAIStateFileRepo(t.TempDir())
		domain := domainservice.NewAIDomainService(appAITestAdminDomain(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 10)
		failProv := &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
			return "", &repo.AIModelError{Kind: repo.AIModelErrorTimeout}
		}}
		app := NewAIAppService(domain, states, aiTestKnowledge{}, failProv, true, "sol-model", 10)
		app.ConfigureCC(failProv, "cc-model")

		if _, err := app.Send(ctx, AISendCommand{
			AdminID: 1, ConversationID: "refund-conv-00001", RequestID: "refund-req-0000001",
			Content: "必然超时", ContextMode: consts.AIContextGeneral,
		}); err != nil {
			t.Fatalf("Send: %v", err)
		}
		conv := waitAIConversationCompleted(t, app, "refund-conv-00001", 1)
		if conv.Messages[1].Status != consts.AIStatusFailed || !strings.Contains(conv.Messages[1].Content, "本次未消耗每日额度") {
			t.Fatalf("expected refunded failure hint, got %+v", conv.Messages[1])
		}
		ov, err := app.Overview(ctx, 1)
		if err != nil || ov.Used != 0 {
			t.Fatalf("expected daily quota refunded to 0, got used=%d err=%v", ov.Used, err)
		}
	})

	// 4. 不同对话支持 2 路并发，不互相锁死；同对话仍严格串行
	t.Run("different conversations run concurrently while same conversation stays serialized", func(t *testing.T) {
		states := infrarepo.NewAIStateFileRepo(t.TempDir())
		domain := domainservice.NewAIDomainService(appAITestAdminDomain(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 10)
		release := make(chan struct{})
		var active atomic.Int32
		bothEntered := make(chan struct{})
		provider := &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
			if active.Add(1) == 2 {
				close(bothEntered)
			}
			<-release
			return "并发完成", nil
		}}
		app := NewAIAppService(domain, states, aiTestKnowledge{}, provider, true, "sol-model", 10)

		if _, err := app.Send(ctx, AISendCommand{
			AdminID: 1, ConversationID: "parallel-conv-0001", RequestID: "parallel-req-00001",
			Content: "对话一", ContextMode: consts.AIContextGeneral,
		}); err != nil {
			t.Fatalf("first send failed: %v", err)
		}
		// 同一对话并发仍被领域规则拒绝。
		if _, err := app.Send(ctx, AISendCommand{
			AdminID: 1, ConversationID: "parallel-conv-0001", RequestID: "parallel-req-00002",
			Content: "对话一并发", ContextMode: consts.AIContextGeneral,
		}); err == nil {
			t.Fatal("expected same-conversation concurrent send to be rejected")
		}
		// 不同对话允许并发进入第 2 槽位。
		if _, err := app.Send(ctx, AISendCommand{
			AdminID: 1, ConversationID: "parallel-conv-0002", RequestID: "parallel-req-00003",
			Content: "对话二", ContextMode: consts.AIContextGeneral,
		}); err != nil {
			t.Fatalf("second conversation send failed: %v", err)
		}
		select {
		case <-bothEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("expected two different conversations to execute concurrently")
		}
		close(release)
		_ = waitAIConversationCompleted(t, app, "parallel-conv-0001", 1)
		_ = waitAIConversationCompleted(t, app, "parallel-conv-0002", 1)
	})
}
