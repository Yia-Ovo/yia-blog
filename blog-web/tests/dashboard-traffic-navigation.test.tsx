import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import DashboardView from '../src/views/DashboardView'
import TrafficMonitorView from '../src/views/TrafficMonitorView'
import { trafficApi, type TrafficAdminMetrics, type TrafficPublicSummary } from '../src/api/traffic'
import { authApi } from '../src/api/auth'
import { clearSession, getSessions, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const summary: TrafficPublicSummary = { status: 'healthy', uptime_seconds: 60, window_seconds: 60, window_requests: 1, current_rps: 1, success_rate: .99, p95_latency_ms: 10, in_flight: 0, peak_in_flight: 1, max_in_flight: 100, observed_at: '' }
const metrics: TrafficAdminMetrics = { summary, p50_latency_ms: 1, p95_latency_ms: 10, p99_latency_ms: 20, window_4xx: 0, window_5xx: 0, window_limited: 0, window_shed: 0, total_requests: 1, total_5xx: 0, total_rate_limited: 0, total_shed: 0, runtime: { goroutines: 2, heap_alloc_mb: 1, num_gc: 0 }, timeline: [], top_routes: [] }

function openPage(path = '/dashboard') {
  const router = createMemoryRouter([{ path: '/dashboard', element: <DashboardView /> }, { path: '/dashboard/traffic', element: <TrafficMonitorView /> }, { path: '/admin/login', element: <p>管理登录入口</p> }], { initialEntries: [path] })
  const view = render(<RouterProvider router={router} />)
  return { router, ...view }
}

beforeEach(() => { clearSession('user'); clearSession('admin'); setLocale('zh-CN'); Object.defineProperty(document, 'hidden', { configurable: true, value: false }) })
afterEach(() => { cleanup(); clearSession('user'); clearSession('admin'); vi.restoreAllMocks(); vi.useRealTimers() })

it('opens an independent page from a keyboard-accessible availability link without exposing admin metrics', async () => {
  vi.spyOn(trafficApi, 'summary').mockResolvedValue(summary)
  const admin = vi.spyOn(trafficApi, 'adminMetrics')
  const { router } = openPage()
  const link = screen.getByRole('link', { name: '查看服务可用性详情' })
  expect(link.tagName).toBe('A'); expect(link.getAttribute('href')).toBe('/dashboard/traffic'); expect(link.tabIndex).toBe(0)
  expect(link.getAttribute('data-tooltip')).toBe('查看服务可用性详情'); expect(link.getAttribute('title')).toBeNull()
  link.focus(); expect(document.activeElement).toBe(link)
  fireEvent.click(link, { detail: 0 })
  await waitFor(() => expect(router.state.location.pathname).toBe('/dashboard/traffic'))
  expect(screen.getByRole('heading', { level: 1, name: '服务可用性' })).toBeTruthy()
  expect(screen.queryByRole('link', { name: '查看服务可用性详情' })).toBeNull()
  expect(screen.getByRole('link', { name: '登录查看详细指标' }).getAttribute('href')).toContain('next=%2Fdashboard%2Ftraffic')
  expect(admin).not.toHaveBeenCalled()
})

it('keeps retry outside the card link and retries summary without navigation', async () => {
  const load = vi.spyOn(trafficApi, 'summary').mockRejectedValueOnce(new Error('offline')).mockResolvedValue(summary)
  const { router } = openPage()
  const retry = await screen.findByRole('button', { name: '重试' })
  const link = screen.getByRole('link', { name: '查看服务可用性详情' })
  expect(retry.closest('a')).toBeNull(); expect(link.querySelector('button')).toBeNull()
  fireEvent.click(retry)
  await waitFor(() => expect(screen.getByText('99.00%')).toBeTruthy())
  expect(load).toHaveBeenCalledTimes(2); expect(router.state.location.pathname).toBe('/dashboard')
})

it('does not mount the admin monitor below Dashboard even for a signed-in administrator', async () => {
  saveSession('admin', { token: 'dashboard-admin', expire: '', data: { id: 1, status: 1, role: 0, avatar: '' } })
  vi.spyOn(trafficApi, 'summary').mockResolvedValue(summary)
  const admin = vi.spyOn(trafficApi, 'adminMetrics')
  const { container } = openPage()
  await screen.findByText('99.00%')
  expect(container.querySelector('.traffic-monitor-panel')).toBeNull(); expect(admin).not.toHaveBeenCalled()
})

it('shows honest idle public status on the detail page for a user-only session', async () => {
  saveSession('user', { token: 'ordinary-user', expire: '', data: { id: 2, status: 1, avatar: '' } })
  vi.spyOn(trafficApi, 'summary').mockResolvedValue({ ...summary, status: 'idle', window_requests: 0, success_rate: null })
  const admin = vi.spyOn(trafficApi, 'adminMetrics'); const profile = vi.spyOn(authApi, 'profile')
  openPage('/dashboard/traffic')
  await screen.findByText('运行中 · 暂无近期流量')
  expect(screen.queryByText('100.00%')).toBeNull(); expect(admin).not.toHaveBeenCalled(); expect(profile).not.toHaveBeenCalled()
})

it('requires a current valid administrator profile before fetching private metrics', async () => {
  saveSession('admin', { token: 'unknown-role-admin', expire: '', data: { id: 1, status: 1, avatar: '' } })
  vi.spyOn(authApi, 'profile').mockResolvedValue({ id: 1, status: 1, avatar: '' })
  const admin = vi.spyOn(trafficApi, 'adminMetrics')
  openPage('/dashboard/traffic')
  await screen.findByText('当前账号没有此操作权限')
  expect(admin).not.toHaveBeenCalled()
})

it('aborts old private metrics and ignores late responses when the administrator changes', async () => {
  saveSession('admin', { token: 'old-admin', expire: '', data: { id: 1, status: 1, role: 0, avatar: '' } })
  vi.spyOn(authApi, 'profile').mockImplementation(async () => getSessions().admin!.profile)
  let oldSignal: AbortSignal | undefined
  let finishOld!: (value: TrafficAdminMetrics) => void
  const admin = vi.spyOn(trafficApi, 'adminMetrics').mockImplementationOnce(signal => { oldSignal = signal; return new Promise(resolve => { finishOld = resolve }) }).mockResolvedValue({ ...metrics, top_routes: [{ method: 'GET', route: '/NEW_ADMIN_ONLY', requests: 1, errors_5xx: 0, rate_limited: 0, avg_latency_ms: 1 }] })
  openPage('/dashboard/traffic'); await waitFor(() => expect(admin).toHaveBeenCalledTimes(1))
  await act(async () => saveSession('admin', { token: 'new-admin', expire: '', data: { id: 3, status: 1, role: 1, avatar: '' } }))
  await screen.findByText('/NEW_ADMIN_ONLY'); expect(oldSignal?.aborted).toBe(true)
  await act(async () => finishOld({ ...metrics, top_routes: [{ method: 'GET', route: '/OLD_ADMIN_ONLY', requests: 1, errors_5xx: 0, rate_limited: 0, avg_latency_ms: 1 }] }))
  expect(screen.queryByText('/OLD_ADMIN_ONLY')).toBeNull()
})

it('preserves monitor pause and resume behavior on the detail page', async () => {
  vi.useFakeTimers()
  saveSession('admin', { token: 'live-admin', expire: '', data: { id: 1, status: 1, role: 1, avatar: '' } })
  vi.spyOn(authApi, 'profile').mockResolvedValue({ id: 1, status: 1, role: 1, avatar: '' })
  const admin = vi.spyOn(trafficApi, 'adminMetrics').mockResolvedValue(metrics)
  openPage('/dashboard/traffic')
  await act(async () => { await Promise.resolve(); await Promise.resolve(); await Promise.resolve() })
  fireEvent.click(screen.getByRole('button', { name: '暂停轮询' })); await act(async () => vi.advanceTimersByTimeAsync(4000))
  expect(admin).toHaveBeenCalledTimes(1)
  fireEvent.click(screen.getByRole('button', { name: '恢复实时轮询' })); await act(async () => { await Promise.resolve() })
  expect(admin).toHaveBeenCalledTimes(2)
})

it('registers the independent detail route using the shared title handler', async () => {
  const { router } = await import('../src/router')
  const details = router.routes[0]?.children?.find(route => route.path === '/dashboard/traffic')
  expect(details?.handle).toEqual({ title: '服务可用性' })
})
