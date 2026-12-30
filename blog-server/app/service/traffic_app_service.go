package service

import (
	appresult "blog-server/app/result"
	"blog-server/common"
	"blog-server/domain/do"
	domainRepo "blog-server/domain/repo"
	domainSrv "blog-server/domain/service"
	"context"
	"runtime"
	"time"
)

// TrafficAppService 编排并发监控快照采集与管理员权限检查，不含领域规则。
type TrafficAppService struct {
	domain  *domainSrv.TrafficDomainService
	monitor domainRepo.TrafficMonitorRepo
}

func NewTrafficAppService(domain *domainSrv.TrafficDomainService, monitor domainRepo.TrafficMonitorRepo) *TrafficAppService {
	return &TrafficAppService{domain: domain, monitor: monitor}
}

func (s *TrafficAppService) PublicSummary(ctx context.Context) (*appresult.TrafficPublicSummaryResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, common.ServerErr
	}
	if s.domain == nil || s.monitor == nil {
		return nil, common.ServerErr
	}
	snap := s.monitor.Snapshot(time.Now())
	summary := s.domain.BuildPublicSummary(snap)
	result := appresult.TrafficPublicFromDO(summary)
	return &result, nil
}

func (s *TrafficAppService) AdminMetrics(ctx context.Context, adminID uint64) (*appresult.TrafficAdminMetricsResult, error) {
	if s.domain == nil || s.monitor == nil {
		return nil, common.ServerErr
	}
	if err := s.domain.AuthorizeAdmin(ctx, adminID); err != nil {
		return nil, err
	}
	snap := s.monitor.Snapshot(time.Now())
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	rt := do.TrafficRuntimeStats{
		Goroutines: runtime.NumGoroutine(),
		HeapAlloc:  mem.HeapAlloc,
		NumGC:      mem.NumGC,
	}
	report := s.domain.BuildAdminReport(snap, rt)
	result := appresult.TrafficAdminFromDO(report)
	return &result, nil
}
