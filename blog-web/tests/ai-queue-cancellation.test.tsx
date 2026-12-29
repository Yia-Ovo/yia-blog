import { useEffect, useRef, useState } from 'react'
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIBridgeQueueRecords from '../src/components/AIBridgeQueueRecords'
import useAIBridgeReceipts from '../src/hooks/useAIBridgeReceipts'
import { mergeBridgeCancellation, validateBridgeCancellation } from '../src/lib/aiBridgeCancellation'
import type { AIBridge, AIBridgeCancelResult, AIBridgeJob } from '../src/api/ai'
import { saveSession, clearSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const thread = 'fixture-original-thread'
const job = (id: string, status: AIBridgeJob['status'] = 'queued'): AIBridgeJob => ({ id, thread_id: thread, status, executor: 'desktop', content: '原文 '+id, message: '', created_at: '2026-12-28T00:00:00Z', updated_at: '2026-12-28T00:00:00Z' })
const result = (jobs: AIBridgeJob[]): AIBridgeCancelResult => ({ jobs: jobs.map(item => ({ ...item, status: 'cancelled', updated_at: '2026-12-28T00:01:00Z' })), cancelled_ids: jobs.map(item => item.id), not_cancelled: [] })
const reply = (value: unknown) => new Response(JSON.stringify({ code: 200, data: value }), { headers: { 'Content-Type': 'application/json' } })
function View({ initial, applied = vi.fn() }: { initial: AIBridgeJob[]; applied?: (value: AIBridgeCancelResult) => void }) {
  const [jobs, setJobs] = useState(initial)
  return <><input aria-label="草稿" defaultValue="未发送草稿" /><AIBridgeQueueRecords jobs={jobs} compact onCancel={value => { applied(value); setJobs(current => mergeBridgeCancellation(current, value)) }} refresh={async () => {}} /></>
}
beforeEach(() => { setLocale('zh-CN'); saveSession('admin', { token: 'queue-fixture-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } }); vi.stubGlobal('fetch', vi.fn()) })
afterEach(() => { cleanup(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('cancels one queued record only after confirmation and keeps its original attachment and draft', async () => {
  const original = { ...job('fixture-request-001'), attachments: [{ id: 'fixture-attachment', name: '题目截图.png', media_type: 'image/png', size: 5, sha256: 'a'.repeat(64) }] }
  let finish!: (response: Response) => void
  vi.mocked(fetch).mockImplementation(() => new Promise(resolve => { finish = resolve }))
  render(<View initial={[original]} />)
  fireEvent.click(screen.getByRole('button', { name: '取消排队' }))
  expect(screen.getByText('待电脑处理记录（1）')).toBeTruthy()
  expect(screen.queryByText('已取消排队记录（1）')).toBeNull()
  await act(async () => finish(reply(result([original]))))
  expect(screen.queryByText('待电脑处理记录（1）')).toBeNull()
  expect(screen.getByText('已取消排队记录（1）')).toBeTruthy()
  expect(screen.getByText('题目截图.png')).toBeTruthy()
  expect((screen.getByLabelText('草稿') as HTMLInputElement).value).toBe('未发送草稿')
  const [, options] = vi.mocked(fetch).mock.calls[0]!
  expect(JSON.parse(options!.body as string)).toEqual({ thread_id: thread, job_ids: [original.id] })
})

it('selects and cancels queued records in one batch while leaving a running record unchanged', async () => {
  const originals = [job('fixture-request-001'), job('fixture-request-002'), job('fixture-request-003', 'running')]
  vi.mocked(fetch).mockResolvedValue(reply(result(originals.slice(0, 2))))
  render(<View initial={originals} />)
  fireEvent.click(screen.getByRole('checkbox', { name: '全选排队记录' }))
  fireEvent.click(screen.getByRole('button', { name: '取消所选（2）' }))
  await screen.findByText('已取消排队记录（2）')
  expect(screen.getByText('待电脑处理记录（1）')).toBeTruthy()
  expect(screen.getByText('电脑正在执行，不能取消排队。')).toBeTruthy()
  expect(fetch).toHaveBeenCalledOnce()
})

it('splits a large selection into bounded batches and keeps separate original threads isolated', async () => {
  const originals = [...Array.from({ length: 25 }, (_, index) => job('fixture-request-'+index)), { ...job('fixture-other-thread'), thread_id: 'fixture-second-thread' }]
  vi.mocked(fetch).mockImplementation(async (_url, options) => {
    const body = JSON.parse(options!.body as string) as { thread_id: string; job_ids: string[] }
    const batch = originals.filter(item => body.job_ids.includes(item.id))
    expect(batch.every(item => item.thread_id === body.thread_id)).toBe(true)
    expect(batch.length).toBeLessThanOrEqual(20)
    return reply(result(batch))
  })
  render(<View initial={originals} />)
  fireEvent.click(screen.getByRole('checkbox', { name: '全选排队记录' }))
  fireEvent.click(screen.getByRole('button', { name: '取消所选（26）' }))
  await screen.findByText('已取消排队记录（26）')
  const bodies = vi.mocked(fetch).mock.calls.map(([, options]) => JSON.parse(options!.body as string) as { thread_id: string; job_ids: string[] })
  expect(bodies.map(body => body.job_ids.length)).toEqual([20, 5, 1])
  expect(bodies.map(body => body.thread_id)).toEqual([thread, thread, 'fixture-second-thread'])
})

it('keeps the confirmed first batch when a later cancellation batch loses its response', async () => {
  const originals = Array.from({ length: 25 }, (_, index) => job('fixture-request-'+index))
  vi.mocked(fetch).mockResolvedValueOnce(reply(result(originals.slice(0, 20)))).mockRejectedValueOnce(new TypeError('connection lost'))
  render(<View initial={originals} />)
  fireEvent.click(screen.getByRole('checkbox', { name: '全选排队记录' }))
  fireEvent.click(screen.getByRole('button', { name: '取消所选（25）' }))
  await screen.findByText(/取消结果未完全确认/)
  expect(screen.getByText('已取消排队记录（20）')).toBeTruthy()
  expect(screen.getByText('待电脑处理记录（5）')).toBeTruthy()
  expect(fetch).toHaveBeenCalledTimes(2)
})

it('shows an actual claimed result instead of reporting successful cancellation', async () => {
  const original = job('fixture-request-001'), claimed = { ...original, status: 'claimed' as const, updated_at: '2026-12-28T00:01:00Z' }
  vi.mocked(fetch).mockResolvedValue(reply({ jobs: [claimed], cancelled_ids: [], not_cancelled: [{ id: original.id, status: 'claimed', reason: 'claimed' }] }))
  const { container } = render(<View initial={[original]} />)
  fireEvent.click(screen.getByRole('button', { name: '取消排队' }))
  await screen.findByText('电脑已领取，不能取消排队。')
  expect(screen.queryByText('已取消排队记录（1）')).toBeNull()
  expect((within(container.querySelector('[data-queue-job]')!).getByRole('button', { name: '取消排队' }) as HTMLButtonElement).disabled).toBe(true)
  expect(screen.getByRole('status').textContent).toContain('1 条未取消')
})

it('does not change queued records after a lost response or malformed confirmation', async () => {
  const original = job('fixture-request-001'), applied = vi.fn()
  vi.mocked(fetch).mockRejectedValueOnce(new TypeError('connection lost'))
  render(<View initial={[original]} applied={applied} />)
  fireEvent.click(screen.getByRole('button', { name: '取消排队' }))
  await screen.findByText(/取消结果未完全确认/)
  expect(applied).not.toHaveBeenCalled(); expect(screen.getByText('待电脑处理记录（1）')).toBeTruthy()
  vi.mocked(fetch).mockResolvedValueOnce(reply({ ...result([original]), not_cancelled: [{ id: original.id, status: 'claimed', reason: 'claimed' }] }))
  fireEvent.click(screen.getByRole('button', { name: '取消排队' }))
  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2))
  await waitFor(() => expect(screen.getByRole('status').textContent).toContain('服务响应格式不正确'))
  expect(applied).not.toHaveBeenCalled(); expect(screen.queryByText('已取消排队记录（1）')).toBeNull()
})

it('aborts and discards a cancellation response when its conversation leaves', async () => {
  const original = job('fixture-request-001'), applied = vi.fn()
  let finish!: (response: Response) => void
  vi.mocked(fetch).mockImplementation(() => new Promise(resolve => { finish = resolve }))
  const view = render(<View initial={[original]} applied={applied} />)
  fireEvent.click(screen.getByRole('button', { name: '取消排队' }))
  const signal = vi.mocked(fetch).mock.calls[0]![1]!.signal!
  view.unmount(); expect(signal.aborted).toBe(true)
  await act(async () => finish(reply(result([original]))))
  expect(applied).not.toHaveBeenCalled()
})

it('validates complete replies and does not overwrite an already completed record with an older claim', () => {
  const original = job('fixture-request-001')
  expect(() => validateBridgeCancellation(result([original]), thread, [original.id])).not.toThrow()
  expect(() => validateBridgeCancellation(result([original]), 'other-thread', [original.id])).toThrow()
  expect(() => validateBridgeCancellation({ jobs: [], cancelled_ids: [original.id], not_cancelled: [] }, thread, [original.id])).toThrow()
  const completed = { ...original, status: 'completed' as const, updated_at: '2026-12-28T00:03:00Z' }
  const old: AIBridgeCancelResult = { jobs: [{ ...original, status: 'claimed' }], cancelled_ids: [], not_cancelled: [{ id: original.id, status: 'claimed', reason: 'claimed' }] }
  expect(mergeBridgeCancellation([completed], old)[0]).toBe(completed)
})

it('rejects contradictory refusal reasons and invalid receipt timestamps', () => {
  const original = job('fixture-request-001')
  const refused = (status: AIBridgeJob['status'], reason: AIBridgeCancelResult['not_cancelled'][number]['reason']): AIBridgeCancelResult => ({
    jobs: [{ ...original, status }], cancelled_ids: [], not_cancelled: [{ id: original.id, status, reason }],
  })
  for (const [status, reason] of [['queued', 'not_queued'], ['claimed', 'not_queued'], ['running', 'claimed'], ['completed', 'running']] as const) {
    expect(() => validateBridgeCancellation(refused(status, reason), thread, [original.id])).toThrow('服务响应格式不正确')
  }
  expect(() => validateBridgeCancellation(refused('completed', 'not_queued'), thread, [original.id])).not.toThrow()
  expect(() => validateBridgeCancellation({ jobs: [], cancelled_ids: [], not_cancelled: [{ id: original.id, status: 'missing', reason: 'not_found' }] }, thread, [original.id])).not.toThrow()
  const invalid = result([original]); invalid.jobs[0]!.updated_at = 'invalid-time'
  expect(() => validateBridgeCancellation(invalid, thread, [original.id])).toThrow('服务响应格式不正确')
})

it('discards an old identity cancellation callback after its scope changes', () => {
  const original = job('fixture-request-001')
  const initial: AIBridge = { device_id: 'device-one', device_name: 'PC', online: true, last_seen: '', thread_ids: [thread], jobs: [original] }
  let oldAccept!: (value: AIBridgeCancelResult) => void
  const reads: AbortController[] = []
  function Probe({ scope }: { scope: string }) {
    const [bridge, setBridge] = useState<AIBridge | null>(initial)
    const reviewed = useRef(new Map<string, string>()), revision = useRef(0), request = useRef<AbortController | null>(null)
    if (!request.current) { request.current = new AbortController(); reads.push(request.current) }
    const { acceptBridgeCancellation } = useAIBridgeReceipts(scope, reviewed, revision, request, setBridge)
    if (scope === 'first-account:device-one') oldAccept = acceptBridgeCancellation
    return <output>{bridge?.jobs[0]?.status}</output>
  }
  const view = render(<Probe scope="first-account:device-one" />)
  view.rerender(<Probe scope="second-account:device-one" />)
  act(() => oldAccept(result([original])))
  expect(screen.getByRole('status').textContent).toBe('queued')
  expect(reads[0]!.signal.aborted).toBe(false)
})

it('does not apply cancellation receipts to the first snapshot of a different device', () => {
  const original = job('fixture-request-001')
  const initial: AIBridge = { device_id: 'device-one', device_name: 'PC', online: true, last_seen: '', thread_ids: [thread], jobs: [original] }
  function Probe() {
    const [bridge, setBridge] = useState<AIBridge | null>(initial)
    const reviewed = useRef(new Map<string, string>()), revision = useRef(0), request = useRef<AbortController | null>(null)
    const { preserveBridgeReviews, acceptBridgeCancellation } = useAIBridgeReceipts('device-one', reviewed, revision, request, setBridge)
    return <><output>{bridge?.jobs[0]?.status}</output><button onClick={() => acceptBridgeCancellation(result([original]))}>确认</button><button onClick={() => setBridge(preserveBridgeReviews({ ...initial, device_id: 'device-two' }))}>新设备快照</button></>
  }
  render(<Probe />)
  fireEvent.click(screen.getByText('确认'))
  expect(screen.getByRole('status').textContent).toBe('cancelled')
  fireEvent.click(screen.getByText('新设备快照'))
  expect(screen.getByRole('status').textContent).toBe('queued')
})

it('keeps an active bridge read when the first device snapshot changes its receipt scope', () => {
  const reads: AbortController[] = []
  function Probe({ scope }: { scope: string }) {
    const [, setBridge] = useState<AIBridge | null>(null)
    const reviewed = useRef(new Map<string, string>()), revision = useRef(0), request = useRef<AbortController | null>(null)
    const { preserveBridgeReviews } = useAIBridgeReceipts(scope, reviewed, revision, request, setBridge)
    useEffect(() => {
      const controller = new AbortController(); reads.push(controller)
      return () => controller.abort()
    }, [preserveBridgeReviews])
    return null
  }
  const view = render(<Probe scope="account:" />)
  view.rerender(<Probe scope="account:device-one" />)
  view.rerender(<Probe scope="account:device-two" />)
  expect(reads).toHaveLength(1)
  expect(reads[0]!.signal.aborted).toBe(false)
  view.unmount()
  expect(reads[0]!.signal.aborted).toBe(true)
})

it('keeps confirmed cancellation through old polls, while preserving other jobs and isolating devices', () => {
  const original = job('fixture-request-001'), other = job('fixture-request-002', 'running')
  const initial: AIBridge = { device_id: 'device-one', device_name: 'PC', online: true, last_seen: '', thread_ids: [thread], jobs: [original, other] }
  function Probe({ device }: { device: string }) {
    const [bridge, setBridge] = useState<AIBridge | null>(initial)
    const reviewed = useRef(new Map<string,string>()), revision = useRef(0), request = useRef<AbortController | null>(null)
    const { preserveBridgeReviews, acceptBridgeCancellation } = useAIBridgeReceipts(device, reviewed, revision, request, setBridge)
    return <><output>{bridge?.jobs.map(item => item.status).join(',')}</output><button onClick={() => acceptBridgeCancellation(result([original]))}>确认</button><button onClick={() => setBridge(preserveBridgeReviews(initial))}>旧轮询</button></>
  }
  const view = render(<Probe device="device-one" />)
  fireEvent.click(screen.getByText('确认')); fireEvent.click(screen.getByText('旧轮询'))
  expect(screen.getByRole('status').textContent).toBe('cancelled,running')
  view.rerender(<Probe device="device-two" />); fireEvent.click(screen.getByText('旧轮询'))
  expect(screen.getByRole('status').textContent).toBe('queued,running')
})
