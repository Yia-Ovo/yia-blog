import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import * as attachmentTools from '../src/lib/aiAttachments'

const threads = Array.from({ length: 6 }, (_, index) => ({
  id: `active-original-000${index}`, title: `当前聊天 ${index + 1}`,
  updated_at: '2026-12-06T08:00:00Z', total_messages: 1, next_before: 0,
  messages: [{ id: `message-${index}`, role: 'user', content: `保留的消息 ${index + 1}`, status: 'completed', sources: [] }],
}))
const original = threads[0]!
const copy = { id: 'saved-web-copy-0001', title: '原聊天的网页副本', context_mode: 'project', origin_import_id: original.id,
  messages: [{ id: 'copy-message', role: 'assistant', content: '网页副本已有回答', status: 'completed', sources: [] }] }
const overview = (conversations: unknown[] = []) => ({ model: 'fixture', private_knowledge_enabled: true,
  conversations, memory: '', daily_limit: 50, used: 0, knowledge_documents: 0 })
const bridge = () => ({ device_id: 'paired-device-0001', device_name: 'PC', online: true,
  thread_ids: threads.map(item => item.id), jobs: [], files_enabled: true })
const reply = (data: unknown, code = 200) => new Response(JSON.stringify({ code, data }))
let root: Root, container: HTMLDivElement

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.useFakeTimers()
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  saveSession('admin', { token: 'catalog-owner-fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => {
  await act(async () => root.unmount()); container.remove(); clearSession('admin')
  vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers()
})
const open = async () => { await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>)) }
const tick = async () => { await act(async () => { await vi.advanceTimersByTimeAsync(5000) }) }
const localButtons = () => Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-import-rail nav button'))
const choose = async (index = 0) => { await act(async () => localButtons()[index]!.click()) }
const input = () => container.querySelector<HTMLTextAreaElement>('#ai-question')!
const draft = async (value: string) => { await act(async () => {
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input(), value)
  input().dispatchEvent(new Event('input', { bubbles: true }))
}) }
const submit = async () => { await act(async () => input().form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))) }
const basic = (url: string) => {
  if (url.endsWith('/bridge')) return reply(bridge())
  if (url.includes('/overview')) return reply(overview())
  if (url.includes('/imports')) return reply(threads)
  if (url.includes('/import?')) {
    const id = new URL(url, 'http://localhost').searchParams.get('id')
    return reply(threads.find(item => item.id === id))
  }
  throw new Error('Unexpected request: ' + url)
}

it('shows the complete six-chat active directory without truncating it', async () => {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => basic(url)))
  await open()
  expect(localButtons().map(button => button.querySelector('strong')?.textContent)).toEqual(threads.map(item => item.title))
  expect(container.querySelectorAll('.ai-import-rail nav button')).toHaveLength(12) // 桌面与手机历史共用同一目录。
  expect(vi.mocked(fetch).mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
})

it('clears a recovered directory error without selecting a local chat and preserves the draft', async () => {
  let failed = true
  vi.stubGlobal('fetch', vi.fn(async (url: string) => url.includes('/imports') && failed ? reply(null, 500) : basic(url)))
  await open(); await draft('刷新时保留这段输入')
  expect(container.querySelector('.ai-sidebar .form-error')?.textContent).toContain('服务暂时不可用')
  failed = false; await tick()
  expect(container.querySelector('.ai-sidebar .form-error')).toBeNull()
  expect(localButtons()).toHaveLength(6)
  expect(input().value).toBe('刷新时保留这段输入')
})

it('keeps a detail error visible when the independent directory refresh succeeds', async () => {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => url.includes('/import?') ? reply(null, 500) : basic(url)))
  await open(); await choose(); await tick()
  expect(localButtons()).toHaveLength(6)
  expect(container.querySelector('.ai-chat .form-error')?.textContent).toContain('服务暂时不可用')
})

it('ignores an older failed directory request after the newer directory succeeds', async () => {
  let rejectOld!: (cause: Error) => void
  let reads = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/imports') && ++reads === 1) return new Promise<Response>((_, reject) => { rejectOld = reject })
    return basic(url)
  }))
  await open()
  expect(localButtons()).toHaveLength(6)
  await act(async () => rejectOld(new Error('迟到的旧目录失败')))
  expect(container.querySelector('.ai-sidebar .form-error')).toBeNull()
  expect(localButtons()).toHaveLength(6)
})

it('starts a general conversation after viewing an original project chat', async () => {
  let body: Record<string, unknown> | undefined
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/send')) { body = JSON.parse(options.body as string); return reply({ id: body!.conversation_id, title: '普通问题', context_mode: 'general', messages: [] }) }
    if (url.includes('/conversation')) return reply({ id: body?.conversation_id, title: '普通问题', context_mode: 'general', messages: [] })
    return basic(url)
  }))
  await open(); await choose()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar .ai-new-thread')!.click())
  await draft('这是普通问题'); await submit()
  expect(body).toMatchObject({ context_mode: 'general', content: '这是普通问题' })
  expect(body).not.toHaveProperty('import_id')
  expect(body).not.toHaveProperty('shared_record_id')
})

it('locks an archived target, keeps its file and lost receipt, and resumes only after explicit selection', async () => {
  let archived = false, detailReads = 0
  const requests: Record<string, unknown>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/attachment')) {
      const body = options.body as FormData, file = body.get('file') as File
      return reply({ id: body.get('id'), name: file.name, size: file.size, media_type: file.type, sha256: 'a'.repeat(64) })
    }
    if (url.includes('/bridge/send')) {
      const body = JSON.parse(options.body as string); requests.push(body)
      if (requests.length === 1) throw new TypeError('receipt lost')
      return reply({ ...body, executor: 'desktop', status: 'queued', message: '', created_at: '2026-12-06T08:00:00Z', updated_at: '2026-12-06T08:00:00Z' })
    }
    if (url.endsWith('/bridge') && archived) return reply(null, 500) // 保留的电脑目录不能重新启用失效聊天。
    if (url.includes('/imports')) return reply(archived ? threads.slice(1) : threads)
    if (url.includes('/import?')) detailReads++
    return basic(url)
  }))
  await open(); await choose(); await draft('未收到回执的原问题')
  const filePicker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  Object.defineProperty(filePicker, 'files', { configurable: true, value: [new File(['fixture'], '保留.txt', { type: 'text/plain' })] })
  await act(async () => filePicker.dispatchEvent(new Event('change', { bubbles: true })))
  await submit()
  expect(requests).toHaveLength(1)
  archived = true; await tick()
  expect(localButtons()).toHaveLength(5)
  expect(container.querySelector('.ai-import-banner')?.textContent).toContain('已归档或尚未完成同步')
  expect(container.querySelectorAll('.ai-message')).toHaveLength(0)
  expect(input().value).toBe('未收到回执的原问题')
  expect(container.querySelector('.ai-attachment-drafts')?.textContent).toContain('保留.txt')
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  const reads = detailReads
  await submit(); await tick()
  expect(requests).toHaveLength(1); expect(detailReads).toBe(reads)
  archived = false; await tick()
  expect(localButtons()).toHaveLength(6)
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  await choose(); await submit()
  expect(requests).toHaveLength(2)
  expect(requests[1]).toEqual(requests[0])
})

it('stops an invalid web copy and lets an explicit different chat reuse the draft', async () => {
  let archived = false, webReads = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/overview')) return reply(overview([copy]))
    if (url.includes('/imports')) return reply(archived ? threads.slice(1) : threads)
    if (url.includes('/conversation?')) { webReads++; return reply(copy) }
    return basic(url)
  }))
  await open()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar nav[aria-label="历史对话"] button')!.click())
  await act(async () => Array.from(container.querySelectorAll('button')).find(button => button.textContent === '查看网页副本')!.click())
  expect(container.textContent).toContain('网页副本已有回答')
  await draft('网页副本里尚未发送的草稿')
  archived = true; await tick()
  expect(container.querySelector('.ai-sidebar nav[aria-label="历史对话"]')?.textContent).not.toContain(copy.title)
  expect(container.textContent).not.toContain('网页副本已有回答')
  expect(input().value).toBe('网页副本里尚未发送的草稿')
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  const reads = webReads
  await submit(); await tick(); expect(webReads).toBe(reads)
  expect(vi.mocked(fetch).mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
  await choose()
  expect(container.textContent).toContain(threads[1]!.messages[0]!.content)
  expect(input().value).toBe('网页副本里尚未发送的草稿')
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(false)
})

it.each([true, false])('preserves a lost web-copy request only when explicitly restoring the same copy: %s', async sameCopy => {
  let archived = false
  const savedCopy = { ...copy, model_key: 'gemini', shared_record_id: 'shared-fixture-001' }
  const differentCopy = { ...copy, id: 'different-web-copy-0001', title: '另一个网页副本', origin_import_id: threads[1]!.id, model_key: 'default' }
  const requests: Record<string, unknown>[] = []
  const attachment = { name: '保留代码.txt', media_type: 'text/plain' as const, data: 'fixture source code' }
  vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue(attachment)
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/overview')) return reply({ ...overview([savedCopy, differentCopy]), models: [
      { id: 'default', name: 'Default', model: 'fixture' }, { id: 'gemini', name: 'Gemini', model: 'gemini-fixture' },
    ] })
    if (url.includes('/imports')) return reply(archived ? threads.slice(1) : threads)
    if (url.includes('/conversation?')) return reply(new URL(url, 'http://localhost').searchParams.get('id') === savedCopy.id ? savedCopy : differentCopy)
    if (url.endsWith('/send')) { requests.push(JSON.parse(options.body as string)); throw new TypeError('accepted response lost') }
    return basic(url)
  }))
  const chooseCopy = async (index: number) => { await act(async () => container.querySelectorAll<HTMLButtonElement>('.ai-sidebar nav[aria-label="历史对话"] button')[index]!.click()) }
  const viewCopy = async () => { await act(async () => Array.from(container.querySelectorAll('button')).find(button => button.textContent === '查看网页副本')!.click()) }
  await open(); await chooseCopy(0); await viewCopy(); await draft('同一网页请求的原问题')
  const filePicker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  Object.defineProperty(filePicker, 'files', { configurable: true, value: [new File(['fixture'], attachment.name, { type: 'text/plain' })] })
  await act(async () => filePicker.dispatchEvent(new Event('change', { bubbles: true })))
  await submit()
  expect(requests[0]).toMatchObject({ conversation_id: savedCopy.id, model_key: 'gemini', import_id: original.id,
    shared_record_id: savedCopy.shared_record_id, context_mode: 'project', attachments: [attachment] })
  archived = true; await tick()
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  await submit(); expect(requests).toHaveLength(1)
  archived = false; await tick()
  await chooseCopy(sameCopy ? 0 : 1); await viewCopy()
  expect(input().value).toBe('同一网页请求的原问题')
  await submit(); expect(requests).toHaveLength(2)
  if (sameCopy) expect(requests[1]).toEqual(requests[0])
  else {
    expect(requests[1]!.request_id).not.toBe(requests[0]!.request_id)
    expect(requests[1]).toMatchObject({ conversation_id: differentCopy.id, import_id: differentCopy.origin_import_id, context_mode: 'project' })
    expect(requests[1]).not.toHaveProperty('attachments')
    expect(requests[1]).not.toHaveProperty('shared_record_id')
  }
})

it('keeps the last active directory and selected draft when a directory refresh fails', async () => {
  let failDirectory = false
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/imports') && failDirectory) return reply(null, 500)
    return basic(url)
  }))
  await open(); await choose(); await draft('网络失败时保留')
  failDirectory = true; await tick()
  expect(localButtons()).toHaveLength(6)
  expect(input().value).toBe('网络失败时保留')
  expect(container.querySelector('.ai-import-banner')?.textContent).not.toContain('已归档或尚未完成同步')
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(false)
  expect(vi.mocked(fetch).mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
})

it('ignores an older initial directory after a newer refresh removed a chat', async () => {
  let first = true, archived = false, finishInitial!: (value: Response) => void
  const initial = new Promise<Response>(resolve => { finishInitial = resolve })
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/imports')) {
      if (first) { first = false; return initial }
      return reply(archived ? threads.slice(1) : threads)
    }
    return basic(url)
  }))
  await open(); await choose(); await draft('迟到目录不能改变目标')
  archived = true; await tick()
  await act(async () => { finishInitial(reply(threads)); await initial })
  expect(localButtons().map(button => button.querySelector('strong')?.textContent)).toEqual(threads.slice(1).map(item => item.title))
  expect(input().value).toBe('迟到目录不能改变目标')
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
})

it('cancels a pending detail read and rejects its late answer when the selected chat disappears', async () => {
  let archived = false, finishDetail!: (value: Response) => void, detailSignal: AbortSignal | undefined
  const detail = new Promise<Response>(resolve => { finishDetail = resolve })
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/imports')) return reply(archived ? threads.slice(1) : threads)
    if (url.includes('/import?')) { detailSignal = options.signal as AbortSignal; return detail }
    return basic(url)
  }))
  await open(); await choose(); await draft('详情还没返回时的草稿')
  archived = true; await tick()
  expect(detailSignal?.aborted).toBe(true)
  await act(async () => { finishDetail(reply(original)); await detail })
  expect(container.querySelectorAll('.ai-message')).toHaveLength(0)
  expect(input().value).toBe('详情还没返回时的草稿')
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  expect(vi.mocked(fetch).mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
})
