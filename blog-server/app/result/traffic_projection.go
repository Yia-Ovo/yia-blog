package result

import (
	"blog-server/domain/do"
	"math"
)

// TrafficPublicFromDO 投影领域资料为独立用例结果。
func TrafficPublicFromDO(v do.TrafficPublicSummary) TrafficPublicSummaryResult {
	return TrafficPublicSummaryResult{
		Status:         v.Status,
		UptimeSeconds:  v.UptimeSeconds,
		WindowSeconds:  v.WindowSeconds,
		WindowRequests: v.WindowRequests,
		CurrentRPS:     v.CurrentRPS,
		SuccessRate:    v.SuccessRate,
		P95LatencyMs:   v.P95LatencyMs,
		InFlight:       v.InFlight,
		PeakInFlight:   v.PeakInFlight,
		MaxInFlight:    v.MaxInFlight,
		ObservedAt:     v.ObservedAt,
	}
}

// TrafficAdminFromDO 投影领域资料为独立用例结果。
func TrafficAdminFromDO(v do.TrafficAdminReport) TrafficAdminMetricsResult {
	timeline := make([]TrafficBucketResult, 0, len(v.Timeline))
	for _, b := range v.Timeline {
		avg := 0.0
		if b.Requests > 0 {
			avg = math.Round((float64(b.LatencySum.Microseconds())/1000.0/float64(b.Requests))*100) / 100
		}
		timeline = append(timeline, TrafficBucketResult{
			EpochSecond:  b.EpochSecond,
			Requests:     b.Requests,
			Status2xx:    b.Status2xx,
			Status4xx:    b.Status4xx,
			Status5xx:    b.Status5xx,
			RateLimited:  b.RateLimited,
			Shed:         b.Shed,
			AvgLatencyMs: avg,
		})
	}
	routes := make([]TrafficRouteStatResult, 0, len(v.TopRoutes))
	for _, r := range v.TopRoutes {
		routes = append(routes, TrafficRouteStatResult{
			Method:       r.Method,
			Route:        r.Route,
			Requests:     r.Requests,
			Errors5xx:    r.Errors5xx,
			RateLimited:  r.RateLimited,
			AvgLatencyMs: math.Round(r.AvgLatencyMs*100) / 100,
		})
	}
	heapMB := math.Round((float64(v.Runtime.HeapAlloc)/(1024*1024))*100) / 100
	return TrafficAdminMetricsResult{
		Summary:          TrafficPublicFromDO(v.Summary),
		P50LatencyMs:     v.P50LatencyMs,
		P95LatencyMs:     v.P95LatencyMs,
		P99LatencyMs:     v.P99LatencyMs,
		Window4xx:        v.Window4xx,
		Window5xx:        v.Window5xx,
		WindowLimited:    v.WindowLimited,
		WindowShed:       v.WindowShed,
		TotalRequests:    v.TotalRequests,
		Total5xx:         v.Total5xx,
		TotalRateLimited: v.TotalRateLimited,
		TotalShed:        v.TotalShed,
		Runtime: TrafficRuntimeResult{
			Goroutines:  v.Runtime.Goroutines,
			HeapAllocMB: heapMB,
			NumGC:       v.Runtime.NumGC,
		},
		Timeline:  timeline,
		TopRoutes: routes,
	}
}
