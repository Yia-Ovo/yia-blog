import { act, cleanup, render, screen } from '@testing-library/react'
import { lazy } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import App from '../src/App'
import DashboardView from '../src/views/DashboardView'
import TrafficMonitorView from '../src/views/TrafficMonitorView'
import { trafficApi, type TrafficPublicSummary } from '../src/api/traffic'
import { clearSession, saveSession } from '../src/stores/session'

vi.mock('../src/hooks/useDailyAppearance', () => ({ useDailyAppearance: () => null }))
vi.mock('../src/lib/consoleEasterEgg', () => ({ logConsoleEasterEgg: vi.fn() }))
const summary: TrafficPublicSummary = { status: 'idle', uptime_seconds: 1, window_seconds: 60, window_requests: 0, current_rps: 0, success_rate: null, p95_latency_ms: 0, in_flight: 0, peak_in_flight: 0, max_in_flight: 256, observed_at: '' }
beforeEach(() => {
  clearSession('user'); clearSession('admin')
  vi.spyOn(trafficApi, 'summary').mockResolvedValue(summary)
  vi.stubGlobal('visualViewport', Object.assign(new EventTarget(), { height: 720, offsetTop: 20, scale: 1 }))
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  vi.stubGlobal('scrollTo', vi.fn())
})
afterEach(() => { cleanup(); clearSession('user'); clearSession('admin'); vi.restoreAllMocks(); vi.unstubAllGlobals() })

function open(path: string) {
  const router = createMemoryRouter([{ element: <App />, children: [
    { path: '/dashboard', element: <DashboardView /> }, { path: '/dashboard/traffic', element: <TrafficMonitorView /> },
    { path: '/admin/ai', element: <p>AI正文</p> }, { path: '/other', element: <p>普通正文</p> },
  ] }], { initialEntries: [path] })
  render(<RouterProvider router={router} />)
  return router
}

it.each(['/dashboard', '/dashboard/', '/dashboard/traffic', '/dashboard/traffic/'])('uses a fixed shell with a separate body and shared footer: %s', path => {
  open(path)
  expect(document.querySelector('.studio-shell')?.getAttribute('data-workspace')).toBe('dashboard')
  expect(document.documentElement.style.getPropertyValue('--dashboard-viewport-height')).toBe('720px')
  const body = document.querySelector('.dashboard-content')!
  expect(body.getAttribute('tabindex')).toBe('0')
  expect(body.querySelector('h1')).toBeNull()
  expect(body.contains(document.querySelector('.site-footer'))).toBe(false)
  expect(document.querySelector('.site-footer')).not.toBeNull()
})

it('restores the ordinary shell and keeps the AI shell distinct when leaving the dashboard', async () => {
  const router = open('/dashboard')
  await act(async () => router.navigate('/other'))
  expect(screen.getByText('普通正文')).toBeTruthy()
  expect(document.querySelector('.studio-shell')?.hasAttribute('data-workspace')).toBe(false)
  expect(document.documentElement.style.getPropertyValue('--dashboard-viewport-height')).toBe('')
  await act(async () => saveSession('admin', { token: 'fixture-dashboard-admin', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } }))
  await act(async () => router.navigate('/admin/ai'))
  expect(document.querySelector('.studio-shell')?.getAttribute('data-workspace')).toBe('ai')
  expect(document.documentElement.style.getPropertyValue('--dashboard-viewport-height')).toBe('')
})

it('keeps the viewport and footer ready during delayed page loading', async () => {
  let complete!: (value: { default: typeof DashboardView }) => void
  const Page = lazy(() => new Promise<{ default: typeof DashboardView }>(resolve => { complete = resolve }))
  const router = createMemoryRouter([{ element: <App />, children: [{ path: '/dashboard', element: <Page /> }] }], { initialEntries: ['/dashboard'] })
  render(<RouterProvider router={router} />)
  expect(document.querySelector('.studio-shell')?.getAttribute('data-workspace')).toBe('dashboard')
  expect(document.querySelector('.dashboard-workspace-page .state-panel')).not.toBeNull()
  expect(document.querySelector('.site-footer')).not.toBeNull()
  await act(async () => complete({ default: DashboardView }))
  expect(document.querySelector('.dashboard-content')).not.toBeNull()
})
