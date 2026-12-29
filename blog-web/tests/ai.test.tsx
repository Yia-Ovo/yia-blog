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
  sent = null; privateKnowledge = true
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    expect((options.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer admin-test-token')
    expect(JSON.stringify(options.headers)).not.toContain('api_key')
    if (url.includes('/overview')) return reply({ model: 'gpt-6.1-sol', daily_limit: 50, used: sent ? 1 : 0, private_knowledge_enabled: privateKnowledge, knowledge_documents: privateKnowledge ? 12 : 0, memory: '', conversations: sent ? [{ ...completed, id: sent.conversation_id, messages: undefined }] : [] })
    if (url.includes('/delete')) { sent = null; return reply(null) }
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

it('keeps reading only in the toolbar and hides the composer without losing the original answer or drafts', async () => {
  const { saved, bodies } = existingModelChat()
  await open()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="web"]')!.click())
  await change('#ai-question', '未发送的阅读草稿')
  const field = container.querySelector<HTMLTextAreaElement>('#ai-question')!, form = container.querySelector<HTMLFormElement>('#ai-composer')!
  const answer = container.querySelector('.ai-answer')!, text = answer.textContent
  const button = container.querySelector<HTMLButtonElement>('.ai-reading-toggle')!, icon = button.querySelector('svg')!
  expect(saved.messages).toHaveLength(2)
  expect(container.querySelector('.ai-website-navigation')).toBeNull()
  expect(container.querySelector('.ai-workspace-navigation')?.tagName).toBe('DIV')
  expect(container.querySelector('.ai-history-toggle')).toBeNull()
  for (const control of [button, container.querySelector('.ai-focus-toggle')!, container.querySelector('.ai-workspace-tools summary')!]) {
    expect(control.getAttribute('data-tooltip')).toBe(control.getAttribute('aria-label'))
  }
  const controls = container.querySelector<HTMLDetailsElement>('.ai-workspace-tools')!
  await act(async () => controls.querySelector<HTMLElement>('summary')!.click())
  expect(controls.open).toBe(true)
  expect(controls.textContent).not.toContain('专注阅读')
  expect(container.querySelectorAll('.ai-reading-toggle')).toHaveLength(1)
  await act(async () => button.click())
  expect(form.hidden).toBe(true)
  expect(container.querySelector('.ai-reading-toggle')).toBe(button)
  expect(button.querySelector('svg')).toBe(icon)
  expect(button.getAttribute('aria-pressed')).toBe('true')
  expect(button.getAttribute('data-tooltip')).toBe('继续提问')
  expect(controls.textContent).not.toContain('继续提问')
  expect(container.querySelector('#ai-question')).toBe(field); expect(field.value).toBe('未发送的阅读草稿')
  expect(container.querySelector('.ai-answer')).toBe(answer); expect(answer.textContent).toBe(text)
  await act(async () => button.click())
  expect(form.hidden).toBe(false); expect(button.querySelector('svg')).toBe(icon)
  expect(field.value).toBe('未发送的阅读草稿'); expect(button.getAttribute('data-tooltip')).toBe('专注阅读')
  expect(bodies).toEqual([])
})

function existingModelChat(failFirst = false, shared = false) {
  const saved = { ...completed, context_mode: shared ? 'project' : 'general', model_key: 'default', ...(shared ? { shared_record_id: 'shared-go-interview' } : {}) }
  const bodies: Record<string, unknown>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/overview')) return reply({ model: 'gpt-test', models: [{ id: 'default', name: 'Sol', model: 'gpt-test' }, { id: 'gemini', name: 'Gemini', model: 'gemini-test' }, { id: 'cc', name: 'CC', model: 'cc-test' }], daily_limit: 50, used: 0, private_knowledge_enabled: true, knowledge_documents: 12, memory: '', conversations: [{ ...saved, messages: undefined }] })
    if (url.includes('/imports')) return reply([])
    if (url.includes('/shared')) return reply({ revision: 1, context: '', context_hash: '', total: 0, next_before: 0, messages: [] })
    if (url.includes('/conversation')) return reply(saved)
    if (url.includes('/chat/model')) {
      saved.model_key = JSON.parse(options.body as string).model_key
      return reply(saved)
    }
    if (url.includes('/send')) {
      const body = JSON.parse(options.body as string); bodies.push(body)
      if (failFirst && bodies.length === 1) throw new TypeError('lost send receipt')
      saved.model_key = body.model_key
      return reply(saved)
    }
    return reply(null)
  }))
  return { saved, bodies }
}

const fixedFailureTexts = [
  '回答暂时未完成，请稍后重新发送。本次尝试已计入额度。',
  '回答等待超时，请稍后重新发送。本次尝试已计入额度。',
  '暂时连接不上模型服务，请稍后重新发送。本次尝试已计入额度。',
  '模型服务请求较多，请稍后重试，避免连续发送。本次尝试已计入额度。',
  '模型服务暂时不可用，请稍后重新发送。本次尝试已计入额度。',
  '本次回答已中断，请稍后重新发送。本次尝试已计入额度。',
  '模型回答未完整返回，请稍后重新发送。本次尝试已计入额度。',
  '回答中断，请重新发送问题。本次尝试已计入额度。',
]
const failureMeaning = {
  'zh-CN': fixedFailureTexts,
  en: ['could not be completed', 'timed out', 'Could not connect', 'too many requests', 'temporarily unavailable', 'This answer was interrupted', 'did not return a complete answer', 'The answer was interrupted'],
  ja: ['回答を完了できませんでした', '回答の待機時間を超過しました', 'モデルサービスに接続できません', 'リクエストが集中しています', '一時的に利用できません', '今回の回答は中断されました', '完全な回答が返されませんでした', '回答が中断されました'],
  vi: ['Chưa thể hoàn tất câu trả lời', 'Đã hết thời gian chờ câu trả lời', 'không thể kết nối', 'quá nhiều yêu cầu', 'tạm thời không khả dụng', 'Câu trả lời này đã bị gián đoạn', 'chưa trả về câu trả lời đầy đủ', 'Câu trả lời đã bị gián đoạn'],
}
const failureQuotaMeaning = {
  'zh-CN': '本次尝试已计入额度。',
  en: 'This attempt counts toward your quota.',
  ja: '今回の試行は利用回数に含まれます。',
  vi: 'Lần thử này đã được tính vào hạn mức.',
}
async function openSavedFailureChat(messages: typeof completed.messages) {
  const state = existingModelChat()
  state.saved.messages = messages
  await open()
  await act(async () => { Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar button')).find(button => button.textContent?.includes(state.saved.title))!.click() })
  return state
}

it.each(['zh-CN', 'en', 'ja', 'vi'] as const)('renders all fixed server failure categories and quota notice in %s without sending', async locale => {
  setLocale(locale)
  await openSavedFailureChat(fixedFailureTexts.map((content, index) => ({ id: `failed-${index}`, role: 'assistant', status: 'failed', content, create_at: '', sources: [] })))
  const failures = Array.from(container.querySelectorAll('.ai-message-assistant .form-error'))
  expect(failures).toHaveLength(8)
  failures.forEach((node, index) => {
    expect(node.textContent).toContain(failureMeaning[locale][index])
    expect(node.textContent).toContain(failureQuotaMeaning[locale])
    if (locale !== 'zh-CN') expect(node.textContent).not.toContain(fixedFailureTexts[index])
  })
  expect(vi.mocked(fetch).mock.calls.every(([, options]) => options?.method !== 'POST')).toBe(true)
})

it('preserves user text, completed answers and unknown failure history even when they contain a fixed hint', async () => {
  setLocale('en')
  const source = fixedFailureTexts[1]!
  const unknown = source + ' 这是原聊天保存的额外说明。'
  await openSavedFailureChat([
    { id: 'original-user', role: 'user', status: 'completed', content: source, create_at: '', sources: [] },
    { id: 'original-answer', role: 'assistant', status: 'completed', content: source, create_at: '', sources: [] },
    { id: 'unknown-failure', role: 'assistant', status: 'failed', content: unknown, create_at: '', sources: [] },
  ])
  expect(container.querySelector('.ai-message-user p')?.textContent).toBe(source)
  expect(container.querySelector('.ai-message-assistant .ai-answer p')?.textContent).toBe(source)
  expect(container.querySelector('.ai-message-assistant .form-error')?.textContent).toBe(unknown)
  expect(vi.mocked(fetch).mock.calls.every(([, options]) => options?.method !== 'POST')).toBe(true)
})

it('updates a fixed failed hint on language change while keeping the question draft and conversation', async () => {
  setLocale('en')
  const state = await openSavedFailureChat([{ id: 'timeout-failure', role: 'assistant', status: 'failed', content: fixedFailureTexts[1]!, create_at: '', sources: [] }])
  await change('#ai-question', '保持当前问题草稿')
  const field = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  await act(async () => setLocale('ja'))
  expect(container.querySelector('#ai-question')).toBe(field)
  expect(field.value).toBe('保持当前问题草稿')
  expect(container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(state.saved.title)
  expect(container.querySelector('.ai-message-assistant .form-error')?.textContent).toContain(failureMeaning.ja[1])
  expect(vi.mocked(fetch).mock.calls.every(([, options]) => options?.method !== 'POST')).toBe(true)
})

it.each(['gemini', 'cc'] as const)('changes the next model to %s in the same chat without clearing history, input or attachments', async model => {
  const { saved, bodies } = existingModelChat()
  const attachment = { name: 'notes.txt', media_type: 'text/plain' as const, data: '保留附件' }
  vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue(attachment)
  await open()
  await act(async () => { Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar button')).find(button => button.textContent?.includes(saved.title))!.click() })
  await change('#ai-question', '继续当前会话')
  const upload = container.querySelector<HTMLInputElement>('input[aria-label="选择附件"]')!
  await act(async () => { Object.defineProperty(upload, 'files', { configurable: true, value: [new File(['note'], 'notes.txt', { type: 'text/plain' })] }); upload.dispatchEvent(new Event('change', { bubbles: true })) })
  const textarea = container.querySelector('#ai-question')
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
  await act(async () => document.querySelector<HTMLButtonElement>(`.ai-model-picker-options [data-model-key="${model}"]`)!.click())
  expect(container.querySelector('#ai-question')).toBe(textarea)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('继续当前会话')
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('账号级撤销')
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('notes.txt')
  expect(container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(saved.title)
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(bodies[0]).toMatchObject({ conversation_id: saved.id, model_key: model, context_mode: 'general', content: '继续当前会话', attachments: [attachment] })
})

it.each(['gemini', 'cc'] as const)('keeps an unconfirmed send bound to its original model and request when switching to %s is attempted', async model => {
  const { saved, bodies } = existingModelChat(true)
  await open()
  await act(async () => { Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar button')).find(button => button.textContent?.includes(saved.title))!.click() })
  await change('#ai-question', '这条回执丢失的消息')
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
  await act(async () => document.querySelector<HTMLButtonElement>(`.ai-model-picker-options [data-model-key="${model}"]`)!.click())
  expect(container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.getAttribute('data-model-key')).toBe('default')
  expect(container.textContent).toContain('上次发送结果尚未确认')
  expect(bodies).toHaveLength(1)
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(bodies).toHaveLength(2)
  expect(bodies[1]).toEqual(bodies[0])
})

it.each(['gemini', 'cc'] as const)('does not replace an unsent %s choice with a late conversation response', async model => {
  const { saved } = existingModelChat()
  const old = { ...saved }
  const original = vi.mocked(fetch).getMockImplementation()!
  let resolveOld!: (response: Response) => void
  vi.mocked(fetch).mockImplementation(async (url, options) => String(url).includes('/conversation') ? new Promise<Response>(resolve => { resolveOld = resolve }) : original(url, options))
  await open()
  await act(async () => { Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar button')).find(button => button.textContent?.includes(saved.title))!.click() })
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
  await act(async () => document.querySelector<HTMLButtonElement>(`.ai-model-picker-options [data-model-key="${model}"]`)!.click())
  await act(async () => resolveOld(reply(old)))
  expect(container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.getAttribute('data-model-key')).toBe(model)
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('账号级撤销')
})

it('keeps reply sources tied to each saved message when switching or reopening a three-model conversation', async () => {
  const saved = { id: 'mixed-model-chat-001', title: '不同模型的历史', update_at: '2026-12-13T00:00:00Z', context_mode: 'general', model_key: 'cc', messages: [
    { ...completed.messages[0], model_key: 'cc' },
    { ...completed.messages[1], id: 'cc-answer', content: 'CC 已有回答', model_key: 'cc' },
    { ...completed.messages[1], id: 'neon-answer', content: 'Neon 已有回答', model_key: 'gemini' },
    { ...completed.messages[1], id: 'default-answer', content: '默认已有回答', model_key: 'default' },
    { ...completed.messages[1], id: 'legacy-answer', content: '未记录模型的旧回答' },
  ] }
  let ccEnabled = true
  const models = [{ id: 'default', name: 'Sol', model: 'gpt-test' }, { id: 'gemini', name: 'Gemini', model: 'gemini-test' }, { id: 'cc', name: 'CC', model: 'cc-test' }]
  const posts: RequestInit[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (options.method === 'POST') posts.push(options)
    if (url.includes('/overview')) return reply({ model: 'gpt-test', models: models.filter(model => ccEnabled || model.id !== 'cc'), daily_limit: 50, used: 0, private_knowledge_enabled: false, knowledge_documents: 0, memory: '', conversations: [{ ...saved, messages: undefined }] })
    if (url.includes('/conversation')) return reply(saved)
    if (url.includes('/chat/model')) {
      saved.model_key = JSON.parse(options.body as string).model_key
      return reply(saved)
    }
    return reply(null)
  }))
  const chooseSaved = async () => { await act(async () => { Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar button')).find(button => button.textContent?.includes(saved.title))!.click() }) }
  const labels = () => Array.from(container.querySelectorAll('.ai-message-assistant .ai-message-label')).map(label => label.textContent)
  await open(); await chooseSaved()
  expect(container.querySelector('[aria-label="选择模型"]')?.textContent).toBe('cc-test')
  const expected = ['Y.cc-test · 服务器回复', 'Y.Neon · 服务器回复', 'Y.Sol · 服务器回复', 'Y.AI 助手']
  expect(labels()).toEqual(expected)
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
  await act(async () => document.querySelector<HTMLButtonElement>('.ai-model-picker-options [data-model-key="gemini"]')!.click())
  expect(labels()).toEqual(expected)
  await act(async () => root.render(<MemoryRouter><AIView key="reopened-model-history" /></MemoryRouter>)); await chooseSaved()
  expect(container.querySelector('[aria-label="选择模型"]')?.getAttribute('data-model-key')).toBe('gemini')
  expect(labels()).toEqual(expected)
  // 另一端重新选择 CC 后停用该通道，仍能辨认已有各模型的原回答。
  saved.model_key = 'cc'
  ccEnabled = false
  await act(async () => root.render(<MemoryRouter><AIView key="disabled-cc-history" /></MemoryRouter>)); await chooseSaved()
  expect(container.querySelector('[aria-label="选择模型"]')?.textContent).toBe('当前模型未启用')
  expect(labels()).toEqual(['Y.CC · 服务器回复', ...expected.slice(1)])
  expect(posts).toHaveLength(1)
  expect(JSON.parse(posts[0]!.body as string)).toEqual({ conversation_id: saved.id, model_key: 'gemini' })
})

it('updates chat progress when scrolling and when expanded content changes height', async () => {
  let resized: (() => void) | undefined
  const observe = vi.fn()
  const disconnect = vi.fn()
  vi.stubGlobal('ResizeObserver', class {
    constructor(callback: () => void) { resized = callback }
    observe = observe
    disconnect = disconnect
  })
  privateKnowledge = false
  await open()
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
  const progress = container.querySelector<HTMLDivElement>('.ai-chat-progress')!
  expect(pane.tabIndex).toBe(0)
  expect(progress.hidden).toBe(true)
  expect(observe).toHaveBeenCalledWith(pane)
  expect(observe).toHaveBeenCalledWith(container.querySelector('.ai-message-content'))
  let contentHeight = 1200
  Object.defineProperties(pane, {
    clientHeight: { configurable: true, value: 400 },
    scrollHeight: { configurable: true, get: () => contentHeight },
    scrollTop: { configurable: true, writable: true, value: 400 },
  })
  await act(async () => { pane.dispatchEvent(new WheelEvent('wheel', { bubbles: true })); pane.dispatchEvent(new Event('scroll')) })
  expect(progress.hidden).toBe(false)
  expect(progress.style.transform).toBe('scaleX(0.5)')
  contentHeight = 2000
  await act(async () => { resized!(); await new Promise<void>(resolve => requestAnimationFrame(() => resolve())) })
  expect(progress.style.transform).toBe('scaleX(0.25)')
  expect(pane.scrollTop).toBe(400)
  contentHeight = 400
  await act(async () => { resized!(); await new Promise<void>(resolve => requestAnimationFrame(() => resolve())) })
  expect(progress.hidden).toBe(true)
  await act(async () => root.render(<MemoryRouter />))
  expect(disconnect).toHaveBeenCalled()
})

it('chooses project mode through sources without sending and preserves the model on retry and reopening', async () => {
  const original = vi.mocked(fetch).getMockImplementation()!
  const requests: Record<string, string>[] = []
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    const path = String(url)
    if (path.includes('/learning')) return reply({ records: [] })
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
  expect(container.querySelector('.ai-tools')).toBeNull()
  const projectToggle = container.querySelector<HTMLButtonElement>('.ai-project-toggle')!
  expect(projectToggle).not.toBeNull()
  expect(projectToggle.getAttribute('aria-haspopup')).toBe('dialog')
  await act(async () => { projectToggle.click() })
  const resources = container.querySelector<HTMLDialogElement>('.ai-resources-dialog')!
  expect(resources.open).toBe(true)
  expect(requests).toHaveLength(0)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('')
  await act(async () => { resources.querySelector('summary')!.click() })
  await act(async () => { Array.from(resources.querySelectorAll<HTMLButtonElement>('button')).find(button => button.textContent?.includes('开始项目资料对话'))!.click() })
  expect(container.querySelector('.ai-resources-dialog')).toBeNull()
  await act(async () => { Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-prompts button')).find(button => button.textContent?.includes('练习面试'))!.click() })
  expect(document.activeElement).toBe(container.querySelector('#ai-question'))
  expect(requests).toHaveLength(0)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toContain('面试题')
  const select = container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!
  expect(select.closest('.ai-composer')).not.toBeNull()
  await act(async () => select.click())
  await act(async () => document.querySelector<HTMLButtonElement>('.ai-model-picker-options [data-model-key="gemini"]')!.click())
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toContain('面试题')
  for (let attempt = 0; attempt < 2; attempt++) await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(requests).toHaveLength(2)
  expect(requests[1]).toEqual(requests[0])
  expect(requests[0]).toMatchObject({ model_key: 'gemini', context_mode: 'project' })
  await act(async () => root.render(<MemoryRouter><AIView key="new-device-model" /></MemoryRouter>))
  await act(async () => { Array.from(container.querySelectorAll('button')).find(button => button.textContent?.includes('JWT 面试'))!.click() })
  expect(container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.getAttribute('data-model-key')).toBe('gemini')
  expect(container.querySelector('#ai-memory')).toBeNull()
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
  expect(container.querySelector('.ai-tools')).toBeNull()
  expect(container.querySelector('.ai-project-toggle')).toBeNull()
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
  expect(document.querySelectorAll('.ai-model-picker-options [role="option"]')).toHaveLength(2)
})

it('keeps saved conversations and deletion working without exposing memory controls', async () => {
  await open()
  expect(container.querySelector('.ai-context-switch')).toBeNull()
  expect(container.querySelector('[aria-label="返回管理"]')).toBeNull()
  expect(container.textContent).not.toContain('不发送项目资料与项目记忆')
  expect(container.querySelector('[aria-label="长期记忆"]')).toBeNull()
  expect(container.querySelector('[aria-labelledby="ai-memory-title"]')).toBeNull()
  await change('#ai-question', '解释账号级撤销')
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('账号级撤销')
  await act(async () => root.render(<MemoryRouter><AIView key="second-device" /></MemoryRouter>))
  await act(async () => { Array.from(container.querySelectorAll('button')).find(button => button.textContent?.includes('JWT 面试'))!.click() })
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('账号级撤销')
  expect(container.textContent).not.toContain('长期记忆')
  expect(container.textContent).not.toContain('保存当前结论')
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
  await act(async () => { container.querySelector<HTMLButtonElement>('[aria-label="删除对话"]')!.click() })
  expect(confirm).toHaveBeenCalledWith('删除此对话？')
  expect(container.querySelector('.ai-answer')).toBeNull()
  expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/memory'))).toBe(false)
})

it('submits an idempotent request then reads the answer and source with safe Markdown', async () => {
  await open(); await change('#ai-question', 'JWT 为什么需要 token_version？')
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
  expect(sent).toMatchObject({ content: 'JWT 为什么需要 token_version？' })
  expect(sent).not.toHaveProperty('shared_record_id')
  expect(sent!.request_id).toMatch(/^[a-z0-9-]{36}$/)
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('账号级撤销')
  expect(container.querySelector('.ai-answer img')).toBeNull()
  expect(container.querySelector('.ai-answer script')).toBeNull()
  expect(container.textContent).toContain('.private/02-面试资料/README.md:1')
  expect(container.textContent).not.toContain('保存当前结论')
  expect(container.querySelector('[aria-labelledby="ai-memory-title"]')).toBeNull()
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
  expect(container.textContent).toContain('独立对话')
  expect(container.querySelector('[aria-labelledby="ai-memory-title"]')).toBeNull()
  expect(container.textContent).not.toContain('同步本地历史')
  expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/import'))).toBe(false)
})

it.each([false, true])('removes manual history upload on desktop and mobile while preserving drafts: %s', async mobile => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: mobile, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  const originalFetch = vi.mocked(fetch).getMockImplementation()!
  const uploads: unknown[] = []
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).endsWith('/import') && options?.method === 'POST') { uploads.push(JSON.parse(options.body as string)); return reply(null) }
    return originalFetch(url, options)
  })
  await open(); await change('#ai-question', '保留手动上传前的草稿')
  expect(Array.from(container.querySelectorAll('.ai-sidebar button')).some(button => button.textContent === '同步本地历史')).toBe(false)
  const dialog = container.querySelector<HTMLDialogElement>('.ai-history-dialog')!
  if (mobile) {
    await act(async () => container.querySelector<HTMLButtonElement>('.ai-mobile-history-trigger')!.click())
    expect(dialog.open).toBe(true)
  } else {
    expect(container.querySelector('.ai-mobile-history-trigger')).toBeNull()
    expect(dialog.open).toBe(false)
  }
  const sync = Array.from(dialog.querySelectorAll<HTMLButtonElement>('button')).find(button => button.textContent === '同步本地历史')
  expect(sync).toBeUndefined()
  expect(container.querySelector('input[aria-label="同步本地历史"]')).toBeNull()
  expect(uploads).toHaveLength(0)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('保留手动上传前的草稿')
})

it('merges web and Codex history by update time and opens the selected source', async () => {
  const original = vi.mocked(fetch).getMockImplementation()!
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).includes('/overview')) return reply({ model: 'Sol', daily_limit: 50, used: 0, private_knowledge_enabled: true, knowledge_documents: 12, memory: '', conversations: [{ ...completed, messages: undefined }] })
    if (String(url).includes('/imports')) return reply([{ id: 'local-history-0001', title: '最近的本地聊天', updated_at: '2026-12-17T01:00:00Z' }])
    if (String(url).includes('/import?')) return reply({ id: 'local-history-0001', title: '最近的本地聊天', total_messages: 2, next_before: 0, messages: completed.messages })
    return original(url, options)
  })
  await open()
  expect(container.querySelectorAll('.ai-sidebar nav')).toHaveLength(1)
  const buttons = container.querySelectorAll<HTMLButtonElement>('.ai-sidebar nav button')
  expect([...buttons].map(button => button.dataset.historySource)).toEqual(['codex', 'web'])
  expect(buttons[0]!.textContent).toContain('Codex'); expect(buttons[1]!.textContent).toContain('网页')
  await act(async () => buttons[0]!.click())
  expect(container.textContent).toContain('Codex 原聊天'); expect(sent).toBeNull()
  await act(async () => buttons[1]!.click())
  expect(container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(completed.title)
  expect(sent).toBeNull()
})

it.each(['default', 'gemini'] as const)('selects %s from Codex and creates a new inherited chat on first send with stable retry IDs', async model => {
  const bodies: Record<string, string>[] = []
  const original = vi.mocked(fetch).getMockImplementation()!
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).includes('/overview')) return reply({ model: 'Sol', models: [{ id: 'default', name: 'Sol', model: 'sol-test' }, { id: 'gemini', name: 'Neon', model: 'neon-test' }], daily_limit: 50, used: 0, private_knowledge_enabled: true, knowledge_documents: 12, memory: '', conversations: [] })
    if (String(url).includes('/imports')) return reply([{ id: 'local-history-0001', title: '模型切换原聊天', updated_at: '2026-12-17T01:00:00Z' }])
    if (String(url).includes('/import?')) return reply({ id: 'local-history-0001', title: '模型切换原聊天', total_messages: 2, next_before: 0, messages: completed.messages })
    if (String(url).endsWith('/send')) {
      bodies.push(JSON.parse(options?.body as string))
      if (bodies.length === 1) throw new TypeError('lost receipt')
      return reply({ ...completed, id: bodies[0]!.conversation_id, origin_import_id: 'local-history-0001', model_key: model, context_mode: 'project' })
    }
    return original(url, options)
  })
  await open()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!.click())
  await change('#ai-question', '继续解释这段记录')
  const picker = container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!
  expect(picker.textContent).toContain('Codex')
  await act(async () => picker.click())
  await act(async () => document.querySelector<HTMLButtonElement>(`.ai-model-picker-options [data-model-key="${model}"]`)!.click())
  expect(bodies).toHaveLength(0)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('继续解释这段记录')
  expect(container.textContent).toContain('最近 20 条文字记录')
  expect(container.querySelectorAll('.ai-message')).toHaveLength(2)
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
  await act(async () => document.querySelector<HTMLButtonElement>(`.ai-model-picker-options [data-model-key="${model === 'default' ? 'gemini' : 'default'}"]`)!.click())
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toContain('上次发送结果尚未确认')
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(bodies).toHaveLength(2); expect(bodies[1]).toEqual(bodies[0])
  expect(bodies[0]).toMatchObject({ import_id: 'local-history-0001', context_mode: 'project' })
  expect(bodies[0]!.model_key).toBe(model === 'default' ? undefined : model)
  expect(bodies[0]!.conversation_id).not.toBe('local-history-0001')
  expect(vi.mocked(fetch).mock.calls.some(([url, options]) => String(url).endsWith('/bridge/send') && options?.method === 'POST')).toBe(false)
})

it('previews only the inherited text budget and can return to the complete original without saving', async () => {
  const original = vi.mocked(fetch).getMockImplementation()!
  const messages = Array.from({ length: 25 }, (_, index) => ({ id: `message-${index}`, role: 'user', status: 'completed', content: index === 24 ? '😀'.repeat(4001) : `原始消息 ${index}`, create_at: '', sources: [] }))
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).includes('/imports')) return reply([{ id: 'local-history-budget', title: '继承范围', updated_at: '2026-12-17T01:00:00Z' }])
    if (String(url).includes('/import?')) return reply({ id: 'local-history-budget', title: '继承范围', total_messages: 50, next_before: 25, messages })
    return original(url, options)
  })
  await open()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!.click())
  await change('#ai-question', '保留草稿')
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
  await act(async () => document.querySelector<HTMLButtonElement>('.ai-model-picker-options [data-model-key="default"]')!.click())
  expect(container.querySelectorAll('.ai-message')).toHaveLength(20)
  expect(container.querySelector('.ai-message-user p')?.textContent).toBe('原始消息 5')
  expect(Array.from(container.querySelectorAll('.ai-message-user p')).at(-1)?.textContent).toBe('😀'.repeat(4000))
  expect(container.querySelector('.ai-import-banner')?.textContent).toContain('已显示 20 / 50 条消息')
  expect(Array.from(container.querySelectorAll('.ai-import-banner button')).some(button => button.textContent === '加载更早消息')).toBe(false)
  await act(async () => Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-import-banner button')).find(button => button.textContent === '在 Codex 原聊天继续')!.click())
  expect(container.querySelectorAll('.ai-message')).toHaveLength(25)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('保留草稿')
  expect(container.querySelector('[aria-label="选择模型"]')?.textContent).toContain('Codex')
  expect(vi.mocked(fetch).mock.calls.every(([, options]) => options?.method !== 'POST')).toBe(true)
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
    if (String(url).includes('/overview')) {
      const response = await original(url, options)
      const value = await response.json()
      value.data.models = [{ id: 'default', name: 'GPT', model: 'gpt-test' }, { id: 'gemini', name: 'Gemini', model: 'gemini-test' }]
      return reply(value.data)
    }
    if (String(url).includes('/imports')) return reply([{ id: 'import-00000000001', title: '本地项目讨论', updated_at: '2026-11-07T08:00:00Z' }])
    if (String(url).includes('/import?')) return reply({ id: 'import-00000000001', title: '本地项目讨论', updated_at: '2026-11-07T08:00:00Z', total_messages: 2, next_before: 0, messages: completed.messages })
    return original(url, options)
  })
  await open()
  await act(async () => { container.querySelector('button[data-history-source="codex"]')!.dispatchEvent(new MouseEvent('click', { bubbles: true })) })
  expect(container.textContent).toContain('Codex 原聊天'); expect(sent).toBeNull()
  expect(container.querySelector('#ai-question')).not.toBeNull()
  expect(container.textContent).toContain('请先连接电脑')
  await act(async () => { Array.from(container.querySelectorAll('button')).find(button => button.textContent === '新建网页副本')!.click() })
  expect(container.textContent).toContain('网页副本 · 不会同步到 Codex 原聊天')
  const modelSelect = container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!
  expect(modelSelect).not.toBeNull()
  expect(modelSelect.closest('.ai-composer')).not.toBeNull()
  await act(async () => modelSelect.click())
  expect(document.querySelectorAll('.ai-model-picker-options [role="option"]')).toHaveLength(2)
  await act(async () => document.querySelector<HTMLButtonElement>('.ai-model-picker-options [data-model-key="default"]')!.click())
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
  await act(async () => Array.from(document.querySelectorAll<HTMLButtonElement>('.ai-attach-options button')).find(button => button.textContent === '照片或文件')!.click())
  expect(fileClick).toHaveBeenCalledOnce(); expect(cameraClick).not.toHaveBeenCalled(); expect(menu.open).toBe(false)
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  await act(async () => Array.from(document.querySelectorAll<HTMLButtonElement>('.ai-attach-options button')).find(button => button.textContent === '拍照提问')!.click())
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

it('previews a selected web-chat image locally and keeps the question and attachment after closing', async () => {
  privateKnowledge = false
  const file = { name: 'photo.png', media_type: 'image/png' as const, data: 'iVBORw0KGgo=' }
  vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue(file)
  await open()
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  Object.defineProperty(picker, 'files', { configurable: true, value: [new File(['png'], file.name, { type: 'image/png' })] })
  await act(async () => picker.dispatchEvent(new Event('change', { bubbles: true })))
  await change('#ai-question', '这张图怎么样？')
  const requests = vi.mocked(fetch).mock.calls.length
  const preview = container.querySelector<HTMLButtonElement>('.ai-attachment-preview')!
  await act(async () => preview.click())
  const dialog = container.querySelector<HTMLDialogElement>('.ai-image-preview')!
  expect(dialog.open).toBe(true)
  expect(dialog.querySelector('img')!.src).toBe('data:image/png;base64,' + file.data)
  expect(vi.mocked(fetch).mock.calls).toHaveLength(requests)
  expect(sent).toBeNull()
  await act(async () => dialog.querySelector<HTMLButtonElement>('[aria-label="关闭图片"]')!.click())
  expect(dialog.open).toBe(false)
  expect(dialog.querySelector('img')).toBeNull()
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('这张图怎么样？')
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain(file.name)
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(sent).toMatchObject({ content: '这张图怎么样？', attachments: [file] })
})

it('pastes a screenshot once before sending despite its second clipboard representation', async () => {
  privateKnowledge = false
  const attachment = { name: 'photo.png', media_type: 'image/png' as const, data: 'iVBORw0KGgo=' }
  const prepare = vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue(attachment)
  await open()
  await change('#ai-question', '分析这张图片')
  const first = new File(['pixels'], 'photo.png', { type: 'image/png', lastModified: 1 })
  const second = new File(['pixels'], 'clipboard.png', { type: 'image/png', lastModified: 2 })
  const event = new Event('paste', { bubbles: true, cancelable: true })
  Object.defineProperty(event, 'clipboardData', { value: {
    files: [first], items: [{ kind: 'file', type: 'image/png', getAsFile: () => second }], getData: () => '',
  } })
  await act(async () => container.querySelector('#ai-question')!.dispatchEvent(event))
  expect(event.defaultPrevented).toBe(true)
  expect(prepare).toHaveBeenCalledOnce()
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('分析这张图片')
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(sent).toMatchObject({ content: '分析这张图片', attachments: [attachment] })
})

it('retains files explicitly pasted twice and reports invalid files without losing valid ones', async () => {
  privateKnowledge = false
  const attachment = { name: 'notes.txt', media_type: 'text/plain' as const, data: '原文内容' }
  vi.spyOn(attachmentTools, 'prepareAttachment').mockImplementation(async file => {
    if (file.name === 'bad.zip') throw new Error('无法读取此文件')
    return attachment
  })
  await open()
  const file = new File(['原文内容'], 'notes.txt', { type: 'text/plain' })
  for (const files of [[file, new File(['binary'], 'bad.zip')], [file]]) {
    const event = new Event('paste', { bubbles: true, cancelable: true })
    Object.defineProperty(event, 'clipboardData', { value: { files, items: [], getData: () => '' } })
    await act(async () => container.querySelector('#ai-question')!.dispatchEvent(event))
    if (files.length === 2) expect(container.textContent).toContain('文件“bad.zip”未添加：无法读取此文件')
  }
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(2)
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(sent).toMatchObject({ attachments: [attachment, attachment] })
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
  const photoAction = Array.from(document.querySelectorAll<HTMLButtonElement>('.ai-attach-options button')).find(button => button.textContent === '照片或文件')!
  const cameraAction = Array.from(document.querySelectorAll<HTMLButtonElement>('.ai-attach-options button')).find(button => button.textContent === '拍照提问')!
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
  const photoAction = Array.from(document.querySelectorAll<HTMLButtonElement>('.ai-attach-options button')).find(button => button.textContent === '照片或文件')!
  const cameraAction = Array.from(document.querySelectorAll<HTMLButtonElement>('.ai-attach-options button')).find(button => button.textContent === '拍照提问')!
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

it('keeps a successful send separate from a failed chat-list refresh and retries only the list', async () => {
  privateKnowledge = false
  const original = vi.mocked(fetch).getMockImplementation()!
  let failOverview = false
  const posts: Record<string, unknown>[] = []
  vi.mocked(fetch).mockImplementation(async (url, options) => {
    if (String(url).includes('/overview') && failOverview) return reply(null, 500)
    if (String(url).endsWith('/send')) {
      posts.push(JSON.parse(options!.body as string))
      const response = await original(url, options)
      failOverview = true
      return response
    }
    return original(url, options)
  })
  await open(); await change('#ai-question', '成功接收后只刷新列表')
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(posts).toHaveLength(1)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('')
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('账号级撤销')
  expect(container.querySelector('.ai-composer [role="alert"]')).toBeNull()
  expect(container.querySelector('.ai-overview-error')?.textContent).toContain('对话列表暂时无法刷新，已发送的消息已保留。')
  expect(container.querySelector('.ai-layout')).not.toBeNull()
  const before = vi.mocked(fetch).mock.calls.length
  failOverview = false
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar .ai-overview-error button')!.click())
  const retryCalls = vi.mocked(fetch).mock.calls.slice(before)
  expect(retryCalls).toHaveLength(1)
  expect(String(retryCalls[0]![0])).toContain('/overview')
  expect(retryCalls[0]![1]?.method).toBe('GET')
  expect(posts).toHaveLength(1)
  expect(container.querySelector('.ai-overview-error')).toBeNull()
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('账号级撤销')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('')
})
