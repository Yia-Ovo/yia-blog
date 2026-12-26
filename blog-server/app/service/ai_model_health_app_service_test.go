package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type modelHealthTestClock struct {
	mu     sync.Mutex
	value  time.Time
	timers []*modelHealthTestTimer
}

type modelHealthTestTimer struct {
	clock   *modelHealthTestClock
	at      time.Time
	fn      func()
	stopped bool
	fired   bool
}

func newModelHealthTestClock() *modelHealthTestClock {
	return &modelHealthTestClock{value: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)}
}

func (c *modelHealthTestClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.value
}

func (c *modelHealthTestClock) afterFunc(d time.Duration, fn func()) aiModelTimer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &modelHealthTestTimer{clock: c, at: c.value.Add(d), fn: fn}
	c.timers = append(c.timers, timer)
	return timer
}

func (c *modelHealthTestClock) advance(d time.Duration) {
	c.mu.Lock()
	c.value = c.value.Add(d)
	var due []func()
	for _, timer := range c.timers {
		if !timer.stopped && !timer.fired && !c.value.Before(timer.at) {
			timer.fired = true
			due = append(due, timer.fn)
		}
	}
	c.mu.Unlock()
	for _, fn := range due {
		fn()
	}
}

func (timer *modelHealthTestTimer) Stop() bool {
	timer.clock.mu.Lock()
	defer timer.clock.mu.Unlock()
	wasActive := !timer.stopped && !timer.fired
	timer.stopped = true
	return wasActive
}

type modelHealthRecordingHub struct {
	mu     sync.Mutex
	events []do.AIStreamEvent
}

func (*modelHealthRecordingHub) Subscribe(uint64, string) (repo.AIStreamSubscription, do.AIStreamSnapshot, error) {
	return nil, do.AIStreamSnapshot{}, nil
}
func (*modelHealthRecordingHub) Start(uint64, string, string, string)                 {}
func (*modelHealthRecordingHub) Finish(uint64, string, string, string, bool, string)  {}
func (*modelHealthRecordingHub) PublishStatus(uint64, string, string, string, string) {}
func (h *modelHealthRecordingHub) PublishDelta(_ uint64, conversationID, requestID, key, delta string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, do.AIStreamEvent{ConversationID: conversationID, RequestID: requestID, ModelKey: key, Delta: delta})
}

func (h *modelHealthRecordingHub) deltas() []do.AIStreamEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]do.AIStreamEvent(nil), h.events...)
}

func newModelHealthTestApp(clock *modelHealthTestClock) *AIAppService {
	domain := &domainservice.AIDomainService{}
	app := NewAIAppService(domain, nil, nil, nil, true, "fixture", 10)
	app.modelHealth = newAIModelHealthCache(domain, clock.now)
	app.modelHealth.afterFunc = clock.afterFunc
	return app
}

func modelHealthSuccessProvider(answer string) *scriptStreamingProvider {
	return &scriptStreamingProvider{handler: func(_ int, _ context.Context, onDelta func(string)) (string, error) {
		onDelta(answer)
		return answer, nil
	}}
}

func modelHealthSnapshot(cache *aiModelHealthCache, key string) aiModelHealthEntry {
	index, _ := aiModelHealthIndex(key)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return cache.entries[index]
}

func modelHealthOpen(t *testing.T, cache *aiModelHealthCache, key string) {
	t.Helper()
	for i := 0; i < 2; i++ {
		lease, ok := cache.acquire(key)
		if !ok {
			t.Fatal("expected available channel before threshold")
		}
		cache.finish(lease, aiModelHealthFailure)
	}
}

type modelHealthResult struct {
	answer  string
	key     string
	emitted bool
	err     error
}

func modelHealthGenerate(app *AIAppService, ctx context.Context, primary string) modelHealthResult {
	answer, key, emitted, err := app.generateModelReply(ctx, 1, "same-conversation", "same-request", primary, "same-instructions", []do.AIModelMessage{{Role: consts.AIRoleUser, Content: "本轮问题"}})
	return modelHealthResult{answer, key, emitted, err}
}

func modelHealthWait[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for synthetic provider")
		var zero T
		return zero
	}
}

func TestAIModelHealthCooldownSkipsAndSuccessRestores(t *testing.T) {
	clock := newModelHealthTestClock()
	app := newModelHealthTestApp(clock)
	neon := &scriptStreamingProvider{handler: func(attempt int, _ context.Context, delta func(string)) (string, error) {
		if attempt <= 2 {
			return "", &repo.AIModelError{Kind: repo.AIModelErrorTimeout}
		}
		delta("恢复")
		return "恢复", nil
	}}
	sol := modelHealthSuccessProvider("Sol答复")
	app.ConfigureGemini(neon, "neon")
	app.solProvider = sol
	for i := 0; i < 3; i++ {
		got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini)
		if got.err != nil || got.key != consts.AIModelSol || got.answer != "Sol答复" {
			t.Fatalf("request %d: %+v", i, got)
		}
	}
	if neon.count() != 2 || sol.count() != 3 {
		t.Fatalf("cooldown made extra calls: neon=%d sol=%d", neon.count(), sol.count())
	}
	clock.advance(30 * time.Second)
	got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini)
	if got.err != nil || got.key != consts.AIModelGemini || got.answer != "恢复" {
		t.Fatalf("recovery: %+v", got)
	}
	state := modelHealthSnapshot(app.modelHealth, consts.AIModelGemini)
	if state.state.ConsecutiveFailures != 0 || !state.state.CooldownUntil.IsZero() || state.probe != 0 {
		t.Fatalf("success did not clear health: %+v", state)
	}
	lease, ok := app.modelHealth.acquire(consts.AIModelGemini)
	if !ok || lease.timeout != 40*time.Second {
		t.Fatalf("normal first-text budget not restored: %+v %v", lease, ok)
	}
}

func TestAIModelHealthConcurrentHalfOpenUsesOnlyOneProbe(t *testing.T) {
	clock := newModelHealthTestClock()
	app := newModelHealthTestApp(clock)
	modelHealthOpen(t, app.modelHealth, consts.AIModelGemini)
	clock.advance(30 * time.Second)
	entered, release := make(chan struct{}), make(chan struct{})
	var enterOnce sync.Once
	app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, ctx context.Context, _ func(string)) (string, error) {
		enterOnce.Do(func() { close(entered) })
		select {
		case <-release:
			return "", &repo.AIModelError{Kind: repo.AIModelErrorConnection}
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}}
	sol := modelHealthSuccessProvider("备用")
	app.solProvider = sol
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan modelHealthResult, 1)
	go func() { done <- modelHealthGenerate(app, ctx, consts.AIModelGemini) }()
	modelHealthWait(t, entered)
	var wg sync.WaitGroup
	results := make(chan modelHealthResult, 32)
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- modelHealthGenerate(app, ctx, consts.AIModelGemini)
		}()
	}
	finished := make(chan struct{})
	go func() {
		wg.Wait()
		close(finished)
	}()
	modelHealthWait(t, finished)
	close(results)
	for got := range results {
		if got.err != nil || got.key != consts.AIModelSol {
			t.Fatalf("request blocked by probe: %+v", got)
		}
	}
	close(release)
	if got := modelHealthWait(t, done); got.err != nil || got.key != consts.AIModelSol {
		t.Fatalf("failed probe did not fallback: %+v", got)
	}
	if app.geminiProvider.(*scriptStreamingProvider).count() != 1 {
		t.Fatal("concurrent requests made multiple recovery probes")
	}
	state := modelHealthSnapshot(app.modelHealth, consts.AIModelGemini)
	if state.state.ConsecutiveFailures != 3 || !state.state.CooldownUntil.Equal(clock.now().Add(time.Minute)) || state.probe != 0 {
		t.Fatalf("failed probe did not extend cooldown: %+v", state)
	}
}

func TestAIModelHealthFirstTextBudgetIgnoresEmptyFramesAndBlocksLateDelta(t *testing.T) {
	clock := newModelHealthTestClock()
	app := newModelHealthTestApp(clock)
	hub := &modelHealthRecordingHub{}
	app.ConfigureStreamHub(hub)
	entered := make(chan struct{}, 2)
	app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, ctx context.Context, delta func(string)) (string, error) {
		delta("")
		delta("   \n")
		entered <- struct{}{}
		<-ctx.Done()
		delta("已取消通道的迟到正文")
		return "", ctx.Err()
	}}
	app.solProvider = modelHealthSuccessProvider("有效正文")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, budget := range []time.Duration{40 * time.Second, 10 * time.Second} {
		done := make(chan modelHealthResult, 1)
		go func() { done <- modelHealthGenerate(app, ctx, consts.AIModelGemini) }()
		modelHealthWait(t, entered)
		clock.advance(budget - time.Second)
		select {
		case got := <-done:
			t.Fatalf("expired before first-text budget: %+v", got)
		default:
		}
		clock.advance(time.Second)
		if got := modelHealthWait(t, done); got.err != nil || got.key != consts.AIModelSol || !got.emitted {
			t.Fatalf("did not fallback on first-text timeout: %+v", got)
		}
	}
	for _, event := range hub.deltas() {
		if event.ModelKey != consts.AIModelSol || event.Delta != "有效正文" || event.ConversationID != "same-conversation" || event.RequestID != "same-request" {
			t.Fatalf("late delta or request identity escaped gate: %+v", event)
		}
	}
	if len(hub.deltas()) != 2 {
		t.Fatal("expected only the two Sol answers")
	}
}

func TestAIModelHealthFirstBodyKeepsLongBudgetAndPartialFailureStopsFallback(t *testing.T) {
	t.Run("first body stops only the first-text timer", func(t *testing.T) {
		clock := newModelHealthTestClock()
		app := newModelHealthTestApp(clock)
		entered, release := make(chan struct{}), make(chan struct{})
		app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, ctx context.Context, delta func(string)) (string, error) {
			delta("首段")
			close(entered)
			select {
			case <-release:
				delta("后段")
				return "首段后段", nil
			case <-ctx.Done():
				return "首段", ctx.Err()
			}
		}}
		app.solProvider = modelHealthSuccessProvider("不能混入")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		done := make(chan modelHealthResult, 1)
		go func() { done <- modelHealthGenerate(app, ctx, consts.AIModelGemini) }()
		modelHealthWait(t, entered)
		clock.advance(100 * time.Second)
		close(release)
		if got := modelHealthWait(t, done); got.err != nil || got.answer != "首段后段" || got.key != consts.AIModelGemini {
			t.Fatalf("first-text budget killed long answer: %+v", got)
		}
		if app.solProvider.(*scriptStreamingProvider).count() != 0 {
			t.Fatal("long answer switched provider")
		}
	})
	t.Run("partial output does not mix providers", func(t *testing.T) {
		app := newModelHealthTestApp(newModelHealthTestClock())
		app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, _ context.Context, delta func(string)) (string, error) {
			delta("已经显示")
			return "已经显示", &repo.AIModelError{Kind: repo.AIModelErrorResponseRead}
		}}
		app.solProvider = modelHealthSuccessProvider("不能混入")
		got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini)
		if got.err == nil || !got.emitted || got.key != consts.AIModelGemini || app.solProvider.(*scriptStreamingProvider).count() != 0 {
			t.Fatalf("partial output switched provider: %+v", got)
		}
	})
}

func TestAIModelHealthCancellationReleasesProbeWithoutFailure(t *testing.T) {
	clock := newModelHealthTestClock()
	app := newModelHealthTestApp(clock)
	modelHealthOpen(t, app.modelHealth, consts.AIModelGemini)
	clock.advance(30 * time.Second)
	entered := make(chan struct{})
	app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, ctx context.Context, delta func(string)) (string, error) {
		close(entered)
		<-ctx.Done()
		delta("取消后的正文")
		return "", ctx.Err()
	}}
	app.solProvider = modelHealthSuccessProvider("不应调用")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan modelHealthResult, 1)
	go func() { done <- modelHealthGenerate(app, ctx, consts.AIModelGemini) }()
	modelHealthWait(t, entered)
	cancel()
	got := modelHealthWait(t, done)
	if !errors.Is(got.err, context.Canceled) || got.emitted || app.solProvider.(*scriptStreamingProvider).count() != 0 {
		t.Fatalf("cancelled request retried or emitted: %+v", got)
	}
	state := modelHealthSnapshot(app.modelHealth, consts.AIModelGemini)
	if state.probe != 0 || state.state.ConsecutiveFailures != 2 || !state.state.CooldownUntil.Equal(clock.now()) {
		t.Fatalf("cancellation counted failure or kept lease: %+v", state)
	}
	lease, ok := app.modelHealth.acquire(consts.AIModelGemini)
	if !ok || lease.probe == 0 {
		t.Fatal("new question could not acquire cancelled probe")
	}
	app.modelHealth.finish(lease, aiModelHealthNeutral)
}

func TestAIModelHealthRejectsFallbackOnEveryChannel(t *testing.T) {
	for _, failure := range []*repo.AIModelError{
		{Kind: repo.AIModelErrorHTTP, HTTPStatus: 403},
		{Kind: repo.AIModelErrorInvalidRequest},
		{Kind: repo.AIModelErrorInvalidResponse},
		{Kind: repo.AIModelErrorResponseLimit},
	} {
		t.Run(failure.Error(), func(t *testing.T) {
			app := newModelHealthTestApp(newModelHealthTestClock())
			app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
				return "", &repo.AIModelError{Kind: repo.AIModelErrorTimeout}
			}}
			app.solProvider = &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
				return "", failure
			}}
			cc := modelHealthSuccessProvider("不能绕过拒绝")
			app.ccProvider = cc
			got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini)
			if got.err != failure || got.key != consts.AIModelSol || cc.count() != 0 {
				t.Fatalf("secondary refusal bypassed: %+v cc=%d", got, cc.count())
			}
			if state := modelHealthSnapshot(app.modelHealth, consts.AIModelSol); state.state.ConsecutiveFailures != 0 {
				t.Fatalf("refusal counted as channel failure: %+v", state)
			}
		})
	}
}

func TestAIModelHealthOpaqueFallbackStopsAndPreservesPrimaryFailure(t *testing.T) {
	for _, primaryFailure := range []*repo.AIModelError{
		{Kind: repo.AIModelErrorTimeout},
		{Kind: repo.AIModelErrorConnection},
		{Kind: repo.AIModelErrorHTTP, HTTPStatus: 429},
		{Kind: repo.AIModelErrorHTTP, HTTPStatus: 503},
		{Kind: repo.AIModelErrorResponseRead},
		{Kind: repo.AIModelErrorHTTP, HTTPStatus: 401},
	} {
		t.Run(primaryFailure.Error(), func(t *testing.T) {
			app := newModelHealthTestApp(newModelHealthTestClock())
			primary := &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
				return "", primaryFailure
			}}
			fallback := &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
				return "", errors.New("unclassified fallback failure")
			}}
			unused := modelHealthSuccessProvider("不能继续尝试")
			app.geminiProvider, app.solProvider, app.ccProvider = primary, fallback, unused
			got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini)
			if got.err != primaryFailure || got.emitted || primary.count() != 1 || fallback.count() != 1 || unused.count() != 0 {
				t.Fatalf("opaque failure changed diagnosis or continued fallback: %+v primary=%d fallback=%d unused=%d", got, primary.count(), fallback.count(), unused.count())
			}
			if state := modelHealthSnapshot(app.modelHealth, consts.AIModelSol); state.state.ConsecutiveFailures != 0 {
				t.Fatalf("opaque failure marked channel unhealthy: %+v", state)
			}
		})
	}
}

func TestAIModelHealthUpstreamAuthFailureAndPrimaryRefusalStayDistinct(t *testing.T) {
	for _, status := range []int{401, 403} {
		app := newModelHealthTestApp(newModelHealthTestClock())
		failure := &repo.AIModelError{Kind: repo.AIModelErrorHTTP, HTTPStatus: status}
		app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
			return "", failure
		}}
		sol := modelHealthSuccessProvider("独立通道")
		app.solProvider = sol
		got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini)
		state := modelHealthSnapshot(app.modelHealth, consts.AIModelGemini)
		if status == 401 {
			if got.err != nil || got.key != consts.AIModelSol || sol.count() != 1 || state.state.ConsecutiveFailures != 1 {
				t.Fatalf("upstream authentication failure did not use healthy channel: %+v %+v", got, state)
			}
		} else if got.err != failure || got.key != consts.AIModelGemini || sol.count() != 0 || state.state.ConsecutiveFailures != 0 {
			t.Fatalf("primary HTTP403 refusal was bypassed: %+v %+v", got, state)
		}
	}
}

func TestAIModelHealthTimerCannotRelabelExplicitRefusal(t *testing.T) {
	for _, refusal := range []*repo.AIModelError{
		{Kind: repo.AIModelErrorHTTP, HTTPStatus: 403},
		{Kind: repo.AIModelErrorInvalidRequest},
		{Kind: repo.AIModelErrorInvalidResponse},
		{Kind: repo.AIModelErrorResponseLimit},
	} {
		t.Run(refusal.Error(), func(t *testing.T) {
			clock := newModelHealthTestClock()
			app := newModelHealthTestApp(clock)
			app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, _ context.Context, _ func(string)) (string, error) {
				// 精确模拟定时器先触发，而 Provider 紧接着返回明确拒绝。
				clock.advance(40 * time.Second)
				return "", refusal
			}}
			sol := modelHealthSuccessProvider("不能绕过拒绝")
			app.solProvider = sol
			got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini)
			if got.err != refusal || sol.count() != 0 || got.emitted {
				t.Fatalf("timer relabeled explicit refusal: %+v calls=%d", got, sol.count())
			}
			if state := modelHealthSnapshot(app.modelHealth, consts.AIModelGemini); state.state.ConsecutiveFailures != 0 {
				t.Fatalf("timer counted refusal as channel failure: %+v", state)
			}
		})
	}
}

func TestAIModelHealthLateCallbackAfterReturnCannotPolluteFallback(t *testing.T) {
	app := newModelHealthTestApp(newModelHealthTestClock())
	hub := &modelHealthRecordingHub{}
	app.ConfigureStreamHub(hub)
	var late func(string)
	app.geminiProvider = &scriptStreamingProvider{handler: func(_ int, _ context.Context, delta func(string)) (string, error) {
		late = delta
		return "", &repo.AIModelError{Kind: repo.AIModelErrorTimeout}
	}}
	app.solProvider = &scriptStreamingProvider{handler: func(_ int, _ context.Context, delta func(string)) (string, error) {
		late("备用开始时旧通道迟到")
		delta("新通道正文")
		return "新通道正文", nil
	}}
	if got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini); got.err != nil || got.key != consts.AIModelSol {
		t.Fatalf("fallback failed: %+v", got)
	}
	late("整个请求结束后的迟到正文")
	events := hub.deltas()
	if len(events) != 1 || events[0].ModelKey != consts.AIModelSol || events[0].Delta != "新通道正文" {
		t.Fatalf("late callbacks leaked: %+v", events)
	}
}

type modelHealthContextProvider struct {
	instructions string
	messages     []do.AIModelMessage
}

func (p *modelHealthContextProvider) Reply(_ context.Context, instructions string, messages []do.AIModelMessage) (string, error) {
	p.instructions = instructions
	p.messages = messages
	return "同一问题的答复", nil
}

func TestAIModelHealthNilPrimaryFallsBackWithOriginalContext(t *testing.T) {
	app := newModelHealthTestApp(newModelHealthTestClock())
	sol := &modelHealthContextProvider{}
	app.solProvider = sol
	got := modelHealthGenerate(app, context.Background(), consts.AIModelDefault)
	if got.err != nil || !got.emitted || got.key != consts.AIModelSol || sol.instructions != "same-instructions" || len(sol.messages) != 1 || sol.messages[0].Content != "本轮问题" {
		t.Fatalf("nil primary lost fallback/context: %+v provider=%+v", got, sol)
	}
	app.solProvider = nil
	if got := modelHealthGenerate(app, context.Background(), consts.AIModelDefault); !errors.Is(got.err, errAIModelUnavailable) {
		t.Fatalf("empty configuration: %+v", got)
	}
}

func TestAIModelHealthStaleCompletionCannotClearNewCooldown(t *testing.T) {
	clock := newModelHealthTestClock()
	cache := newAIModelHealthCache(&domainservice.AIDomainService{}, clock.now)
	old, _ := cache.acquire(consts.AIModelGemini)
	first, _ := cache.acquire(consts.AIModelGemini)
	second, _ := cache.acquire(consts.AIModelGemini)
	cache.finish(first, aiModelHealthFailure)
	cache.finish(second, aiModelHealthFailure)
	cache.finish(old, aiModelHealthSuccess)
	if state := modelHealthSnapshot(cache, consts.AIModelGemini); state.state.ConsecutiveFailures != 2 {
		t.Fatalf("stale success cleared open circuit: %+v", state)
	}
	clock.advance(30 * time.Second)
	probe, ok := cache.acquire(consts.AIModelGemini)
	if !ok {
		t.Fatal("expected recovery probe")
	}
	cache.finish(probe, aiModelHealthFailure)
	cache.finish(probe, aiModelHealthSuccess)
	if state := modelHealthSnapshot(cache, consts.AIModelGemini); state.state.ConsecutiveFailures != 3 || !state.state.CooldownUntil.Equal(clock.now().Add(time.Minute)) {
		t.Fatalf("old probe completion cleared next cooldown: %+v", state)
	}
}

func TestAIModelHealthAllCoolingMakesNoUpstreamCall(t *testing.T) {
	clock := newModelHealthTestClock()
	app := newModelHealthTestApp(clock)
	provider := modelHealthSuccessProvider("不应调用")
	app.geminiProvider, app.solProvider = provider, provider
	modelHealthOpen(t, app.modelHealth, consts.AIModelGemini)
	modelHealthOpen(t, app.modelHealth, consts.AIModelSol)
	got := modelHealthGenerate(app, context.Background(), consts.AIModelGemini)
	if got.err == nil || !app.domain.IsRetryableModelError(got.err) || got.emitted || provider.count() != 0 {
		t.Fatalf("cooling channels were called: %+v calls=%d", got, provider.count())
	}
}
