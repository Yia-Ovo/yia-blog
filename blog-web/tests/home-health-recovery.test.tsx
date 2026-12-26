import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { MemoryRouter } from 'react-router-dom'
import HomeUpdates from '../src/components/HomeUpdates'
import { trafficApi, type TrafficPublicSummary } from '../src/api/traffic'
import { setLocale } from '../src/i18n'

afterEach(() => { cleanup(); vi.useRealTimers(); vi.restoreAllMocks() })
it('hides old healthy metrics after a failed poll and restores fresh data on retry', async () => {
  setLocale('zh-CN'); vi.useFakeTimers()
  Object.defineProperty(document, 'hidden', { configurable: true, value: false })
  const healthy: TrafficPublicSummary = { status: 'healthy', uptime_seconds: 60, window_seconds: 60, window_requests: 1, current_rps: 1, success_rate: 1, p95_latency_ms: 10, in_flight: 0, peak_in_flight: 1, max_in_flight: 100, observed_at: '' }
  const summary = vi.spyOn(trafficApi, 'summary').mockResolvedValueOnce(healthy).mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce({ ...healthy, success_rate: .98 })
  render(<MemoryRouter><HomeUpdates /></MemoryRouter>)
  await act(async () => { await Promise.resolve() })
  expect(screen.getByText('100.00%')).toBeTruthy()
  await act(async () => vi.advanceTimersByTimeAsync(10000))
  expect(screen.queryByText('100.00%')).toBeNull()
  expect(screen.queryByText('运行正常')).toBeNull()
  expect(screen.getByText('连接异常')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: '重试' }))
  await act(async () => { await Promise.resolve() })
  expect(screen.getByText('98.00%')).toBeTruthy()
  expect(screen.getByText('运行正常')).toBeTruthy()
  expect(summary).toHaveBeenCalledTimes(3)
})
