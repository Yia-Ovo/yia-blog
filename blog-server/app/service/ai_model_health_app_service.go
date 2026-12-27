package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domainservice "blog-server/domain/service"
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

type aiModelTimer interface {
	Stop() bool
}

type aiModelHealthEntry struct {
	state do.AIModelHealth
	epoch uint64
	probe uint64
}

// aiModelHealthCache 只保存有界服务器云通道状态，不保存用户内容或 CLI 任务。
// 冷却结束后由新问答领取单个探测租约；没有后台空闲探测。
type aiModelHealthCache struct {
	mu         sync.Mutex
	domain     *domainservice.AIDomainService
	now        func() time.Time
	afterFunc  func(time.Duration, func()) aiModelTimer
	entries    [consts.AIModelHealthMaxChannels]aiModelHealthEntry
	additional map[string]int
	nextProbe  uint64
}

type aiModelHealthLease struct {
	index   int
	epoch   uint64
	probe   uint64
	timeout time.Duration
}

type aiModelHealthOutcome uint8

const (
	aiModelHealthNeutral aiModelHealthOutcome = iota
	aiModelHealthSuccess
	aiModelHealthFailure
)

func newAIModelHealthCache(domain *domainservice.AIDomainService, now func() time.Time) *aiModelHealthCache {
	if now == nil {
		now = time.Now
	}
	return &aiModelHealthCache{domain: domain, now: now, afterFunc: func(d time.Duration, fn func()) aiModelTimer {
		return time.AfterFunc(d, fn)
	}}
}

func (s *AIAppService) getModelHealthCache() *aiModelHealthCache {
	s.modelHealthMu.Lock()
	defer s.modelHealthMu.Unlock()
	if s.modelHealth == nil {
		s.modelHealth = newAIModelHealthCache(s.domain, time.Now)
	}
	return s.modelHealth
}

func aiModelHealthIndex(key string) (int, bool) {
	switch key {
	case consts.AIModelDefault:
		return 0, true
	case consts.AIModelSol:
		return 1, true
	case consts.AIModelCC:
		return 2, true
	case consts.AIModelGemini:
		return 3, true
	default:
		return 0, false
	}
}

func (c *aiModelHealthCache) acquire(key string) (aiModelHealthLease, bool) {
	index, known := aiModelHealthIndex(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !known {
		var exists bool
		index, exists = c.additional[key]
		if !exists {
			if key == "" || len(c.additional) >= consts.AIModelHealthMaxChannels-consts.AIModelHealthChannelCount {
				return aiModelHealthLease{}, false
			}
			if c.additional == nil {
				c.additional = map[string]int{}
			}
			index = consts.AIModelHealthChannelCount + len(c.additional)
			c.additional[key] = index
		}
	}
	entry := &c.entries[index]
	if !c.domain.ModelHealthAvailable(entry.state, c.now()) || entry.probe != 0 {
		return aiModelHealthLease{}, false
	}
	lease := aiModelHealthLease{index: index, epoch: entry.epoch, timeout: c.domain.ModelHealthFirstTextTimeout(entry.state)}
	if !entry.state.CooldownUntil.IsZero() {
		c.nextProbe++
		if c.nextProbe == 0 {
			c.nextProbe++
		}
		entry.probe = c.nextProbe
		lease.probe = entry.probe
	}
	return lease, true
}

func (c *aiModelHealthCache) finish(lease aiModelHealthLease, outcome aiModelHealthOutcome) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry := &c.entries[lease.index]
	if entry.epoch != lease.epoch || (lease.probe != 0 && entry.probe != lease.probe) {
		return
	}
	if lease.probe != 0 {
		entry.probe = 0
	}
	switch outcome {
	case aiModelHealthSuccess:
		entry.state = c.domain.ModelHealthAfterSuccess()
		entry.epoch++ // 恢复后的旧请求回执不能重新打开故障状态。
	case aiModelHealthFailure:
		entry.state = c.domain.ModelHealthAfterFailure(entry.state, c.now())
		if !entry.state.CooldownUntil.IsZero() {
			entry.epoch++ // 开路前在途请求不能解除新冷却。
		}
	}
}

// aiModelTextGate 串行裁定首正文、超时和回调结束；跨通道前先封闭旧回调。
type aiModelTextGate struct {
	mu       sync.Mutex
	active   bool
	emitted  bool
	timedOut bool
	timer    aiModelTimer
}

func (g *aiModelTextGate) delta(ctx context.Context, delta string, publish func(string)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.active || ctx.Err() != nil || delta == "" {
		return
	}
	// 空白帧不能满足首正文预算，也不能先污染备用通道的实时回答。
	if !g.emitted && strings.TrimSpace(delta) == "" {
		return
	}
	if !g.emitted {
		g.emitted = true
		if g.timer != nil {
			g.timer.Stop()
		}
	}
	publish(delta)
}

func (g *aiModelTextGate) expire(cancel context.CancelFunc) {
	g.mu.Lock()
	if !g.active || g.emitted {
		g.mu.Unlock()
		return
	}
	g.timedOut = true
	g.active = false
	g.mu.Unlock()
	cancel()
}

func (g *aiModelTextGate) close() (emitted, timedOut bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.active = false
	if g.timer != nil {
		g.timer.Stop()
	}
	return g.emitted, g.timedOut
}

// callHealthyModel 派生单次 HTTP 调用的取消上下文；首正文之后沿用父生成总预算。
// Provider 在当前协程执行，取消后由受控 HTTP 实现退出，不创建失控的后台重放任务。
func (s *AIAppService) callHealthyModel(
	ctx context.Context, cache *aiModelHealthCache, lease aiModelHealthLease,
	target repo.AIModelRepo, key string, adminID uint64,
	conversationID, requestID, instructions string, messages []do.AIModelMessage,
) (answer string, emitted bool, err error) {
	defer cache.finish(lease, aiModelHealthNeutral)
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	gate := &aiModelTextGate{active: true}
	defer gate.close()
	timer := cache.afterFunc(lease.timeout, func() { gate.expire(cancel) })
	gate.mu.Lock()
	gate.timer = timer
	gate.mu.Unlock()
	publish := func(delta string) {
		if s.streamHub != nil {
			s.streamHub.PublishDelta(adminID, conversationID, requestID, key, delta)
		}
	}
	if streamer, ok := target.(repo.AIStreamingModelRepo); ok {
		answer, err = streamer.ReplyStream(callCtx, instructions, messages, func(delta string) {
			gate.delta(callCtx, delta, publish)
		})
	} else {
		answer, err = target.Reply(callCtx, instructions, messages)
	}
	if err == nil && strings.TrimSpace(answer) != "" {
		// 非流式通道及未回调正文的兼容实现也经过同一门禁。
		gate.mu.Lock()
		hasDelta := gate.emitted
		gate.mu.Unlock()
		if !hasDelta {
			gate.delta(callCtx, answer, publish)
		}
	}
	emitted, timedOut := gate.close()
	if ctx.Err() != nil {
		return answer, emitted, ctx.Err()
	}
	if timedOut && s.modelFirstTextTimeoutReplaces(err) {
		err = &repo.AIModelError{Kind: repo.AIModelErrorTimeout}
	} else if err == nil && !emitted {
		err = &repo.AIModelError{Kind: repo.AIModelErrorInvalidResponse}
	}
	if err == nil {
		cache.finish(lease, aiModelHealthSuccess)
	} else if s.domain.IsModelChannelFailure(err) {
		cache.finish(lease, aiModelHealthFailure)
	}
	return answer, emitted, err
}

// modelFirstTextTimeoutReplaces 只转换首正文取消造成的传输结果，保留明确内容拒绝。
// 定时器与 HTTP403/参数/内容错误同时返回时，不能把拒绝改写成可降级超时。
func (s *AIAppService) modelFirstTextTimeoutReplaces(err error) bool {
	if err == nil {
		return true
	}
	var modelErr *repo.AIModelError
	if errors.As(err, &modelErr) && modelErr != nil {
		return modelErr.Kind == repo.AIModelErrorCanceled || s.domain.IsRetryableModelError(modelErr)
	}
	return errors.Is(err, context.Canceled) || s.domain.IsRetryableModelError(err)
}
