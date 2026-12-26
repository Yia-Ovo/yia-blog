package service

import (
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

type aiFailureFeedbackProvider struct {
	err   error
	calls atomic.Int32
}

func (p *aiFailureFeedbackProvider) Reply(context.Context, string, []do.AIModelMessage) (string, error) {
	p.calls.Add(1)
	return "", p.err
}

func waitAIFailureFeedbackWorker(t *testing.T, app *AIAppService) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for len(app.worker) != 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if len(app.worker) != 0 {
		t.Fatal("completed failure retained the generation slot")
	}
}

func TestAIFailureFeedbackPersistsReasonWithoutReplayOrPrivateError(t *testing.T) {
	const privateMarker = "PRIVATE-FEEDBACK-MARKER https://example.invalid/private?key=fixture"
	cases := []struct {
		name, kind, want string
		status           int
		retryable        bool
	}{
		{"timeout", repo.AIModelErrorTimeout, "等待超时", 0, true},
		{"connection", repo.AIModelErrorConnection, "连接不上", 0, true},
		{"rate limited", repo.AIModelErrorHTTP, "请求较多", 429, true},
		{"server unavailable", repo.AIModelErrorHTTP, "暂时不可用", 503, true},
		{"canceled", repo.AIModelErrorCanceled, "已中断", 0, false},
		{"incomplete", repo.AIModelErrorInvalidResponse, "未完整返回", 0, false},
		{"read failure", repo.AIModelErrorResponseRead, "未完整返回", 0, true},
		{"response limit", repo.AIModelErrorResponseLimit, "未完整返回", 0, false},
		{"unknown classification", privateMarker, "暂时未完成", 429, false},
		{"invalid status", repo.AIModelErrorHTTP, "暂时未完成", 999, false},
		{"credential rejection", repo.AIModelErrorHTTP, "暂时未完成", 401, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			states := infrarepo.NewAIStateFileRepo(t.TempDir())
			provider := &aiFailureFeedbackProvider{err: fmt.Errorf("%s: %w", privateMarker, &repo.AIModelError{Kind: tc.kind, HTTPStatus: tc.status})}
			fallback := &aiFailureFeedbackProvider{err: errors.New(privateMarker)}
			domain := domainservice.NewAIDomainService(appAITestAdminDomain(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 50)
			app := NewAIAppService(domain, states, aiTestKnowledge{}, fallback, true, "default-fixture", 50)
			app.ConfigureGemini(provider, "neon-fixture")
			cmd := AISendCommand{AdminID: 1, ConversationID: "failure-feedback-chat", RequestID: "failure-feedback-request", Content: "safe question", ContextMode: consts.AIContextGeneral, ModelKey: consts.AIModelGemini}
			if _, err := app.Send(context.Background(), cmd); err != nil {
				t.Fatal(err)
			}
			value := waitAIModelTurn(t, app, cmd)
			answer := value.Messages[1]
			wantHint := aiFailureQuotaHint
			wantUsed := 1
			wantFallbackCalls := int32(0)
			if tc.retryable {
				wantHint = aiFailureRefundedHint
				wantUsed = 0
				wantFallbackCalls = 1
			}
			// 上游认证失败只切换已配置通道，原有额度规则保持。
			if tc.kind == repo.AIModelErrorHTTP && tc.status == 401 {
				wantFallbackCalls = 1
			}
			if answer.Status != consts.AIStatusFailed || !strings.Contains(answer.Content, tc.want) || !strings.HasSuffix(answer.Content, wantHint) {
				t.Fatalf("failure feedback missing: status=%s content=%s want=%q hint=%q", answer.Status, answer.Content, tc.want, wantHint)
			}
			if strings.Contains(answer.Content, "PRIVATE-FEEDBACK-MARKER") || strings.Contains(answer.Content, "example.invalid") || strings.Contains(answer.Content, "fixture") {
				t.Fatal("private provider details entered the stored answer")
			}
			waitAIFailureFeedbackWorker(t, app)
			restarted := NewAIAppService(domain, states, aiTestKnowledge{}, fallback, true, "default-fixture", 50)
			restarted.ConfigureGemini(provider, "neon-fixture")
			repeated, err := restarted.Send(context.Background(), cmd)
			if err != nil || repeated == nil || len(repeated.Messages) != 2 || repeated.Messages[1].Content != answer.Content || repeated.Messages[1].Status != consts.AIStatusFailed {
				t.Fatalf("same request did not return its saved result: %v", err)
			}
			overview, err := restarted.Overview(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			if overview == nil || overview.Used != wantUsed || provider.calls.Load() != 1 || fallback.calls.Load() != wantFallbackCalls {
				t.Fatalf("failure changed quota or route: overview=%+v calls=%d fallback=%d", overview, provider.calls.Load(), fallback.calls.Load())
			}
		})
	}
}

type aiFailureFeedbackKnowledge struct{ calls atomic.Int32 }

func (*aiFailureFeedbackKnowledge) Info(context.Context) (int, error) { return 1, nil }
func (r *aiFailureFeedbackKnowledge) Search(context.Context, string) ([]do.AISource, error) {
	r.calls.Add(1)
	return nil, context.DeadlineExceeded
}

func TestAIFailureFeedbackDoesNotMislabelAccessOrKnowledgeFailure(t *testing.T) {
	for _, stage := range []string{"access", "knowledge"} {
		t.Run(stage, func(t *testing.T) {
			admins := &aiGeneralAdmins{denyBackground: stage == "access"}
			policy := do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}
			mode := consts.AIContextGeneral
			if stage == "knowledge" {
				policy.PrivateKnowledgeAdminIDs = []uint64{1}
				mode = consts.AIContextProject
			}
			knowledge := &aiFailureFeedbackKnowledge{}
			provider := &aiFailureFeedbackProvider{err: &repo.AIModelError{Kind: repo.AIModelErrorTimeout}}
			domain := domainservice.NewAIDomainService(appAITestAdminDomain(admins), policy, 50)
			app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), knowledge, provider, true, "model-fixture", 50)
			cmd := AISendCommand{AdminID: 1, ConversationID: "failure-stage-chat", RequestID: "failure-stage-request", Content: "safe question", ContextMode: mode}
			if _, err := app.Send(context.Background(), cmd); err != nil {
				t.Fatal(err)
			}
			value := waitAIModelTurn(t, app, cmd)
			if value.Messages[1].Status != consts.AIStatusFailed || value.Messages[1].Content != aiGenericFailureReply || provider.calls.Load() != 0 {
				t.Fatal("non-model failure was misreported or sent to the provider")
			}
			if stage == "knowledge" && knowledge.calls.Load() != 1 {
				t.Fatal("knowledge failure scenario did not reach retrieval")
			}
			waitAIFailureFeedbackWorker(t, app)
			overview, err := app.Overview(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			if overview == nil || overview.Used != 1 {
				t.Fatalf("non-model failure changed quota: %+v", overview)
			}
		})
	}
}

func TestAIFailureFeedbackMissingPrimaryUsesConfiguredFallbackWithoutReplay(t *testing.T) {
	domain := domainservice.NewAIDomainService(appAITestAdminDomain(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), aiTestKnowledge{}, nil, true, "default-fixture", 50)
	other := &aiFailureFeedbackProvider{err: errors.New("unused model")}
	app.ConfigureGemini(other, "neon-fixture")
	cmd := AISendCommand{AdminID: 1, ConversationID: "missing-model-chat", RequestID: "missing-model-request", Content: "safe question", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	value := waitAIModelTurn(t, app, cmd)
	// 失败记录保留原请求模型键；备用调用事实由调用次数验证。
	if value.Messages[1].Status != consts.AIStatusFailed || !strings.Contains(value.Messages[1].Content, "暂时未完成") || strings.Contains(value.Messages[1].Content, "unused model") || value.Messages[1].ModelKey != consts.AIModelDefault || other.calls.Load() != 1 {
		t.Fatal("configured fallback did not preserve the original failed request")
	}
	waitAIFailureFeedbackWorker(t, app)
	if repeated, err := app.Send(context.Background(), cmd); err != nil || repeated == nil || len(repeated.Messages) != 2 || other.calls.Load() != 1 || repeated.Messages[1].Content != value.Messages[1].Content {
		t.Fatalf("same failed request was replayed: %v", err)
	}
	overview, err := app.Overview(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if overview == nil || overview.Used != 1 {
		t.Fatalf("missing model failure changed quota: %+v", overview)
	}
}

func TestAIFailureFeedbackAllModelsMissingStaysFailed(t *testing.T) {
	domain := domainservice.NewAIDomainService(appAITestAdminDomain(aiTestAdmins{}), do.AIAccessPolicy{AllowedAdminIDs: []uint64{1}}, 50)
	app := NewAIAppService(domain, infrarepo.NewAIStateFileRepo(t.TempDir()), aiTestKnowledge{}, nil, true, "default-fixture", 50)
	cmd := AISendCommand{AdminID: 1, ConversationID: "missing-model-chat", RequestID: "missing-model-request", Content: "safe question", ContextMode: consts.AIContextGeneral}
	if _, err := app.Send(context.Background(), cmd); err != nil {
		t.Fatal(err)
	}
	value := waitAIModelTurn(t, app, cmd)
	if value.Messages[1].Status != consts.AIStatusFailed || !strings.Contains(value.Messages[1].Content, "暂时不可用") {
		t.Fatal("missing model was not reported")
	}
	waitAIFailureFeedbackWorker(t, app)
	if repeated, err := app.Send(context.Background(), cmd); err != nil || repeated == nil || len(repeated.Messages) != 2 || repeated.Messages[1].Content != value.Messages[1].Content {
		t.Fatalf("missing model receipt was not retained: %v", err)
	}
	overview, err := app.Overview(context.Background(), 1)
	if err != nil || overview == nil || overview.Used != 1 {
		t.Fatalf("missing model failure changed quota: %+v %v", overview, err)
	}
}
