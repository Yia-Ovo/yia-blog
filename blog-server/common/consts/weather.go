package consts

import "time"

const (
	WeatherReady               = "ready"
	WeatherUnavailable         = "unavailable"
	WeatherSourceIP            = "ip"
	WeatherSourceManual        = "manual"
	WeatherLocationUnavailable = "location_unavailable"
	WeatherDataUnavailable     = "weather_unavailable"
	WeatherBusy                = "busy"
	// 自动模式串行定位和查询天气，总预算覆盖两次上游请求并留出响应余量。
	WeatherRequestTimeout     = 7 * time.Second
	WeatherLoadTimeout        = 6500 * time.Millisecond
	WeatherHTTPTimeout        = 3 * time.Second
	WeatherCacheTTL           = 15 * time.Minute
	WeatherFailureTTL         = time.Minute
	WeatherCacheEntries       = 256
	WeatherMaxFlights         = 8
	WeatherLoadsPerMinute     = 30
	WeatherTotalLoadsPerDay   = 9000
	WeatherIPLoadsPerDay      = 900
	WeatherMaxResponseBytes   = 64 * 1024
	WeatherStageLocation      = "location"
	WeatherStageCurrent       = "current"
	WeatherFailureTimeout     = "timeout"
	WeatherFailureCanceled    = "canceled"
	WeatherFailureNetwork     = "network"
	WeatherFailureHTTP429     = "http_429"
	WeatherFailureHTTP5xx     = "http_5xx"
	WeatherFailureHTTPStatus  = "http_status"
	WeatherFailureRedirect    = "redirect"
	WeatherFailureContentType = "content_type"
	WeatherFailureBody        = "body"
	WeatherFailureJSON        = "json"
	WeatherFailureSchema      = "schema"
	WeatherFailureStaleTime   = "stale_time"
	WeatherFailureUnknown     = "unknown"
)
