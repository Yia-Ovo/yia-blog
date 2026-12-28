import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIBridgePanel from '../src/components/AIBridgePanel'
import { AIBridgeLiveStatusBar } from '../src/components/AIWorkspaceBanners'
import { aiApi, type AIBridgeJob } from '../src/api/ai'
import { ApiError } from '../src/api/http'
import { saveSession, clearSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import '../src/i18n/ai'

let root: Root, container: HTMLDivElement
const job = (id: string, status: AIBridgeJob['status'] = 'failed'): AIBridgeJob => ({
  id, thread_id: 'fixture-original-thread', executor: 'desktop', status, content: '保留原任务内容 '+id,
  message: '原始诊断 '+id, created_at: '2026-12-12T00:00:00Z', updated_at: '2026-12-12T00:01:00Z',
})
const value = { device_id: 'fixture-device', device_name: 'PC', online: true, last_seen: '', thread_ids: ['fixture-original-thread'], jobs: [] }
const dialog = () => container.querySelector<HTMLDialogElement>('#ai-bridge-dialog')!
const click = async (text: string) => { await act(async () => Array.from(container.querySelectorAll('button')).find(button => button.textContent === text)!.click()) }
async function render(jobs: AIBridgeJob[], onViewOriginal = vi.fn((_id: string) => true), onAcknowledge = vi.fn((_id: string) => Promise.resolve()), actionsBusy = false) {
  await act(async () => root.render(<AIBridgePanel value={value} jobs={jobs} refresh={vi.fn(() => Promise.resolve())} onViewOriginal={onViewOriginal} onAcknowledge={onAcknowledge} actionsBusy={actionsBusy} />))
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('fetch', vi.fn())
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false; this.dispatchEvent(new Event('close')) } },
  })
  clearSession('admin'); clearSession('user'); setLocale('zh-CN')
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => {
  await act(async () => root.unmount()); container.remove(); clearSession('admin'); clearSession('user')
  delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).showModal
  delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).close
  vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers()
})

it('counts only unreviewed failures and keeps original, reviewed and completed records separately', async () => {
  const failed = job('failed'), uncertain = job('uncertain', 'uncertain'), reviewed = { ...job('reviewed'), reviewed_at: '2026-12-12T01:00:00Z' }, completed = job('completed', 'completed')
  const api = { ...job('api'), executor: 'api' as const }
  const original = structuredClone([failed, uncertain, reviewed, completed, api])
  await render([failed, uncertain, reviewed, completed, api])
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 2')
  const pending = container.querySelector<HTMLDetailsElement>('.ai-bridge-review:not(.ai-bridge-reviewed)')!
  const checked = container.querySelector<HTMLDetailsElement>('.ai-bridge-reviewed')!
  expect(pending.open).toBe(false); expect(checked.open).toBe(false)
  expect(pending.querySelectorAll('li')).toHaveLength(2)
  expect(checked.querySelector('summary')?.textContent).toBe('已核对记录（1）')
  expect(checked.textContent).toContain(reviewed.content); expect(checked.textContent).toContain(reviewed.message)
  expect(checked.textContent).toContain('任务未完成')
  expect(checked.querySelectorAll('button')).toHaveLength(1)
  expect(container.querySelector('.ai-bridge-history')?.textContent).toContain(completed.content)
  expect(dialog().textContent).toContain('仅收起提醒，原记录保留，不会重新执行。')
  expect(dialog().textContent).not.toContain(api.content)
  expect([failed, uncertain, reviewed, completed, api]).toEqual(original)
  expect(fetch).not.toHaveBeenCalled()
})

it('closes the panel only when the parent accepts viewing the original chat', async () => {
  const original = job('view'), view = vi.fn((_id: string) => true), review = vi.fn((_id: string) => Promise.resolve())
  await render([original], view, review); await click('电脑在线待核对 1')
  await click('查看原聊天')
  expect(view).toHaveBeenCalledExactlyOnceWith(original.thread_id)
  expect(dialog().open).toBe(false)
  expect(review).not.toHaveBeenCalled(); expect(fetch).not.toHaveBeenCalled()
  expect(original.status).toBe('failed'); expect(original.reviewed_at).toBeUndefined()
})

it.each(['refused', 'failed'])('keeps the panel and its record when viewing is %s', async outcome => {
  const original = job('blocked'), view = vi.fn((_id: string) => { if (outcome === 'failed') throw new Error('读取原聊天失败'); return false })
  await render([original], view); await click('电脑在线待核对 1'); await click('查看原聊天')
  expect(dialog().open).toBe(true)
  expect(dialog().querySelector('[role="alert"]')?.textContent).toBe(outcome === 'failed' ? '读取原聊天失败' : '暂时无法查看原聊天，请稍后重试。')
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 1')
  expect(fetch).not.toHaveBeenCalled()
})

it('deduplicates acknowledgment clicks and waits for parent data without changing the task', async () => {
  const original = job('ack', 'uncertain'), before = structuredClone(original)
  let finish!: () => void
  const pending = new Promise<void>(resolve => { finish = resolve })
  const review = vi.fn((_id: string) => pending), view = vi.fn((_id: string) => true)
  await render([original], view, review); await click('电脑在线待核对 1')
  const button = Array.from(dialog().querySelectorAll('button')).find(button => button.textContent === '已核对，收起提醒')!
  await act(async () => { button.click(); button.click() })
  expect(review).toHaveBeenCalledExactlyOnceWith(original.id)
  expect(dialog().querySelector<HTMLButtonElement>('[aria-label="关闭电脑连接"]')!.disabled).toBe(false)
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 1')
  await act(async () => { finish(); await pending })
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 1')
  expect(original).toEqual(before)
  expect(document.activeElement).toBe(dialog().querySelector('header button'))
  await render([{ ...original, reviewed_at: '2026-12-12T01:00:00Z' }], view, review)
  expect(container.querySelector('.ai-bridge-review-count')).toBeNull()
  expect(container.querySelector('.ai-bridge-review:not(.ai-bridge-reviewed)')).toBeNull()
  expect(container.querySelector('.ai-bridge-reviewed')?.textContent).toContain(original.content)
  expect(container.querySelector('.ai-bridge-reviewed')?.textContent).toContain(original.message)
  expect(container.querySelector('.ai-bridge-reviewed')?.textContent).toContain('执行状态待本机核对')
  expect(fetch).not.toHaveBeenCalled()
})

it('keeps failed acknowledgment visible and allows another explicit attempt', async () => {
  const original = job('failed-ack'), review = vi.fn((_id: string) => Promise.reject(new Error('核对回执丢失')))
  await render([original], undefined, review); await click('电脑在线待核对 1'); await click('已核对，收起提醒')
  expect(dialog().open).toBe(true)
  expect(dialog().querySelector('[role="alert"]')?.textContent).toBe('核对回执丢失')
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 1')
  expect(original.reviewed_at).toBeUndefined(); expect(original.status).toBe('failed')
  await click('已核对，收起提醒'); expect(review).toHaveBeenCalledTimes(2)
  expect(fetch).not.toHaveBeenCalled()
})

it('allows closing while acknowledgment is pending and ignores its return after unmount', async () => {
  let reject!: (error: Error) => void
  const pending = new Promise<void>((_resolve, rejectPending) => { reject = rejectPending })
  const review = vi.fn((_id: string) => pending)
  await render([job('old')], undefined, review); await click('电脑在线待核对 1'); await click('已核对，收起提醒')
  await act(async () => dialog().querySelector<HTMLButtonElement>('[aria-label="关闭电脑连接"]')!.click())
  expect(dialog().open).toBe(false)
  await act(async () => root.unmount()); root = createRoot(container)
  await render([job('new')])
  await act(async () => reject(new Error('旧组件迟到失败')))
  expect(dialog().open).toBe(false)
  expect(dialog().querySelector('[role="alert"]')).toBeNull()
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 1')
  expect(fetch).not.toHaveBeenCalled()
})

it('respects parent busy state while retaining the close control', async () => {
  const view = vi.fn((_id: string) => true), review = vi.fn((_id: string) => Promise.resolve())
  await render([job('busy')], view, review, true); await click('电脑在线待核对 1')
  expect(Array.from(dialog().querySelectorAll<HTMLButtonElement>('.ai-bridge-review-actions button')).every(button => button.disabled)).toBe(true)
  await click('查看原聊天'); await click('已核对，收起提醒')
  expect(view).not.toHaveBeenCalled(); expect(review).not.toHaveBeenCalled()
  await act(async () => dialog().querySelector<HTMLButtonElement>('[aria-label="关闭电脑连接"]')!.click())
  expect(dialog().open).toBe(false)
})

it('posts only the original job ID to the administrator review endpoint', async () => {
  saveSession('admin', { token: 'review-api-fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  const original = { ...job('api-review'), reviewed_at: '2026-12-12T01:00:00Z' }
  vi.mocked(fetch).mockResolvedValue(new Response(JSON.stringify({ code: 200, data: original })))
  expect(await aiApi.reviewBridge(original.id)).toEqual(original)
  expect(fetch).toHaveBeenCalledOnce()
  const [url, options] = vi.mocked(fetch).mock.calls[0]!
  expect(String(url)).toBe('/api/blog/v1/admin/ai/bridge/review')
  expect(options!.method).toBe('POST')
  expect(JSON.parse(options!.body as string)).toEqual({ id: original.id })
  expect((options!.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer review-api-fixture')
  expect((options!.headers as Record<string, string>)['Authorization']).toBeUndefined()
})

it('keeps the public review validation message instead of pretending success', async () => {
  saveSession('admin', { token: 'review-api-fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  vi.mocked(fetch).mockResolvedValue(new Response(JSON.stringify({ code: 400, data: null, msg: '此任务当前不可核对' })))
  await expect(aiApi.reviewBridge('api-review')).rejects.toThrow('此任务当前不可核对')
  expect(fetch).toHaveBeenCalledOnce()
})

it.each([
  ['仅可确认电脑端失败或待核对记录。', 'Only failed PC records or records awaiting verification can be marked as checked.'],
  ['接续记录不存在。', 'The continuation record was not found.'],
])('translates a public action validation error in English: %s', async (source, expected) => {
  setLocale('en')
  const original = job('translated-review'), review = vi.fn((_id: string) => Promise.reject(new ApiError(400, source)))
  await render([original], undefined, review)
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-open')!.click())
  await click('Checked, dismiss reminder')
  expect(dialog().querySelector('[role="alert"]')?.textContent).toBe(expected)
  expect(dialog().querySelector('[role="alert"]')?.textContent).not.toContain(source)
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('To check 1')
  expect(dialog().textContent).toContain('PC online means the connection is available. Check each record’s status for the task result.')
  expect(original.status).toBe('failed'); expect(original.reviewed_at).toBeUndefined()
  expect(review).toHaveBeenCalledExactlyOnceWith(original.id)
  expect(fetch).not.toHaveBeenCalled()
})

it('folds setup guide when paired and expands it when unpaired', async () => {
  await render([])
  const pairedSetup = dialog().querySelector<HTMLDetailsElement>('.ai-bridge-setup')!
  expect(pairedSetup).not.toBeNull()
  expect(pairedSetup.open).toBe(false)
  expect(dialog().textContent).toContain('当前没有待核对或近期同步记录。')

  // 手动展开后在同配对状态下重渲染仍保持展开
  await act(async () => {
    pairedSetup.open = true
    pairedSetup.dispatchEvent(new Event('toggle'))
  })
  await render([])
  expect(dialog().querySelector<HTMLDetailsElement>('.ai-bridge-setup')!.open).toBe(true)

  const unpaired = { ...value, device_id: '', device_name: '', online: false }
  await act(async () => root.render(
    <AIBridgePanel value={unpaired} jobs={[]} refresh={vi.fn(() => Promise.resolve())} onViewOriginal={vi.fn(() => true)} onAcknowledge={vi.fn(() => Promise.resolve())} />,
  ))
  const unpairedSetup = dialog().querySelector<HTMLDetailsElement>('.ai-bridge-setup')!
  expect(unpairedSetup.open).toBe(true)
  expect(unpairedSetup.textContent).toContain('生成配对码')
})

async function renderStatus(pending: AIBridgeJob[], problem: AIBridgeJob | null = null, details = vi.fn()) {
  await act(async () => root.render(<AIBridgeLiveStatusBar bridge={value} pendingDesktopJobs={pending} latestDesktopProblem={problem} onDetails={details} />))
}

it('hides the complete live notice even when the task has no diagnostic text', async () => {
  const current = { ...job('running', 'running'), message: '' }, details = vi.fn()
  await renderStatus([current], null, details)
  expect(container.querySelector('.ai-bridge-live-status')?.textContent).toContain('Codex 正在本机处理')
  await click('收起提示（保留状态）')
  expect(container.querySelector('.ai-bridge-live-status')).toBeNull()
  expect(container.querySelector('[role="status"]')).toBeNull()
  expect(details).not.toHaveBeenCalled(); expect(fetch).not.toHaveBeenCalled()
  expect(current.status).toBe('running')
})

it('keeps a manual collapse through polling and queue growth, but shows the next current task', async () => {
  const current = job('current', 'running')
  await renderStatus([current]); await click('收起提示（保留状态）')
  await renderStatus([job('queued-next', 'queued'), { ...current, message: '新的进度', updated_at: 'later' }])
  expect(container.querySelector('.ai-bridge-live-status')).toBeNull()
  await renderStatus([job('queued-next', 'running')])
  expect(container.querySelector('.ai-bridge-live-status')).not.toBeNull()
  expect(fetch).not.toHaveBeenCalled()
})

it('shows a new failure state after collapse without treating a message refresh as a new warning', async () => {
  const failed = job('failure', 'failed')
  await renderStatus([], failed); await click('收起提示（保留状态）')
  await renderStatus([], { ...failed, message: '补充诊断' })
  expect(container.querySelector('.ai-bridge-live-status')).toBeNull()
  await renderStatus([], { ...failed, status: 'uncertain' })
  expect(container.querySelector('.ai-bridge-live-status')?.textContent).toContain('状态待本机核对')
  expect(fetch).not.toHaveBeenCalled()
})

it('automatically hides a terminal warning after thirty seconds while preserving its record', async () => {
  vi.useFakeTimers()
  const failed = job('terminal-warning', 'failed')
  await renderStatus([], failed)
  await act(async () => { await vi.advanceTimersByTimeAsync(30000) })
  expect(container.querySelector('.ai-bridge-live-status')).toBeNull()
  expect(failed.status).toBe('failed'); expect(failed.reviewed_at).toBeUndefined()
})

it('opens pending and review records from the compact icon without sending or acknowledging', async () => {
  const running = job('pending-icon', 'running'), failed = job('review-icon'), api = { ...job('api', 'queued'), executor: 'api' as const }
  const onView = vi.fn((_id: string) => true), onReview = vi.fn((_id: string) => Promise.resolve())
  const original = structuredClone([running, failed, api])
  await act(async () => root.render(<AIBridgePanel compact value={value} jobs={[running, failed, api]} refresh={vi.fn(() => Promise.resolve())} onViewOriginal={onView} onAcknowledge={onReview} />))
  const trigger = container.querySelector<HTMLButtonElement>('.ai-bridge-open-compact')!
  expect(trigger.getAttribute('aria-label')).toBe('查看任务详情')
  expect(trigger.querySelector('small')?.textContent).toBe('2')
  await act(async () => trigger.click())
  expect(dialog().open).toBe(true)
  const pending = dialog().querySelector<HTMLDetailsElement>('.ai-bridge-pending-records')!
  expect(pending.open).toBe(true); expect(pending.textContent).toContain(running.content)
  expect(dialog().querySelector<HTMLDetailsElement>('.ai-bridge-review:not(.ai-bridge-pending-records)')?.open).toBe(true)
  expect(dialog().textContent).toContain(failed.content)
  expect(dialog().textContent).not.toContain(api.content)
  expect(dialog().textContent).not.toContain('当前没有待核对或近期同步记录')
  expect(onView).not.toHaveBeenCalled(); expect(onReview).not.toHaveBeenCalled(); expect(fetch).not.toHaveBeenCalled()
  expect([running, failed, api]).toEqual(original)
  await act(async () => pending.querySelector<HTMLButtonElement>('button')!.click())
  expect(onView).toHaveBeenCalledExactlyOnceWith(running.thread_id)
  expect(dialog().open).toBe(false); expect(onReview).not.toHaveBeenCalled()
})

it('reopens for a new review problem during another pending task, but not for progress or problem removal', async () => {
  const current = job('processing', 'running'), failure = job('new-failure', 'failed')
  await renderStatus([current]); await click('收起提示（保留状态）')
  await renderStatus([current], failure)
  expect(container.querySelector('.ai-bridge-live-status')).not.toBeNull()
  expect(container.querySelector('.ai-bridge-problem-hint')?.textContent).toContain('任务未完成')
  await click('收起提示（保留状态）')
  await renderStatus([{ ...current, message: '进度更新' }], { ...failure, message: '诊断更新' })
  expect(container.querySelector('.ai-bridge-live-status')).toBeNull()
  await renderStatus([current], null)
  expect(container.querySelector('.ai-bridge-live-status')).toBeNull()
  await renderStatus([current], { ...failure, status: 'uncertain' })
  expect(container.querySelector('.ai-bridge-problem-hint')?.textContent).toContain('状态待本机核对')
  expect(fetch).not.toHaveBeenCalled()
})
