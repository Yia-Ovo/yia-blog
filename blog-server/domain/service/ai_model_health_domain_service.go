package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"time"
)

// ModelHealthAvailable 判断冷却是否已经结束；到期后的单个探测租约由 App 原子领取。
func (s *AIDomainService) ModelHealthAvailable(state do.AIModelHealth, now time.Time) bool {
	return state.CooldownUntil.IsZero() || !now.Before(state.CooldownUntil)
}

// ModelHealthFirstTextTimeout 为首次正文保留预算；心跳和模型思考不属于正文。
func (s *AIDomainService) ModelHealthFirstTextTimeout(state do.AIModelHealth) time.Duration {
	if state.ConsecutiveFailures > 0 {
		return consts.AIModelSuspectFirstTextTimeout
	}
	return consts.AIModelHealthyFirstTextTimeout
}

// ModelHealthAfterFailure 仅接收已经分类为通道故障的结果，递增有界失败数和冷却。
// 首次失败只缩短下一次正文预算；连续第二次起依次冷却 30 秒、1 分钟、2 分钟、4 分钟。
func (s *AIDomainService) ModelHealthAfterFailure(state do.AIModelHealth, now time.Time) do.AIModelHealth {
	if state.ConsecutiveFailures < consts.AIModelHealthMaxFailures {
		state.ConsecutiveFailures++
	} else {
		state.ConsecutiveFailures = consts.AIModelHealthMaxFailures
	}
	state.CooldownUntil = time.Time{}
	if state.ConsecutiveFailures < consts.AIModelHealthFailureThreshold {
		return state
	}
	cooldown := consts.AIModelHealthCooldownBase << (state.ConsecutiveFailures - consts.AIModelHealthFailureThreshold)
	if cooldown > consts.AIModelHealthCooldownMax {
		cooldown = consts.AIModelHealthCooldownMax
	}
	state.CooldownUntil = now.Add(cooldown)
	return state
}

// ModelHealthAfterSuccess 恢复正常正文预算并清除连续故障；取消和内容拒绝不调用此转换。
func (s *AIDomainService) ModelHealthAfterSuccess() do.AIModelHealth {
	return do.AIModelHealth{}
}
