import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import DashboardView from '../src/views/DashboardView'
import TrafficMonitorView from '../src/views/TrafficMonitorView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

let root: Root, container: HTMLDivElement
const reply = (data: unknown, code = 200, msg = '') => new Response(JSON.stringify({ code, data, msg }), { headers: { 'Content-Type': 'application/json' } })

const publicSummary = {
  status: 'healthy',
  uptime_seconds: 3720,
  window_seconds: 60,
  window_requests: 120,
  current_rps: 2.0,
  success_rate: 0.9917,
  p95_latency_ms: 50,
  in_flight: 3,
  peak_in_flight: 14,
  max_in_flight: 256,
  observed_at: '2026-12-23T00:30:00Z',
}

const adminMetrics = {
  summary: publicSummary,
  p50_latency_ms: 15,
  p95_latency_ms: 50,
  p99_latency_ms: 250,
  window_4xx: 2,
  window_5xx: 1,
  window_limited: 3,
  window_shed: 0,
  total_requests: 1450,
  total_5xx: 4,
  total_rate_limited: 9,
  total_shed: 1,
  runtime: { goroutines: 22, heap_alloc_mb: 18.4, num_gc: 7 },
  timeline: Array.from({ length: 60 }, (_, idx) => ({
    epoch_second: 1798000000 + idx,
    requests: idx === 59 ? 5 : 2,
    status_2xx: 2,
    status_4xx: 0,
    status_5xx: 0,
    rate_limited: 0,
    shed: 0,
    avg_latency_ms: 12.5,
  })),
  top_routes: [
    { method: 'GET', route: '/api/blog/v1/article/listArticle', requests: 800, errors_5xx: 0, rate_limited: 2, avg_latency_ms: 11.4 },
  ],
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => {
  await act(async () => root.unmount())
  container.remove(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks()
})

it('shows live public availability metrics without requesting admin metrics when logged out', async () => {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/traffic/summary')) return reply(publicSummary)
    throw new Error('Unexpected fetch: ' + url)
  }))
  await act(async () => root.render(<MemoryRouter><DashboardView /></MemoryRouter>))
  expect(container.textContent).toContain('运行正常')
  expect(container.textContent).toContain('99.17%')
  expect(container.textContent).toContain('50 ms')
  expect(container.textContent).toContain('3 / 256')
  expect(container.querySelector('.traffic-monitor-panel')).toBeNull()
})

it('shows idle availability honestly without fabricating 100% uptime when window has zero requests', async () => {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/traffic/summary')) return reply({ ...publicSummary, status: 'idle', window_requests: 0, current_rps: 0, success_rate: null, p95_latency_ms: 0 })
    throw new Error('Unexpected fetch: ' + url)
  }))
  await act(async () => root.render(<MemoryRouter><DashboardView /></MemoryRouter>))
  expect(container.textContent).toContain('运行中 · 暂无近期流量')
  expect(container.textContent).not.toContain('100.00%')
})

it('renders admin concurrency and traffic monitor in its separate details page with verified admin profile', async () => {
  saveSession('admin', { token: 'admin-traffic-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/traffic/summary')) return reply(publicSummary)
    if (url.endsWith('/admin/traffic/metrics')) return reply(adminMetrics)
    if (url.endsWith('/admin/getInfo')) return reply({ id: 1, role: 0, status: 1, avatar: '' })
    throw new Error('Unexpected fetch: ' + url)
  }))
  await act(async () => root.render(<MemoryRouter initialEntries={['/dashboard/traffic']}><TrafficMonitorView /></MemoryRouter>))
  const panel = container.querySelector('.traffic-monitor-panel')!
  expect(panel).not.toBeNull()
  expect(panel.textContent).toContain('实时并发与流量监测')
  expect(panel.textContent).toContain('15 / 50 / 250')
  expect(panel.textContent).toContain('22')
  expect(panel.textContent).toContain('/api/blog/v1/article/listArticle')
  expect(panel.querySelectorAll('.traffic-sparkline rect')).toHaveLength(60)
})
