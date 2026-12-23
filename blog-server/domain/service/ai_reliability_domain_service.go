package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"context"
	"errors"
	"net"
)

// IsRetryableModelError 判断上游模型错误是否属于瞬时传输/服务端故障（适合安全重试或跨通道切换）。
// 请求参数错误、截断或内容拦截不重试，避免无意义放大上游压力。
func (s *AIDomainService) IsRetryableModelError(err error) bool {
	if err == nil {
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

// BuildModelAttemptPlan 按请求通道优先、其余健康已配置通道顺序兜底生成有序尝试计划。
// 仅选择服务端已白名单配置的通道，绝不接受外部任意模型名。
func (s *AIDomainService) BuildModelAttemptPlan(requestedKey string, available []do.AIModelOption) []string {
	availableSet := make(map[string]bool, len(available))
	for _, opt := range available {
		if opt.ID != "" {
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
	// 确定性备用优先级：优先 CC，其次 default，最后 gemini，避免随机抖动。
	for _, cand := range []string{consts.AIModelCC, consts.AIModelDefault, consts.AIModelGemini} {
		if cand == primary || !availableSet[cand] {
			continue
		}
		plan = append(plan, cand)
	}
	return plan
}
