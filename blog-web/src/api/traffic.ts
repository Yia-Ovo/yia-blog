import { request } from './http'

export type TrafficHealthStatus = 'healthy' | 'degraded' | 'overloaded' | 'idle'

export interface TrafficPublicSummary {
  status: TrafficHealthStatus
  uptime_seconds: number
  window_seconds: number
  window_requests: number
  current_rps: number
  success_rate: number | null
  p95_latency_ms: number
  in_flight: number
  peak_in_flight: number
  max_in_flight: number
  observed_at: string
}

export interface TrafficBucket {
  epoch_second: number
  requests: number
  status_2xx: number
  status_4xx: number
  status_5xx: number
  rate_limited: number
  shed: number
  avg_latency_ms: number
}

export interface TrafficRouteStat {
  method: string
  route: string
  requests: number
  errors_5xx: number
  rate_limited: number
  avg_latency_ms: number
}

export interface TrafficRuntime {
  goroutines: number
  heap_alloc_mb: number
  num_gc: number
}

export interface TrafficAdminMetrics {
  summary: TrafficPublicSummary
  p50_latency_ms: number
  p95_latency_ms: number
  p99_latency_ms: number
  window_4xx: number
  window_5xx: number
  window_limited: number
  window_shed: number
  total_requests: number
  total_5xx: number
  total_rate_limited: number
  total_shed: number
  runtime: TrafficRuntime
  timeline: TrafficBucket[]
  top_routes: TrafficRouteStat[]
}

export const trafficApi = {
  summary: (signal?: AbortSignal) => request<TrafficPublicSummary>('/traffic/summary', { signal }),
  adminMetrics: (signal?: AbortSignal) => request<TrafficAdminMetrics>('/admin/traffic/metrics', { identity: 'admin', signal }),
}
