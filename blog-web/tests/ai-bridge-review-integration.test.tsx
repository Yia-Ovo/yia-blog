import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { saveSession, clearSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import type { AIBridgeJob } from '../src/api/ai'

let root: Root, container: HTMLDivElement
const thread = { id: 'review-original-0001', title: 'Original fixture', updated_at: '2026-12-12T00:00:00Z', total_messages: 1, next_before: 0, messages: [{ id: 'u1', role: 'user', status: 'completed', content: 'Original content', sources: [] }] }
const failed: AIBridgeJob = { id: 'review-request-0001', thread_id: thread.id, executor: 'desktop', status: 'uncertain', content: 'Old task', message: 'Original diagnostic', created_at: '2026-12-12T00:00:00Z', updated_at: '2026-12-12T00:01:00Z' }
const queued: AIBridgeJob = { ...failed, id: 'queued-request-0001', status: 'queued', content: 'Queued task', message: '' }
const reviewed = { ...failed, reviewed_at: '2026-12-12T08:00:00Z' }
const reply = (data: unknown, code = 200) => new Response(JSON.stringify({ code, data }))
const bridge = (jobs: AIBridgeJob[]) => ({ device_id: 'review-device-0001', device_name: 'PC', online: true, thread_ids: [thread.id], jobs })
function basic(url: string) {
  if (url.endsWith('/overview')) return reply({ model: 'fixture', daily_limit: 50, used: 0, private_knowledge_enabled: true, knowledge_documents: 0, memory: '', conversations: [] })
  if (url.endsWith('/imports')) return reply([thread])
  if (url.includes('/import?')) return reply(thread)
  throw new Error('Unexpected fixture request: ' + url)
}
async function openOriginal() {
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!.click())
}
async function openPanel() { await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-open')!.click()) }
async function markReviewed() { await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-review:not(.ai-bridge-reviewed) .ai-bridge-review-actions button:last-child')!.click()) }
async function changeDraft(value: string) {
  const input = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  await act(async () => { Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, value); input.dispatchEvent(new Event('input', { bubbles: true })) })
}
async function submit() { await act(async () => container.querySelector<HTMLTextAreaElement>('#ai-question')!.form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))) }

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true); vi.useFakeTimers()
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function(this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function(this: HTMLDialogElement) { this.open = false; this.dispatchEvent(new Event('close')) } },
  })
  clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  saveSession('admin', { token: 'owner-fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => { await act(async () => root.unmount()); container.remove(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

it('keeps reviewed metadata through late polls while accepting another task progress', async () => {
  let hold = false, resolveOld!: (response: Response) => void, progress = false
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith('/bridge/review')) { expect(JSON.parse(options.body as string)).toEqual({ id: failed.id }); return reply(reviewed) }
    if (url.endsWith('/bridge')) {
      if (hold) { hold = false; return new Promise<Response>(resolve => { resolveOld = resolve }) }
      return reply(bridge([failed, progress ? { ...queued, status: 'running' } : queued]))
    }
    return basic(url)
  }))
  await openOriginal(); await changeDraft('Keep this draft')
  hold = true; await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  await openPanel(); await markReviewed()
  expect(container.querySelector('.ai-bridge-review-count')).toBeNull()
  expect(container.querySelector('.ai-bridge-reviewed')?.textContent).toContain(failed.content)
  await act(async () => resolveOld(reply(bridge([failed, queued]))))
  expect(container.querySelector('.ai-bridge-review-count')).toBeNull()
  progress = true; await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(container.querySelector('.ai-bridge-review-count')).toBeNull()
  expect(container.querySelector('.ai-bridge-pending')?.textContent).toContain('电脑正在回答')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('Keep this draft')
  expect(vi.mocked(fetch).mock.calls.filter(([, options]) => options?.method === 'POST').map(([url]) => url)).toEqual(['/api/blog/v1/admin/ai/bridge/review'])
  expect(failed.status).toBe('uncertain'); expect(failed.reviewed_at).toBeUndefined()
})

it('views and reviews the original without losing an unconfirmed send request', async () => {
  const sends: unknown[] = []
  let detailReads = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith('/bridge/send')) { sends.push(JSON.parse(options.body as string)); throw new TypeError('Fixture lost receipt') }
    if (url.endsWith('/bridge/review')) return reply(reviewed)
    if (url.endsWith('/bridge')) return reply(bridge([failed]))
    if (url.includes('/import?')) detailReads++
    return basic(url)
  }))
  await openOriginal(); await changeDraft('Keep the original request'); await submit()
  const before = detailReads
  await openPanel()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-review-actions button:first-child')!.click())
  expect(container.querySelector<HTMLDialogElement>('#ai-bridge-dialog')!.open).toBe(false)
  expect(detailReads).toBe(before); expect(sends).toHaveLength(1)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('Keep the original request')
  await openPanel(); await markReviewed(); await submit()
  expect(sends).toHaveLength(2); expect(sends[1]).toEqual(sends[0])
  expect(container.querySelector('.ai-bridge-review-count')).toBeNull()
})

it('leaves a failed review visible and retries only the review endpoint', async () => {
  let rejected = true
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge/review')) return rejected ? reply(null, 500) : reply(reviewed)
    if (url.endsWith('/bridge')) return reply(bridge([failed]))
    return basic(url)
  }))
  await openOriginal(); await openPanel(); await markReviewed()
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toContain('1')
  expect(container.querySelector('.ai-bridge-review [role="alert"]')).not.toBeNull()
  expect(container.querySelector('.ai-bridge-reviewed')).toBeNull()
  rejected = false; await markReviewed()
  expect(container.querySelector('.ai-bridge-review-count')).toBeNull()
  const posts = vi.mocked(fetch).mock.calls.filter(([, options]) => options?.method === 'POST')
  expect(posts).toHaveLength(2); expect(posts.every(([url]) => String(url).endsWith('/bridge/review'))).toBe(true)
})

it('does not apply an old account review receipt to the replacement account', async () => {
  let resolveReview!: (response: Response) => void
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge/review')) return new Promise<Response>(resolve => { resolveReview = resolve })
    if (url.endsWith('/bridge')) return reply(bridge([failed]))
    return basic(url)
  }))
  await openOriginal(); await openPanel(); await markReviewed()
  await act(async () => saveSession('admin', { token: 'replacement-owner', expire: '', data: { id: 2, role: 0, status: 1, avatar: '' } }))
  await act(async () => resolveReview(reply(reviewed)))
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!.click())
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toContain('1')
  expect(container.querySelector('.ai-bridge-reviewed')).toBeNull()
  expect(vi.mocked(fetch).mock.calls.filter(([url]) => String(url).endsWith('/bridge/review'))).toHaveLength(1)
})
