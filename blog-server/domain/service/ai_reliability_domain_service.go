package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"io"
	"net"
)

// IsRetryableModelError 判断上游模型错误是否属于瞬时传输/服务端故障（适合安全重试或跨通道切换）。
// 请求参数错误、截断或内容拦截不重试，避免无意义放大上游压力。
func (s *AIDomainService) IsRetryableModelError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var modelErr *repo.AIModelError
	if errors.As(err, &modelErr) && modelErr != nil {
		switch modelErr.Kind {
		case repo.AIModelErrorTimeout, repo.AIModelErrorConnection, repo.AIModelErrorResponseRead:
			return true
		case repo.AIModelErrorHTTP:
			switch modelErr.HTTPStatus {
			case 429, 500, 502, 503, 504:
				return true
			}
		}
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr net.Error
	return errors.As(err, &netErr)
}

// IsModelChannelFailure 区分模型通道故障与请求内容拒绝，不判断网站管理员权限。
// 明确的上游 HTTP 401 可归类为通道认证失败。HTTP 403 缺少结构化拒绝原因，
// 保守停止；内容拦截、协议异常、参数错误与响应过限也不标记故障或尝试绕过拒绝。
func (s *AIDomainService) IsModelChannelFailure(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if s.IsRetryableModelError(err) {
		return true
	}
	var modelErr *repo.AIModelError
	return errors.As(err, &modelErr) && modelErr != nil &&
		(modelErr.Kind == repo.AIModelErrorModelUnavailable ||
			(modelErr.Kind == repo.AIModelErrorHTTP && modelErr.HTTPStatus == 401))
}

// CanFallbackModelError 只允许通道故障降级；App 还必须确认本轮没有正文且未被用户取消。
func (s *AIDomainService) CanFallbackModelError(err error) bool {
	return s.IsModelChannelFailure(err)
}

// KeepPrimaryModelFailure 在备用返回完全未分类错误时保留已知主通道故障诊断。
// 这里只选择失败反馈，不授予继续降级权限；App 必须停止该备用调用后的尝试。
// 明确的模型拒绝、业务错误、取消及传输错误均保留各自结果，不被主错误覆盖。
func (s *AIDomainService) KeepPrimaryModelFailure(primaryErr, fallbackErr error) bool {
	if !s.CanFallbackModelError(primaryErr) || fallbackErr == nil {
		return false
	}
	if errors.Is(fallbackErr, context.Canceled) || errors.Is(fallbackErr, context.DeadlineExceeded) ||
		errors.Is(fallbackErr, io.EOF) || errors.Is(fallbackErr, io.ErrUnexpectedEOF) {
		return false
	}
	var modelErr *repo.AIModelError
	if errors.As(fallbackErr, &modelErr) {
		return false
	}
	var errno common.Errno
	var errnoPointer *common.Errno
	if errors.As(fallbackErr, &errno) || errors.As(fallbackErr, &errnoPointer) {
		return false
	}
	var netErr net.Error
	return !errors.As(fallbackErr, &netErr)
}

// IsKnownModelKey 限定健康缓存和调用计划为四个服务端模型通道。
func (s *AIDomainService) IsKnownModelKey(key string) bool {
	switch key {
	case consts.AIModelDefault, consts.AIModelSol, consts.AIModelCC, consts.AIModelGemini:
		return true
	}
	return false
}

// BuildModelAttemptPlan 按请求通道优先、其余健康已配置通道顺序兜底生成有序尝试计划。
// 仅选择服务端已白名单配置的通道，绝不接受外部任意模型名。
func (s *AIDomainService) BuildModelAttemptPlan(requestedKey string, available []do.AIModelOption) []string {
	availableSet := make(map[string]bool, consts.AIModelHealthChannelCount)
	for _, opt := range available {
		if s.IsKnownModelKey(opt.ID) || (aiRegisteredModelID.MatchString(opt.ID) && opt.Name != "" && opt.Model != "") {
			availableSet[opt.ID] = true
		}
	}
	primary := requestedKey
	if primary == "" {
		primary = consts.AIModelDefault
	}
	plan := make([]string, 0, len(availableSet))
	if availableSet[primary] {
		plan = append(plan, primary)
	}
	// 优先独立 Sol 备用，再按 CC、default、Neon 的固定顺序，避免 map 顺序抖动。
	for _, cand := range []string{consts.AIModelSol, consts.AIModelCC, consts.AIModelDefault, consts.AIModelGemini} {
		if cand == primary || !availableSet[cand] {
			continue
		}
		plan = append(plan, cand)
	}
	for _, option := range available {
		if option.ID == primary || s.IsKnownModelKey(option.ID) || !availableSet[option.ID] {
			continue
		}
		plan = append(plan, option.ID)
		delete(availableSet, option.ID)
	}
	return plan
}
