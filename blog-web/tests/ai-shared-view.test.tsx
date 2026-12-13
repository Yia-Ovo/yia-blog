import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import type { AIConversation, AIMessage, AISharedView } from '../src/api/ai'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const recordID = 'shared-go-interview'
const reply = (data: unknown) => new Response(JSON.stringify({ code: 200, data }))
const localMessage = (id: string, content: string, minute = 0): AIMessage => ({ id, role: 'assistant', content, status: 'completed', create_at: `2026-12-07T10:${String(minute).padStart(2, '0')}:00Z`, sources: [] })
const sharedMessage = (id: string, source: 'claude' | 'codex' | 'web', content: string, minute = 0): AISharedView['messages'][number] => ({ id, source, role: 'assistant', content, create_at: `2026-12-07T10:${String(minute).padStart(2, '0')}:00Z` })
const sharedPage = (messages: AISharedView['messages'], fields: Partial<AISharedView> = {}): AISharedView => ({ revision: 1, context: '示例接续点', context_hash: 'fixture-context', total: messages.length, next_before: 0, messages, ...fields })
const boundConversation = (): AIConversation => ({ id: 'shared-web-fixture-001', title: '三端面试', context_mode: 'project', shared_record_id: recordID, model_key: 'gemini', update_at: '2026-12-07T10:03:00Z', messages: [localMessage('local-web-answer', '网页已有回答', 2)] })
const summary = (value: AIConversation) => ({ ...value, messages: undefined })
const deferred = () => {
  let resolve!: (value: Response) => void
  const promise = new Promise<Response>(finish => { resolve = finish })
  return { promise, resolve }
}

let root: Root, container: HTMLDivElement
let conversations: AIConversation[], record: AISharedView
let details: Map<string, AIConversation>
let requests: { url: URL; options: RequestInit }[]
let intercept: ((url: URL, options: RequestInit) => Response | undefined | Promise<Response | undefined>) | undefined

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('matchMedia', vi.fn((query: string) => ({ matches: false, media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  saveSession('admin', { token: 'shared-view-fixture', expire: '', data: { id: 1, status: 1, role: 0, avatar: '' } })
  conversations = []; record = sharedPage([]); details = new Map(); requests = []; intercept = undefined
  vi.stubGlobal('fetch', vi.fn(async (input: string, options: RequestInit) => {
    const url = new URL(input, 'http://localhost')
    expect(url.pathname.startsWith('/api/blog/v1/admin/ai/')).toBe(true)
    expect((options.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer shared-view-fixture')
    requests.push({ url, options })
    const custom = await intercept?.(url, options)
    if (custom) return custom
    if (url.pathname.endsWith('/overview')) return reply({ model: 'GPT fixture', models: [{ id: 'default', name: 'GPT', model: 'fixture' }, { id: 'gemini', name: 'Gemini', model: 'fixture-gemini' }, { id: 'cc', name: 'CC', model: 'fixture-cc' }], private_knowledge_enabled: true, conversations: conversations.map(summary), memory: '', daily_limit: 50, used: 0, knowledge_documents: 2 })
    if (url.pathname.endsWith('/imports')) return reply([])
    if (url.pathname.endsWith('/bridge')) return reply({ device_id: 'fixture-device', device_name: 'fixture', online: true, thread_ids: [], jobs: [], files_enabled: true })
    if (url.pathname.endsWith('/shared')) return reply(record)
    if (url.pathname.endsWith('/conversation')) {
      const value = details.get(url.searchParams.get('id') || '')
      if (!value) throw new Error('Unexpected conversation in fixture')
      return reply(value)
    }
    throw new Error('Unexpected fixture endpoint: ' + url.pathname)
  }))
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount()); container.remove()
  clearSession('admin'); clearSession('user'); setLocale('zh-CN')
  vi.restoreAllMocks(); vi.unstubAllGlobals(); vi.useRealTimers()
  delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).showModal
  delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).close
})
const open = async () => { await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>)) }
const field = () => container.querySelector<HTMLTextAreaElement>('#ai-question')!
const articles = () => Array.from(container.querySelectorAll<HTMLElement>('.ai-message'))
const sharedEntry = () => Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar button')).find(button => button.textContent?.trim() === '模拟面试')!
const sharedReads = () => requests.filter(request => request.url.pathname.endsWith('/shared'))
const posts = () => requests.filter(request => request.options.method === 'POST')
const tick = async () => { await act(async () => { await vi.advanceTimersByTimeAsync(5000) }) }
async function draft(text: string) {
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(field(), text)
    field().dispatchEvent(new Event('input', { bubbles: true }))
  })
}
async function click(text: string) {
  const button = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(value => value.textContent?.trim() === text)
  expect(button).toBeDefined()
  await act(async () => button!.click())
}
const submit = async () => { await act(async () => field().form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))) }

it('opens the fixed shared entry only on demand, reuses the independent Gemini conversation, and updates all sources without duplicate web answers', async () => {
  const bound = boundConversation()
  conversations = [bound, { ...bound, id: 'imported-shared-copy', title: '同名导入副本', origin_import_id: 'missing-original', model_key: 'default' }]
  details.set(bound.id, bound)
  const originalMessages = [sharedMessage('cc-answer', 'claude', 'CC 接续题目'), sharedMessage('codex-answer', 'codex', 'Codex 接续进度', 1), sharedMessage('web-local-web-answer', 'web', '网页已有回答', 2)]
  record = sharedPage(originalMessages)
  await open()
  expect(sharedEntry()).toBeDefined()
  expect(sharedReads()).toHaveLength(0)
  expect(posts()).toHaveLength(0)
  await act(async () => sharedEntry().click())
  expect(container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.getAttribute('data-model-key')).toBe('gemini')
  expect(requests.filter(request => request.url.pathname.endsWith('/conversation')).map(request => request.url.searchParams.get('id'))).toEqual([bound.id])
  expect(articles()).toHaveLength(3)
  expect(articles().filter(item => item.textContent?.includes('网页已有回答'))).toHaveLength(1)
  expect(articles().map(item => item.querySelector('.ai-message-label')?.textContent)).toEqual(expect.arrayContaining(['Y.CC', 'Y.Codex', 'Y.网页']))
  await draft('保留输入，继续阅读旧消息')
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
  let height = 900
  Object.defineProperties(pane, { clientHeight: { configurable: true, value: 300 }, scrollHeight: { configurable: true, get: () => height }, scrollTop: { configurable: true, writable: true, value: 200 } })
  await act(async () => pane.dispatchEvent(new Event('scroll')))
  height = 1100
  record = sharedPage([...originalMessages, sharedMessage('cc-new-answer', 'claude', 'CC 最新一题', 4)], { revision: 2 })
  await tick()
  expect(sharedReads()).toHaveLength(2)
  expect(articles()).toHaveLength(4)
  expect(articles().filter(item => item.textContent?.includes('网页已有回答'))).toHaveLength(1)
  expect(pane.scrollTop).toBe(200)
  expect(field().value).toBe('保留输入，继续阅读旧消息')
  expect(posts()).toHaveLength(0)
})

it('reads shared history without creating a conversation and keeps the first send binding, model and request IDs after a lost receipt', async () => {
  let accepted: AIConversation | undefined
  const bodies: Record<string, unknown>[] = []
  intercept = (url, options) => {
    if (!url.pathname.endsWith('/send')) return undefined
    const body = JSON.parse(options.body as string) as Record<string, unknown>; bodies.push(body)
    accepted = { ...boundConversation(), id: String(body.conversation_id), messages: [localMessage('new-web-answer', '新网页回答')] }
    conversations = [accepted]; details.set(accepted.id, accepted)
    if (bodies.length === 1) throw new TypeError('fixture lost receipt')
    return reply(accepted)
  }
  await open(); await act(async () => sharedEntry().click())
  expect(sharedReads()).toHaveLength(1)
  expect(requests.filter(request => request.url.pathname.endsWith('/conversation'))).toHaveLength(0)
  expect(posts()).toHaveLength(0)
  const model = container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!
  await act(async () => model.click())
  await act(async () => document.querySelector<HTMLButtonElement>('.ai-model-picker-options [data-model-key="gemini"]')!.click())
  await draft('这次网页回答')
  await submit()
  expect(field().value).toBe('这次网页回答')
  expect(bodies).toHaveLength(1)
  await submit()
  expect(bodies).toHaveLength(2)
  expect(bodies[1]).toEqual(bodies[0])
  expect(bodies[0]).toMatchObject({ shared_record_id: recordID, context_mode: 'project', model_key: 'gemini', content: '这次网页回答' })
  expect(bodies[0]).not.toHaveProperty('import_id')
  expect(field().value).toBe('')
  expect(articles().some(item => item.textContent?.includes('新网页回答'))).toBe(true)
})

it('keeps a normal conversation on its existing route without reading shared history or sending a shared binding', async () => {
  const ordinary: AIConversation = { id: 'ordinary-web-fixture', title: '普通对话', context_mode: 'general', model_key: 'default', update_at: '2026-12-07T10:00:00Z', messages: [] }
  conversations = [ordinary]; details.set(ordinary.id, ordinary)
  let body: Record<string, unknown> | undefined
  intercept = (url, options) => {
    if (!url.pathname.endsWith('/send')) return undefined
    body = JSON.parse(options.body as string) as Record<string, unknown>
    return reply({ ...ordinary, messages: [localMessage('ordinary-answer', '普通回答')] })
  }
  await open()
  const saved = Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-conversation-list button')).find(button => button.querySelector('strong')?.textContent === ordinary.title)!
  await act(async () => saved.click()); await draft('普通问题'); await submit()
  expect(body).toMatchObject({ conversation_id: ordinary.id, context_mode: 'general', content: '普通问题' })
  expect(body).not.toHaveProperty('shared_record_id')
  expect(sharedReads()).toHaveLength(0)
  expect(posts()).toHaveLength(1)
})

it('prepends earlier shared messages without losing the reading position or draft and keeps them through later polling', async () => {
  const latest = [sharedMessage('recent-1', 'claude', '较新一题', 2), sharedMessage('recent-2', 'web', '较新网页回答', 3)]
  const older = [sharedMessage('older-1', 'codex', '已展开旧题'), sharedMessage('older-2', 'claude', '已展开旧回答', 1)]
  record = sharedPage(latest, { total: 4, next_before: 2 })
  intercept = url => url.pathname.endsWith('/shared') && url.searchParams.get('before') === '2' ? reply(sharedPage(older, { total: 4 })) : undefined
  await open(); await act(async () => sharedEntry().click()); await draft('分页保留的输入')
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
  Object.defineProperties(pane, { clientHeight: { configurable: true, value: 300 }, scrollHeight: { configurable: true, get: () => 500 + articles().length * 200 }, scrollTop: { configurable: true, writable: true, value: 100 } })
  await act(async () => pane.dispatchEvent(new Event('scroll')))
  await click('加载更早消息')
  expect(articles()).toHaveLength(4)
  expect(pane.scrollTop).toBe(500)
  expect(field().value).toBe('分页保留的输入')
  await tick()
  expect(articles()).toHaveLength(4)
  expect(articles()[0]?.textContent).toContain('已展开旧题')
  expect(pane.scrollTop).toBe(500)
  expect(field().value).toBe('分页保留的输入')
})

it('cancels shared reads on retry or leaving without locking pagination, accepting late snapshots or losing the draft', async () => {
  const initial = deferred(), cancelledByRetry = deferred(), older = deferred()
  let first = true, failLatest = false, oldReads = 0
  let initialSignal: AbortSignal | undefined, retrySignal: AbortSignal | undefined, olderSignal: AbortSignal | undefined
  record = sharedPage([sharedMessage('current', 'claude', '当前共享题目', 2)], { total: 3, next_before: 2 })
  intercept = (url, options) => {
    if (!url.pathname.endsWith('/shared')) return undefined
    if (url.searchParams.get('before') === '2') {
      if (++oldReads === 1) { retrySignal = options.signal as AbortSignal; return cancelledByRetry.promise }
      olderSignal = options.signal as AbortSignal; return older.promise
    }
    if (first) { first = false; initialSignal = options.signal as AbortSignal; return initial.promise }
    if (failLatest) throw new TypeError('fixture latest page unavailable')
    return undefined
  }
  await open(); await draft('切离仍保留'); await act(async () => sharedEntry().click()); await click('新建对话')
  expect(initialSignal?.aborted).toBe(true)
  await act(async () => { initial.resolve(reply(sharedPage([sharedMessage('late-initial', 'claude', '不应显示的初始快照')]))); await initial.promise })
  expect(articles()).toHaveLength(0)
  expect(field().value).toBe('切离仍保留')
  await act(async () => sharedEntry().click()); await click('加载更早消息')
  failLatest = true; await tick()
  expect(articles()).toHaveLength(1)
  failLatest = false; await click('重新加载')
  expect(retrySignal?.aborted).toBe(true)
  await act(async () => { cancelledByRetry.resolve(reply(sharedPage([sharedMessage('cancelled-page', 'codex', '重试取消的旧页')], { total: 3 }))); await cancelledByRetry.promise })
  expect(container.querySelector<HTMLButtonElement>('.ai-import-banner .ai-tool-button')!.disabled).toBe(false)
  expect(container.textContent).not.toContain('重试取消的旧页')
  await click('加载更早消息'); await click('新建对话')
  expect(olderSignal?.aborted).toBe(true)
  const reads = sharedReads().length
  await act(async () => { older.resolve(reply(sharedPage([sharedMessage('late-older', 'codex', '不应显示的旧页')], { total: 3 }))); await older.promise })
  await tick()
  expect(sharedReads()).toHaveLength(reads)
  expect(articles()).toHaveLength(0)
  expect(container.textContent).not.toContain('不应显示')
  expect(field().value).toBe('切离仍保留')
})

it('waits for the newest of two delayed directory responses before showing origin copies while keeping the independent shared entry usable', async () => {
  const initial = deferred(), refresh = deferred()
  const active = { id: 'active-codex-original', title: '当前本地聊天', updated_at: '2026-12-07T10:00:00Z', total_messages: 1, next_before: 0 }
  const bound = boundConversation()
  const known: AIConversation = { id: 'known-origin-web-copy', title: '有效网页副本', context_mode: 'project', origin_import_id: active.id, update_at: bound.update_at }
  const unknown = { ...known, id: 'unknown-origin-web-copy', title: '未知网页副本', origin_import_id: 'unknown-origin-0001' }
  conversations = [bound, known, unknown]; details.set(bound.id, bound)
  let imports = 0
  intercept = url => url.pathname.endsWith('/imports') ? ++imports === 1 ? initial.promise : imports === 2 ? refresh.promise : reply([active]) : undefined
  await open()
  expect(imports).toBe(2)
  expect(container.querySelector('.ai-sidebar .ai-conversation-list')?.textContent).not.toContain('网页副本')
  expect(sharedEntry()).toBeDefined()
  await act(async () => { initial.resolve(reply([active])); await initial.promise })
  expect(container.querySelector('.ai-sidebar .ai-conversation-list')?.textContent).not.toContain('网页副本')
  await act(async () => sharedEntry().click())
  expect(sharedReads()).toHaveLength(1)
  expect(posts()).toHaveLength(0)
  await act(async () => { refresh.resolve(reply([active])); await refresh.promise })
  expect(container.querySelector('.ai-sidebar .ai-conversation-list')?.textContent).toContain('有效网页副本')
  expect(container.querySelector('.ai-sidebar .ai-conversation-list')?.textContent).not.toContain('未知网页副本')
  expect(sharedEntry().getAttribute('aria-pressed')).toBe('true')
  expect(container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe('模拟面试')
})
