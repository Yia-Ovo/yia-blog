import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import * as attachmentTools from '../src/lib/aiAttachments'

let container: HTMLDivElement
let root: Root
let savedMemory = ''
let sent: Record<string, string> | null
let privateKnowledge: boolean
const completed = { id: 'conversation-00001', title: 'JWT 面试', update_at: '2026-11-07T08:00:00Z', messages: [
  { id: 'u1', role: 'user', status: 'completed', content: 'JWT', create_at: '', sources: [] },
  { id: 'a1', role: 'assistant', status: 'completed', content: '**账号级撤销**\n\n<img src="https://example.invalid/private" onerror="alert(1)"><script>alert(1)</script>', create_at: '', sources: [{ path: '.private/02-面试资料/README.md', line: 1, updated_at: '2026-11-07T08:00:00Z', excerpt: '进度：软删除与作者 ID' }] },
] }
const reply = (data: unknown, code = 200) => new Response(JSON.stringify({ code, data, msg: 'private' }))

beforeEach(() => {
  // jsdom 未实现原生对话框；浏览器验收另行检查焦点、Escape 和遮罩。
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  saveSession('admin', { token: 'admin-test-token', expire: '', data: { id: 1, status: 1, role: 0, avatar: '' } })
  savedMemory = ''; sent = null; privateKnowledge = true
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    expect((options.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer admin-test-token')
    expect(JSON.stringify(options.headers)).not.toContain('api_key')
    if (url.includes('/overview')) return reply({ model: 'gpt-6.1-sol', daily_limit: 50, used: sent ? 1 : 0, private_knowledge_enabled: privateKnowledge, knowledge_documents: privateKnowledge ? 12 : 0, memory: savedMemory, conversations: sent ? [{ ...completed, id: sent.conversation_id, messages: undefined }] : [] })
    if (url.includes('/memory')) { savedMemory = JSON.parse(options.body as string).memory; return reply(null) }
    if (url.includes('/imports')) return reply([])
    if (url.includes('/send')) { sent = JSON.parse(options.body as string); return reply({ ...completed, id: sent!.conversation_id, messages: [{ ...completed.messages[0] }, { ...completed.messages[1], content: '', status: 'pending' }] }) }
    if (url.includes('/conversation')) return reply({ ...completed, id: sent?.conversation_id || completed.id })
    return reply(null)
  }))
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => { await act(async () => root.unmount()); container.remove(); clearSession('admin'); clearSession('user'); vi.unstubAllGlobals(); vi.restoreAllMocks(); delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).showModal; delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).close })
async function open() { await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>)) }
async function change(selector: string, text: string) {
  const element = container.querySelector<HTMLTextAreaElement>(selector)!
  await act(async () => { Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(element, text); element.dispatchEvent(new Event('input', { bubbles: true })) })
}

it('prefills a project interview without sending and preserves the chosen model on retry and reopening', async () => {
  const original = vi.mocked(fetch).getMockImplementation()!
  const requests: Record<string, string>[] = []
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    const path = String(url)
    if (path.includes('/send')) {
      requests.push(JSON.parse(options!.body as string))
      if (requests.length === 1) throw new TypeError('connection lost')
    }
    const response = await original(url, options)
    const value = await response.json()
    if (path.includes('/overview')) {
      value.data.models = [{ id: 'default', name: 'GPT', model: 'gpt-test' }, { id: 'gemini', name: 'Gemini', model: 'gemini-test' }]
      value.data.project_memory = '正在准备项目面试'
      value.data.conversations = value.data.conversations.map((item: object) => ({ ...item, model_key: 'gemini', context_mode: 'project' }))
    }
    if (path.includes('/conversation') || path.includes('/send')) value.data.model_key = 'gemini'
    return reply(value.data)
  })
  await open()
  await act(async () => { Array.from(container.querySelectorAll('button')).find(button => button.textContent === '模拟面试')!.click() })
  expect(requests).toHaveLength(0)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toContain('每次只问一道题')
  const select = container.querySelector<HTMLSelectElement>('[aria-label="选择模型"]')!
  await act(async () => { select.value = 'gemini'; select.dispatchEvent(new Event('change', { bubbles: true })) })
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toContain('yia-blog')
  for (let attempt = 0; attempt < 2; attempt++) await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(requests).toHaveLength(2)
  expect(requests[1]).toEqual(requests[0])
  expect(requests[0]).toMatchObject({ model_key: 'gemini', context_mode: 'project' })
  await act(async () => root.render(<MemoryRouter><AIView key="new-device-model" /></MemoryRouter>))
  await act(async () => { Array.from(container.querySelectorAll('button')).find(button => button.textContent?.includes('JWT 面试'))!.click() })
  expect(container.querySelector<HTMLSelectElement>('[aria-label="选择模型"]')!.value).toBe('gemini')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-memory')!.value).toBe('正在准备项目面试')
})

it('does not offer the owner interview or project mode to a regular admin even with Gemini configured', async () => {
  privateKnowledge = false
  saveSession('admin', { token: 'admin-test-token', expire: '', data: { id: 2, status: 1, role: 1, avatar: '' } })
  const original = vi.mocked(fetch).getMockImplementation()!
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    const response = await original(url, options)
    const value = await response.json()
    if (String(url).includes('/overview')) value.data.models = [{ id: 'default', name: 'GPT', model: 'gpt-test' }, { id: 'gemini', name: 'Gemini', model: 'gemini-test' }]
    return reply(value.data)
  })
  await open()
  expect(container.textContent).not.toContain('模拟面试')
  expect(Array.from(container.querySelectorAll('.ai-context-switch button')).some(button => button.textContent === '项目资料')).toBe(false)
  expect(container.querySelectorAll('[aria-label="选择模型"] option')).toHaveLength(2)
})

it('provides a private chat and explicit memory that persists across reopened views', async () => {
  await open(); expect(container.textContent).toContain('不发送项目资料与项目记忆')
  await change('#ai-memory', '现在练习软删除与文章作者 ID')
  await act(async () => { Array.from(container.querySelectorAll('button')).find(button => button.textContent === '保存记忆')!.click() })
  expect(savedMemory).toBe('现在练习软删除与文章作者 ID')
  await act(async () => root.render(<MemoryRouter><AIView key="second-device" /></MemoryRouter>))
  expect(container.querySelector<HTMLTextAreaElement>('#ai-memory')!.value).toBe(savedMemory)
})

it('submits an idempotent request then reads the answer and source with safe Markdown', async () => {
  await open(); await change('#ai-question', 'JWT 为什么需要 token_version？')
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(sent).toMatchObject({ content: 'JWT 为什么需要 token_version？' })
  expect(sent!.request_id).toMatch(/^[a-z0-9-]{36}$/)
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('账号级撤销')
  expect(container.querySelector('.ai-answer img')).toBeNull()
  expect(container.querySelector('.ai-answer script')).toBeNull()
  expect(container.textContent).toContain('.private/02-面试资料/README.md:1')
  await act(async () => { Array.from(container.querySelectorAll('button')).find(button => button.textContent === '保存当前结论')!.click() })
  expect(savedMemory).toContain('账号级撤销')
  expect(container.querySelector<HTMLDialogElement>('[aria-labelledby="ai-memory-title"]')!.open).toBe(true)
})

it('keeps the same request and conversation IDs after the submit response is lost', async () => {
  const original = vi.mocked(fetch).getMockImplementation()!
  let attempts = 0; const requests: Record<string, string>[] = []
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).includes('/send')) { requests.push(JSON.parse(options!.body as string)); if (++attempts === 1) throw new TypeError('connection lost') }
    return original(url, options)
  })
  await open(); await change('#ai-question', '解释 JWT')
  for (let i = 0; i < 2; i++) await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(requests).toHaveLength(2); expect(requests[1]).toEqual(requests[0])
})

it('does not request private data with only a regular user session', async () => {
  clearSession('admin'); saveSession('user', { token: 'user-token', expire: '', data: { id: 7, status: 1, avatar: '' } })
  await open(); expect(fetch).not.toHaveBeenCalled(); expect(container.textContent).toBe('')
})


it('shows general chat for a regular admin without owner study context', async () => {
  privateKnowledge = false
  saveSession('admin', { token: 'admin-test-token', expire: '', data: { id: 2, status: 1, role: 1, avatar: '' } })
  await open()
  expect(container.textContent).toContain('通用聊天 · 未关联站主私有资料')
  expect(container.textContent).not.toContain('已关联')
  expect(container.textContent).not.toContain('资料里的学习进度')
  expect(container.textContent).toContain('仅发送你的提问、对话和记忆')
  expect(container.textContent).not.toContain('同步本地历史')
  expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/import'))).toBe(false)
})

it('sends Enter, preserves Shift+Enter and input-method confirmation, and defaults to general context', async () => {
  await open(); await change('#ai-question', '面试问题')
  const text = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  const submit = vi.spyOn(text.form!, 'requestSubmit').mockImplementation(() => { text.form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  for (const options of [{ shiftKey: true }, { isComposing: true }, { keyCode: 229 }]) {
    await act(async () => { text.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true, ...options })) })
  }
  expect(submit).not.toHaveBeenCalled(); expect(sent).toBeNull()
  await act(async () => { text.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })) })
  expect(submit).toHaveBeenCalledOnce(); expect(sent).toMatchObject({ context_mode: 'general' })
})

it('reads original history without sending and uses a web copy only when explicitly selected', async () => {
  const original = vi.mocked(fetch).getMockImplementation()!
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).includes('/imports')) return reply([{ id: 'import-00000000001', title: '本地项目讨论', updated_at: '2026-11-07T08:00:00Z' }])
    if (String(url).includes('/import?')) return reply({ id: 'import-00000000001', title: '本地项目讨论', updated_at: '2026-11-07T08:00:00Z', total_messages: 2, next_before: 0, messages: completed.messages })
    return original(url, options)
  })
  await open()
  await act(async () => { container.querySelector('.ai-import-rail nav button')!.dispatchEvent(new MouseEvent('click', { bubbles: true })) })
  expect(container.textContent).toContain('Codex 原聊天'); expect(sent).toBeNull()
  expect(container.querySelector('#ai-question')).not.toBeNull()
  expect(container.textContent).toContain('请先连接电脑')
  await act(async () => { Array.from(container.querySelectorAll('button')).find(button => button.textContent === '新建网页副本')!.click() })
  expect(container.textContent).toContain('网页副本 · 不会同步到 Codex 原聊天')
  await change('#ai-question', '接着这个问题')
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(sent).toMatchObject({ context_mode: 'project', import_id: 'import-00000000001', content: '接着这个问题' })
})

it('lets regular admins attach code, remove it, and send without a typed question', async () => {
  privateKnowledge = false
  const file = { name: 'main.go', media_type: 'text/plain' as const, data: 'package main' }
  vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue(file)
  await open()
  expect(container.querySelector('[aria-label="添加附件"]')).not.toBeNull()
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  const camera = container.querySelector<HTMLInputElement>('input[aria-label="拍照提问"]')!
  const fileClick = vi.spyOn(picker, 'click').mockImplementation(() => {})
  const cameraClick = vi.spyOn(camera, 'click').mockImplementation(() => {})
  const menu = container.querySelector<HTMLDetailsElement>('.ai-attach-menu')!
  const readsBeforeMenu = vi.mocked(fetch).mock.calls.length
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  expect(menu.open).toBe(true)
  await act(async () => Array.from(menu.querySelectorAll('button')).find(button => button.textContent === '照片或文件')!.click())
  expect(fileClick).toHaveBeenCalledOnce(); expect(cameraClick).not.toHaveBeenCalled(); expect(menu.open).toBe(false)
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  await act(async () => Array.from(menu.querySelectorAll('button')).find(button => button.textContent === '拍照提问')!.click())
  expect(cameraClick).toHaveBeenCalledOnce(); expect(fileClick).toHaveBeenCalledOnce(); expect(menu.open).toBe(false)
  expect(sent).toBeNull(); expect(vi.mocked(fetch).mock.calls).toHaveLength(readsBeforeMenu)
  const attach = async () => { Object.defineProperty(picker, 'files', { configurable: true, value: [new File(['package main'], 'main.go')] }); await act(async () => { picker.dispatchEvent(new Event('change', { bubbles: true })) }) }
  await attach()
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('main.go')
  await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="移除附件 main.go"]')!.click() })
  expect(container.querySelector('.ai-attachment-draft')).toBeNull()
  await attach()
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(sent).toMatchObject({ content: '', context_mode: 'general', attachments: [file] })
  expect(container.querySelector('.ai-attachment-draft')).toBeNull()
})

it('blocks stale file-picker actions while an attachment is being prepared', async () => {
  const file = { name: 'busy.txt', media_type: 'text/plain' as const, data: 'still preparing' }
  let finishAttachment!: (value: typeof file) => void
  const prepared = new Promise<typeof file>(resolve => { finishAttachment = resolve })
  const prepare = vi.spyOn(attachmentTools, 'prepareAttachment').mockReturnValue(prepared)
  await open()
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  const camera = container.querySelector<HTMLInputElement>('input[aria-label="拍照提问"]')!
  const fileClick = vi.spyOn(picker, 'click').mockImplementation(() => {})
  const cameraClick = vi.spyOn(camera, 'click').mockImplementation(() => {})
  const menu = container.querySelector<HTMLDetailsElement>('.ai-attach-menu')!
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  const photoAction = Array.from(menu.querySelectorAll('button')).find(button => button.textContent === '照片或文件')!
  const cameraAction = Array.from(menu.querySelectorAll('button')).find(button => button.textContent === '拍照提问')!
  Object.defineProperty(picker, 'files', { configurable: true, value: [new File(['still preparing'], 'busy.txt')] })
  await act(async () => { picker.dispatchEvent(new Event('change', { bubbles: true })) })
  expect(prepare).toHaveBeenCalledOnce()
  await act(async () => { photoAction.click(); cameraAction.click(); menu.querySelector<HTMLElement>('summary')!.click() })
  expect(fileClick).not.toHaveBeenCalled(); expect(cameraClick).not.toHaveBeenCalled()
  expect(menu.open).toBe(false); expect(container.textContent).toContain('正在处理附件…'); expect(sent).toBeNull()
  await act(async () => { finishAttachment(file); await prepared })
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('busy.txt')
})

it('blocks file pickers from an open menu while a question is being sent', async () => {
  const original = vi.mocked(fetch).getMockImplementation()!
  let finishRequest!: () => void
  const waiting = new Promise<void>(resolve => { finishRequest = resolve })
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).includes('/admin/ai/send')) await waiting
    return original(url, options)
  })
  await open(); await change('#ai-question', '保留发送中的问题')
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  const camera = container.querySelector<HTMLInputElement>('input[aria-label="拍照提问"]')!
  const fileClick = vi.spyOn(picker, 'click').mockImplementation(() => {})
  const cameraClick = vi.spyOn(camera, 'click').mockImplementation(() => {})
  const menu = container.querySelector<HTMLDetailsElement>('.ai-attach-menu')!
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  const photoAction = Array.from(menu.querySelectorAll('button')).find(button => button.textContent === '照片或文件')!
  const cameraAction = Array.from(menu.querySelectorAll('button')).find(button => button.textContent === '拍照提问')!
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  await act(async () => { photoAction.click(); cameraAction.click(); menu.querySelector<HTMLElement>('summary')!.click() })
  expect(fileClick).not.toHaveBeenCalled(); expect(cameraClick).not.toHaveBeenCalled()
  expect(menu.open).toBe(false); expect(container.textContent).toContain('正在回答…')
  await act(async () => { finishRequest(); await waiting })
})

it('retains attachment drafts and request IDs after a network failure', async () => {
  vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue({ name: 'a.txt', media_type: 'text/plain', data: 'attachment marker' })
  const original = vi.mocked(fetch).getMockImplementation()!
  const attempts: unknown[] = []
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).includes('/send')) { attempts.push(JSON.parse(options!.body as string)); if (attempts.length === 1) throw new TypeError('connection lost') }
    return original(url, options)
  })
  await open()
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  Object.defineProperty(picker, 'files', { value: [new File(['attachment marker'], 'a.txt')] })
  await act(async () => { picker.dispatchEvent(new Event('change', { bubbles: true })) })
  await change('#ai-question', '分析附件')
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(container.querySelector('.ai-attachment-draft')).not.toBeNull()
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(attempts).toHaveLength(2); expect(attempts[1]).toEqual(attempts[0])
})
