package service

import (
	"blog-server/common/consts"
	"blog-server/domain/repo"
	infrarepo "blog-server/infra/repo"
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAIModelUnavailableHTTPFallsBackAndCoolsWithoutRepeatingBadModel(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"code":"model_not_found","message":"synthetic upstream detail"}}`))
	}))
	defer server.Close()
	clock := newModelHealthTestClock()
	app := newModelHealthTestApp(clock)
	app.ConfigureCC(infrarepo.NewAIChatCompletionsRepo(server.URL, "synthetic-key", "missing-model"), "missing-model")
	sol := modelHealthSuccessProvider("Sol完整回答")
	app.ConfigureSol(sol, AISolModelName)
	for i := 0; i < 3; i++ {
		got := modelHealthGenerate(app, context.Background(), consts.AIModelCC)
		if got.err != nil || got.key != consts.AIModelSol || got.answer != "Sol完整回答" {
			t.Fatalf("known HTTP400 model fault did not fall back: %+v", got)
		}
	}
	if calls.Load() != 2 || sol.count() != 3 || modelHealthSnapshot(app.modelHealth, consts.AIModelCC).state.CooldownUntil.IsZero() {
		t.Fatal("known bad model was repeatedly called or not cooled")
	}
}

func TestAIModelUnavailableAfterPartialAnswerDoesNotSwitchProviders(t *testing.T) {
	app := newModelHealthTestApp(newModelHealthTestClock())
	primary := &scriptStreamingProvider{handler: func(_ int, _ context.Context, delta func(string)) (string, error) {
		delta("已开始的原文回答")
		return "", &repo.AIModelError{Kind: repo.AIModelErrorModelUnavailable}
	}}
	app.ConfigureCC(primary, "model")
	sol := modelHealthSuccessProvider("另一模型回答")
	app.ConfigureSol(sol, AISolModelName)
	got := modelHealthGenerate(app, context.Background(), consts.AIModelCC)
	if got.err == nil || !got.emitted || got.key != consts.AIModelCC || sol.count() != 0 || primary.count() != 1 {
		t.Fatal("partial answer was followed by another model")
	}
}
