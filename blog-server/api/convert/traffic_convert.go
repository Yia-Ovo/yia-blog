package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// TrafficPublicSummaryResultToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficPublicSummaryResultToDTO(value *appresult.TrafficPublicSummaryResult) *dto.TrafficPublicSummaryDTO {
	if value == nil {
		return nil
	}
	return &dto.TrafficPublicSummaryDTO{
		Status:         value.Status,
		UptimeSeconds:  value.UptimeSeconds,
		WindowSeconds:  value.WindowSeconds,
		WindowRequests: value.WindowRequests,
		CurrentRPS:     value.CurrentRPS,
		SuccessRate:    value.SuccessRate,
		P95LatencyMs:   value.P95LatencyMs,
		InFlight:       value.InFlight,
		PeakInFlight:   value.PeakInFlight,
		MaxInFlight:    value.MaxInFlight,
		ObservedAt:     value.ObservedAt,
	}
}

// TrafficPublicSummaryResultListToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficPublicSummaryResultListToDTO(values []appresult.TrafficPublicSummaryResult) []dto.TrafficPublicSummaryDTO {
	if values == nil {
		return nil
	}
	output := make([]dto.TrafficPublicSummaryDTO, len(values))
	for index := range values {
		output[index] = *TrafficPublicSummaryResultToDTO(&values[index])
	}
	return output
}

// TrafficBucketResultToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficBucketResultToDTO(value *appresult.TrafficBucketResult) *dto.TrafficBucketDTO {
	if value == nil {
		return nil
	}
	return &dto.TrafficBucketDTO{
		EpochSecond:  value.EpochSecond,
		Requests:     value.Requests,
		Status2xx:    value.Status2xx,
		Status4xx:    value.Status4xx,
		Status5xx:    value.Status5xx,
		RateLimited:  value.RateLimited,
		Shed:         value.Shed,
		AvgLatencyMs: value.AvgLatencyMs,
	}
}

// TrafficBucketResultListToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficBucketResultListToDTO(values []appresult.TrafficBucketResult) []dto.TrafficBucketDTO {
	if values == nil {
		return nil
	}
	output := make([]dto.TrafficBucketDTO, len(values))
	for index := range values {
		output[index] = *TrafficBucketResultToDTO(&values[index])
	}
	return output
}

// TrafficRouteStatResultToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficRouteStatResultToDTO(value *appresult.TrafficRouteStatResult) *dto.TrafficRouteStatDTO {
	if value == nil {
		return nil
	}
	return &dto.TrafficRouteStatDTO{
		Method:       value.Method,
		Route:        value.Route,
		Requests:     value.Requests,
		Errors5xx:    value.Errors5xx,
		RateLimited:  value.RateLimited,
		AvgLatencyMs: value.AvgLatencyMs,
	}
}

// TrafficRouteStatResultListToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficRouteStatResultListToDTO(values []appresult.TrafficRouteStatResult) []dto.TrafficRouteStatDTO {
	if values == nil {
		return nil
	}
	output := make([]dto.TrafficRouteStatDTO, len(values))
	for index := range values {
		output[index] = *TrafficRouteStatResultToDTO(&values[index])
	}
	return output
}

// TrafficRuntimeResultToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficRuntimeResultToDTO(value *appresult.TrafficRuntimeResult) *dto.TrafficRuntimeDTO {
	if value == nil {
		return nil
	}
	return &dto.TrafficRuntimeDTO{
		Goroutines:  value.Goroutines,
		HeapAllocMB: value.HeapAllocMB,
		NumGC:       value.NumGC,
	}
}

// TrafficRuntimeResultListToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficRuntimeResultListToDTO(values []appresult.TrafficRuntimeResult) []dto.TrafficRuntimeDTO {
	if values == nil {
		return nil
	}
	output := make([]dto.TrafficRuntimeDTO, len(values))
	for index := range values {
		output[index] = *TrafficRuntimeResultToDTO(&values[index])
	}
	return output
}

// TrafficAdminMetricsResultToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficAdminMetricsResultToDTO(value *appresult.TrafficAdminMetricsResult) *dto.TrafficAdminMetricsDTO {
	if value == nil {
		return nil
	}
	return &dto.TrafficAdminMetricsDTO{
		Summary:          *TrafficPublicSummaryResultToDTO(&value.Summary),
		P50LatencyMs:     value.P50LatencyMs,
		P95LatencyMs:     value.P95LatencyMs,
		P99LatencyMs:     value.P99LatencyMs,
		Window4xx:        value.Window4xx,
		Window5xx:        value.Window5xx,
		WindowLimited:    value.WindowLimited,
		WindowShed:       value.WindowShed,
		TotalRequests:    value.TotalRequests,
		Total5xx:         value.Total5xx,
		TotalRateLimited: value.TotalRateLimited,
		TotalShed:        value.TotalShed,
		Runtime:          *TrafficRuntimeResultToDTO(&value.Runtime),
		Timeline:         TrafficBucketResultListToDTO(value.Timeline),
		TopRoutes:        TrafficRouteStatResultListToDTO(value.TopRoutes),
	}
}

// TrafficAdminMetricsResultListToDTO 在API边界投影结果，保留nil和集合语义。
func TrafficAdminMetricsResultListToDTO(values []appresult.TrafficAdminMetricsResult) []dto.TrafficAdminMetricsDTO {
	if values == nil {
		return nil
	}
	output := make([]dto.TrafficAdminMetricsDTO, len(values))
	for index := range values {
		output[index] = *TrafficAdminMetricsResultToDTO(&values[index])
	}
	return output
}
