package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
	"time"
)

func TestAIModelHealthFailureCooldownAndRecovery(t *testing.T) {
	domain := &AIDomainService{}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	state := do.AIModelHealth{}
	if !domain.ModelHealthAvailable(state, now) || domain.ModelHealthFirstTextTimeout(state) != 40*time.Second {
		t.Fatal("a new channel must be available with the healthy first-text budget")
	}
	wantCooldowns := []time.Duration{0, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 4 * time.Minute}
	for i, cooldown := range wantCooldowns {
		state = domain.ModelHealthAfterFailure(state, now)
		wantFailures := uint8(min(i+1, consts.AIModelHealthMaxFailures))
		if state.ConsecutiveFailures != wantFailures {
			t.Fatalf("failure %d: count=%d, want %d", i+1, state.ConsecutiveFailures, wantFailures)
		}
		if domain.ModelHealthFirstTextTimeout(state) != 10*time.Second {
			t.Fatalf("failure %d: a suspect channel must use a short first-text budget", i+1)
		}
		if cooldown == 0 {
			if !state.CooldownUntil.IsZero() || !domain.ModelHealthAvailable(state, now) {
				t.Fatal("the first failure must not open a cooldown")
			}
			continue
		}
		if !state.CooldownUntil.Equal(now.Add(cooldown)) {
			t.Fatalf("failure %d: deadline=%v, want %v", i+1, state.CooldownUntil, now.Add(cooldown))
		}
		if domain.ModelHealthAvailable(state, state.CooldownUntil.Add(-time.Nanosecond)) {
			t.Fatalf("failure %d: a cooling channel became available early", i+1)
		}
		if !domain.ModelHealthAvailable(state, state.CooldownUntil) {
			t.Fatalf("failure %d: the exact deadline must permit a probe", i+1)
		}
		// 下一个故障模拟冷却到期后由新问答触发的探测失败，不使用真实等待。
		now = state.CooldownUntil
	}
	state = domain.ModelHealthAfterSuccess()
	if state != (do.AIModelHealth{}) || !domain.ModelHealthAvailable(state, now) || domain.ModelHealthFirstTextTimeout(state) != 40*time.Second {
		t.Fatal("a successful probe must clear failures and cooldown")
	}
	state = domain.ModelHealthAfterFailure(state, now)
	if state.ConsecutiveFailures != 1 || !state.CooldownUntil.IsZero() {
		t.Fatal("a failure after success must start a new failure sequence")
	}
}

func TestAIModelHealthMalformedFailureCountRemainsBounded(t *testing.T) {
	domain := &AIDomainService{}
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	state := domain.ModelHealthAfterFailure(do.AIModelHealth{ConsecutiveFailures: 255}, now)
	if state.ConsecutiveFailures != consts.AIModelHealthMaxFailures || !state.CooldownUntil.Equal(now.Add(4*time.Minute)) {
		t.Fatalf("unexpected bounded health state: %+v", state)
	}
}
