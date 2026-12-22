package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"math"
	"sort"
)

// TrafficDomainService 承载并发监测健康判定、分位数计算与管理员访问边界，不碰 HTTP/Redis/磁盘。
type TrafficDomainService struct {
	admins *AdminDomainService
}

func NewTrafficDomainService(admins *AdminDomainService) *TrafficDomainService {
	return &TrafficDomainService{admins: admins}
}

// AuthorizeAdmin 校验读取完整实时并发指标的管理员身份（启用状态）。
func (s *TrafficDomainService) AuthorizeAdmin(ctx context.Context, adminID uint64) error {
	if adminID == 0 {
		return common.LoginNotLoginErr
	}
	if s.admins == nil {
		return common.PermissionErr
	}
	admin, err := s.admins.GetAdminProfile(ctx, adminID)
	if err != nil {
		return err
	}
	if admin == nil || admin.ID != adminID || admin.Status != consts.AdminStatusEnabled {
		return common.PermissionErr
	}
	return nil
}

// BuildPublicSummary 根据真实滑动窗口快照计算公开健康状态；无样本时明确标记 idle，不伪造可用率。
func (s *TrafficDomainService) BuildPublicSummary(snap do.TrafficWindowSnapshot) do.TrafficPublicSummary {
	windowSec := snap.WindowSeconds
	if windowSec <= 0 {
		windowSec = consts.TrafficWindowSeconds
	}
	var winReq, win5xx, winShed int64
	for _, b := range snap.Buckets {
		winReq += b.Requests
		win5xx += b.Status5xx
		winShed += b.Shed
	}
	uptime := int64(0)
	if !snap.StartedAt.IsZero() && snap.Now.After(snap.StartedAt) {
		uptime = int64(snap.Now.Sub(snap.StartedAt).Seconds())
	}
	rps := round2(float64(winReq) / float64(windowSec))
	p95 := EstimateHistogramPercentileMs(snap.LatencyHistogram, 0.95)
	var successRate *float64
	status := consts.TrafficHealthIdle
	if winReq > 0 {
		failed := win5xx + winShed
		if failed > winReq {
			failed = winReq
		}
		rate := round4(float64(winReq-failed) / float64(winReq))
		successRate = &rate
		errorRate := float64(win5xx) / float64(winReq)
		if errorRate >= consts.TrafficDegradedErrorRate {
			status = consts.TrafficHealthDegraded
		} else {
			status = consts.TrafficHealthHealthy
		}
	}
	if snap.MaxInFlight > 0 && float64(snap.InFlight)/float64(snap.MaxInFlight) >= consts.TrafficOverloadedRatio {
		status = consts.TrafficHealthOverloaded
	} else if winShed > 0 && status != consts.TrafficHealthOverloaded {
		status = consts.TrafficHealthDegraded
	}
	return do.TrafficPublicSummary{
		Status:         status,
		UptimeSeconds:  uptime,
		WindowSeconds:  windowSec,
		WindowRequests: winReq,
		CurrentRPS:     rps,
		SuccessRate:    successRate,
		P95LatencyMs:   p95,
		InFlight:       snap.InFlight,
		PeakInFlight:   snap.PeakInFlight,
		MaxInFlight:    snap.MaxInFlight,
		ObservedAt:     snap.Now,
	}
}

// BuildAdminReport 汇总管理员实时监控视图，包含延迟分位数、异常计数、秒级序列与 Top 路由。
func (s *TrafficDomainService) BuildAdminReport(snap do.TrafficWindowSnapshot, runtimeStats do.TrafficRuntimeStats) do.TrafficAdminReport {
	summary := s.BuildPublicSummary(snap)
	var win4xx, win5xx, winLimited, winShed int64
	for _, b := range snap.Buckets {
		win4xx += b.Status4xx
		win5xx += b.Status5xx
		winLimited += b.RateLimited
		winShed += b.Shed
	}
	routes := append([]do.TrafficRouteStat(nil), snap.TopRoutes...)
	sort.SliceStable(routes, func(i, j int) bool {
		if routes[i].Requests != routes[j].Requests {
			return routes[i].Requests > routes[j].Requests
		}
		return routes[i].Route < routes[j].Route
	})
	if len(routes) > 12 {
		routes = routes[:12]
	}
	timeline := append([]do.TrafficBucket(nil), snap.Buckets...)
	return do.TrafficAdminReport{
		Summary:          summary,
		P50LatencyMs:     EstimateHistogramPercentileMs(snap.LatencyHistogram, 0.50),
		P95LatencyMs:     summary.P95LatencyMs,
		P99LatencyMs:     EstimateHistogramPercentileMs(snap.LatencyHistogram, 0.99),
		Window4xx:        win4xx,
		Window5xx:        win5xx,
		WindowLimited:    winLimited,
		WindowShed:       winShed,
		TotalRequests:    snap.TotalRequests,
		Total5xx:         snap.Total5xx,
		TotalRateLimited: snap.TotalRateLimited,
		TotalShed:        snap.TotalShed,
		Runtime:          runtimeStats,
		Timeline:         timeline,
		TopRoutes:        routes,
	}
}

// EstimateHistogramPercentileMs 基于固定延迟直方图估算分位数（毫秒）；无样本返回 0。
func EstimateHistogramPercentileMs(hist [10]int64, quantile float64) int64 {
	var total int64
	for _, count := range hist {
		total += count
	}
	if total <= 0 {
		return 0
	}
	target := int64(math.Ceil(float64(total) * quantile))
	if target < 1 {
		target = 1
	}
	var cumulative int64
	for i, count := range hist {
		cumulative += count
		if cumulative >= target {
			if i < len(consts.TrafficLatencyBoundsMs) {
				return consts.TrafficLatencyBoundsMs[i]
			}
			// 落在溢出桶（>5000ms）时返回 5000+ 基准上界。
			return consts.TrafficLatencyBoundsMs[len(consts.TrafficLatencyBoundsMs)-1]
		}
	}
	return 0
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }
