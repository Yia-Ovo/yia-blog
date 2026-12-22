package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"testing"
	"time"
)

func TestTrafficDomainSummaryStatesAndPercentiles(t *testing.T) {
	svc := NewTrafficDomainService(nil)
	now := time.Date(2026, 12, 23, 0, 10, 0, 0, time.UTC)

	// 无样本时返回 idle 且 SuccessRate 为 nil，不伪造 100%。
	idle := svc.BuildPublicSummary(do.TrafficWindowSnapshot{
		StartedAt:     now.Add(-5 * time.Minute),
		Now:           now,
		WindowSeconds: 60,
		MaxInFlight:   256,
	})
	if idle.Status != consts.TrafficHealthIdle || idle.SuccessRate != nil || idle.P95LatencyMs != 0 || idle.UptimeSeconds != 300 {
		t.Fatalf("unexpected idle summary: %+v", idle)
	}

	// 健康态与直方图分位数估算（80 个 <=15ms，15 个 <=100ms，5 个 <=500ms -> P50=15, P95=100, P99=500）。
	var hist [10]int64
	hist[1] = 80
	hist[3] = 15
	hist[5] = 5
	report := svc.BuildAdminReport(do.TrafficWindowSnapshot{
		StartedAt:        now.Add(-time.Hour),
		Now:              now,
		WindowSeconds:    60,
		MaxInFlight:      256,
		InFlight:         10,
		PeakInFlight:     32,
		TotalRequests:    100,
		LatencyHistogram: hist,
		Buckets: []do.TrafficBucket{
			{EpochSecond: now.Unix(), Requests: 100, Status2xx: 99, Status5xx: 1},
		},
	}, do.TrafficRuntimeStats{Goroutines: 18, HeapAlloc: 8 << 20, NumGC: 4})
	if report.Summary.Status != consts.TrafficHealthHealthy || report.Summary.SuccessRate == nil || *report.Summary.SuccessRate != 0.99 {
		t.Fatalf("unexpected healthy summary: %+v", report.Summary)
	}
	if report.P50LatencyMs != 15 || report.P95LatencyMs != 100 || report.P99LatencyMs != 500 {
		t.Fatalf("unexpected percentiles: p50=%d p95=%d p99=%d", report.P50LatencyMs, report.P95LatencyMs, report.P99LatencyMs)
	}

	// 高 5xx 错误率触发 degraded。
	degraded := svc.BuildPublicSummary(do.TrafficWindowSnapshot{
		StartedAt:     now.Add(-time.Minute),
		Now:           now,
		WindowSeconds: 60,
		MaxInFlight:   100,
		Buckets:       []do.TrafficBucket{{EpochSecond: now.Unix(), Requests: 20, Status5xx: 2}},
	})
	if degraded.Status != consts.TrafficHealthDegraded {
		t.Fatalf("expected degraded on 10%% 5xx, got %s", degraded.Status)
	}

	// 舱壁拒载计入失败率并触发 degraded。
	shedSummary := svc.BuildPublicSummary(do.TrafficWindowSnapshot{
		StartedAt:     now.Add(-time.Minute),
		Now:           now,
		WindowSeconds: 60,
		MaxInFlight:   100,
		Buckets:       []do.TrafficBucket{{EpochSecond: now.Unix(), Requests: 10, Status2xx: 8, Shed: 2}},
	})
	if shedSummary.Status != consts.TrafficHealthDegraded || shedSummary.SuccessRate == nil || *shedSummary.SuccessRate != 0.8 {
		t.Fatalf("expected degraded with 0.8 success rate on 20%% shed, got %+v", shedSummary)
	}

	// 并发接近舱壁上限触发 overloaded。
	overloaded := svc.BuildPublicSummary(do.TrafficWindowSnapshot{
		StartedAt:     now.Add(-time.Minute),
		Now:           now,
		WindowSeconds: 60,
		MaxInFlight:   100,
		InFlight:      90,
		Buckets:       []do.TrafficBucket{{EpochSecond: now.Unix(), Requests: 10, Status2xx: 10}},
	})
	if overloaded.Status != consts.TrafficHealthOverloaded {
		t.Fatalf("expected overloaded at 90%% in-flight, got %s", overloaded.Status)
	}

	if err := svc.AuthorizeAdmin(context.Background(), 0); err == nil {
		t.Fatal("anonymous admin should be rejected")
	}
}
