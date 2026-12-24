import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

let root: Root, container: HTMLDivElement
const reply = (data: unknown, code = 200, msg = '') => new Response(JSON.stringify({ code, data, msg }), { headers: { 'Content-Type': 'application/json' } })
const login = () => ({ token: 'stream-admin-token', expire: '', data: { id: 1, role: 0 as const, status: 1 as const, avatar: '' } })

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false; this.dispatchEvent(new Event('close')) } },
  })
  clearSession('user'); clearSession('admin'); setLocale('zh-CN'); saveSession('admin', login())
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount())
  container.remove(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks()
})

function setInput(text: string) {
  const field = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(field, text)
  field.dispatchEvent(new Event('input', { bubbles: true }))
}

it('streams live status, failover model label, and incremental markdown tokens over SSE then locks in final reply', async () => {
  const encoder = new TextEncoder()
  let pushChunk: ((text: string) => void) | null = null
  let closeStream: (() => void) | null = null
  let finalReady = false
  let convID = ''
  let sseAborted = false

  vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
    if (url.includes('/overview')) {
      return reply({
        model: 'gpt-6.1-sol',
        models: [
          { id: 'default', name: 'Sol', model: 'gpt-6.1-sol' },
          { id: 'cc', name: 'CC', model: 'cc-model' },
          { id: 'gemini', name: 'Neon', model: 'neon-model' },
        ],
        private_knowledge_enabled: false,
        web_search_enabled: true,
        conversations: [],
        memory: '',
        daily_limit: 50,
        used: 1,
        knowledge_documents: 0,
      })
    }
    if (url.endsWith('/admin/ai/send')) {
      const body = JSON.parse(options?.body as string) as { conversation_id: string; request_id: string; content: string }
      convID = body.conversation_id
      return reply({
        id: convID,
        context_mode: 'general',
        model_key: 'gemini',
        title: body.content,
        update_at: '2026-12-24T02:00:00Z',
        messages: [
          { id: body.request_id + '-u', role: 'user', content: body.content, status: 'completed', create_at: '2026-12-24T02:00:00Z', sources: [] },
          { id: body.request_id + '-a', role: 'assistant', model_key: 'gemini', content: '', status: 'pending', create_at: '2026-12-24T02:00:00Z', sources: [] },
        ],
      })
    }
    if (url.includes('/admin/ai/events?')) {
      options?.signal?.addEventListener('abort', () => { sseAborted = true }, { once: true })
      const stream = new ReadableStream<Uint8Array>({
        start(controller) {
          pushChunk = text => controller.enqueue(encoder.encode(text))
          closeStream = () => controller.close()
        },
      })
      return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream; charset=utf-8' } })
    }
    if (url.includes('/conversation?')) {
      return reply({
        id: convID,
        context_mode: 'general',
        model_key: 'gemini',
        title: '流式测试',
        update_at: '2026-12-24T02:00:05Z',
        messages: [
          { id: 'u1', role: 'user', content: '流式测试', status: 'completed', create_at: '2026-12-24T02:00:00Z', sources: [] },
          finalReady
            ? { id: 'a1', role: 'assistant', model_key: 'cc', content: '**实时**流式答复', status: 'completed', create_at: '2026-12-24T02:00:05Z', sources: [{ path: 'https://go.dev/', line: 0, updated_at: '2026-12-24T02:00:05Z', excerpt: 'Go official' }] }
            : { id: 'a1', role: 'assistant', model_key: 'gemini', content: '', status: 'pending', create_at: '2026-12-24T02:00:00Z', sources: [] },
        ],
      })
    }
    throw new Error('Unexpected fetch: ' + url)
  }))

  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => setInput('流式测试'))
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))

  // SSE 已连接；先推切换备用通道状态帧。
  expect(pushChunk).not.toBeNull()
  await act(async () => {
    pushChunk!(`event: status\ndata: ${JSON.stringify({ type: 'status', conversation_id: convID, request_id: 'req-1', model_key: 'cc', message: '主通道响应超时，正在自动切换备用通道…', ts: '2026-12-24T02:00:01Z' })}\n\n`)
    await Promise.resolve()
  })
  expect(container.querySelector('.ai-waiting')?.textContent).toContain('主通道响应超时')
  expect(container.querySelector('.ai-message-assistant .ai-message-label')?.textContent).toContain('cc-model')

  // 增量正文帧实时渲染为 Markdown，不再显示静态等待提示。
  await act(async () => {
    pushChunk!(`event: delta\ndata: ${JSON.stringify({ type: 'delta', conversation_id: convID, request_id: 'req-1', model_key: 'cc', delta: '**实时**', ts: '2026-12-24T02:00:02Z' })}\n\n`)
    pushChunk!(`event: delta\ndata: ${JSON.stringify({ type: 'delta', conversation_id: convID, request_id: 'req-1', model_key: 'cc', delta: '流式答复', ts: '2026-12-24T02:00:03Z' })}\n\n`)
    await Promise.resolve()
  })
  expect(container.querySelector('.ai-message-assistant strong')?.textContent).toBe('实时')
  expect(container.querySelector('.ai-message-assistant .ai-answer')?.textContent).toContain('实时流式答复')

  // done 事件触发拉取最终持久化结果与来源外链，并干净中止 SSE 订阅。
  finalReady = true
  await act(async () => {
    pushChunk!(`event: done\ndata: ${JSON.stringify({ type: 'done', conversation_id: convID, request_id: 'req-1', model_key: 'cc', ts: '2026-12-24T02:00:05Z' })}\n\n`)
    closeStream?.()
    await new Promise(resolve => setTimeout(resolve, 20))
  })
  expect(container.querySelector<HTMLAnchorElement>('.ai-sources a')?.href).toBe('https://go.dev/')
  expect(sseAborted).toBe(true)
})

it('never flashes the welcome screen when switching conversations and reuses cached messages on revisit', async () => {
  let resolveConvA: ((value: Response) => void) | null = null
  let resolveConvB: ((value: Response) => void) | null = null
  let convAFetches = 0

  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/overview')) {
      return reply({
        model: 'gpt-6.1-sol',
        models: [{ id: 'default', name: 'Neon', model: 'neon-model' }],
        private_knowledge_enabled: false,
        web_search_enabled: true,
        conversations: [
          { id: 'conv-a', title: 'MySQL 隔离级别', context_mode: 'general', model_key: 'default', update_at: '2026-12-24T04:00:00Z' },
          { id: 'conv-b', title: '系统安全原则', context_mode: 'general', model_key: 'default', update_at: '2026-12-24T03:00:00Z' },
        ],
        memory: '',
        daily_limit: 50,
        used: 2,
        knowledge_documents: 0,
      })
    }
    if (url.includes('id=conv-a')) {
      convAFetches += 1
      return new Promise<Response>(resolve => { resolveConvA = resolve })
    }
    if (url.includes('id=conv-b')) {
      return new Promise<Response>(resolve => { resolveConvB = resolve })
    }
    throw new Error('Unexpected fetch: ' + url)
  }))

  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  const buttons = Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-conversation-list > button'))
  expect(buttons).toHaveLength(2)

  // 首次点击未缓存会话 A：接口未返回前绝不闪现「今天想聊什么？」欢迎页，标题栏立即显示会话标题。
  await act(async () => { buttons[0]!.click() })
  expect(container.querySelector('.ai-empty')).toBeNull()
  expect(container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe('MySQL 隔离级别')
  expect(container.querySelector('.ai-waiting')?.textContent).toContain('正在读取对话')

  await act(async () => {
    resolveConvA!(reply({
      id: 'conv-a',
      title: 'MySQL 隔离级别',
      context_mode: 'general',
      model_key: 'default',
      update_at: '2026-12-24T04:00:00Z',
      messages: [
        { id: 'ua', role: 'user', content: '对比 RC 和 RR', status: 'completed', create_at: '2026-12-24T04:00:00Z', sources: [] },
        { id: 'aa', role: 'assistant', model_key: 'default', content: 'RC 与 RR 的差异如下。', status: 'completed', create_at: '2026-12-24T04:00:01Z', sources: [] },
      ],
    }))
    await Promise.resolve()
  })
  expect(container.querySelector('.ai-message-assistant .ai-answer')?.textContent).toContain('RC 与 RR 的差异如下。')

  // 切到未缓存会话 B：同样不闪欢迎页。
  await act(async () => { buttons[1]!.click() })
  expect(container.querySelector('.ai-empty')).toBeNull()
  expect(container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe('系统安全原则')

  await act(async () => {
    resolveConvB!(reply({
      id: 'conv-b',
      title: '系统安全原则',
      context_mode: 'general',
      model_key: 'default',
      update_at: '2026-12-24T03:00:00Z',
      messages: [
        { id: 'ub', role: 'user', content: '写 3 句话', status: 'completed', create_at: '2026-12-24T03:00:00Z', sources: [] },
        { id: 'ab', role: 'assistant', model_key: 'default', content: '最小权限原则。', status: 'completed', create_at: '2026-12-24T03:00:01Z', sources: [] },
      ],
    }))
    await Promise.resolve()
  })

  // 切回已缓存会话 A：即使第二次 fetch 尚未返回，也能立即展示缓存消息、零等待提示、零欢迎页闪烁。
  await act(async () => { buttons[0]!.click() })
  expect(convAFetches).toBe(2)
  expect(container.querySelector('.ai-empty')).toBeNull()
  expect(container.querySelector('.ai-waiting')).toBeNull()
  expect(container.querySelector('.ai-message-assistant .ai-answer')?.textContent).toContain('RC 与 RR 的差异如下。')

  // 显式点击「新建对话」才回到欢迎页。
  await act(async () => { container.querySelector<HTMLButtonElement>('.ai-new-thread')!.click() })
  expect(container.querySelector('.ai-empty')?.textContent).toContain('今天想聊什么？')
})

it('smoothly unfolds large bursty SSE deltas across animation frames while revealing snapshots immediately', async () => {
  const encoder = new TextEncoder()
  let pushChunk: ((text: string) => void) | null = null
  const frames: FrameRequestCallback[] = []
  vi.stubGlobal('requestAnimationFrame', vi.fn((cb: FrameRequestCallback) => { frames.push(cb); return frames.length }))
  vi.stubGlobal('cancelAnimationFrame', vi.fn())

  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/overview')) {
      return reply({
        model: 'gpt-6.1-sol',
        models: [{ id: 'default', name: 'Neon', model: 'neon-model' }],
        private_knowledge_enabled: false,
        web_search_enabled: true,
        conversations: [{ id: 'conv-smooth', title: '平滑测试', context_mode: 'general', model_key: 'default', update_at: '2026-12-24T04:00:00Z' }],
        memory: '',
        daily_limit: 50,
        used: 1,
        knowledge_documents: 0,
      })
    }
    if (url.includes('/conversation?id=conv-smooth')) {
      return reply({
        id: 'conv-smooth',
        title: '平滑测试',
        context_mode: 'general',
        model_key: 'default',
        update_at: '2026-12-24T04:00:00Z',
        messages: [
          { id: 'u1', role: 'user', content: '长问题', status: 'completed', create_at: '2026-12-24T04:00:00Z', sources: [] },
          { id: 'a1', role: 'assistant', model_key: 'default', content: '', status: 'pending', create_at: '2026-12-24T04:00:00Z', sources: [] },
        ],
      })
    }
    if (url.includes('/admin/ai/events?')) {
      const stream = new ReadableStream<Uint8Array>({
        start(controller) { pushChunk = text => controller.enqueue(encoder.encode(text)) },
      })
      return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream; charset=utf-8' } })
    }
    throw new Error('Unexpected fetch: ' + url)
  }))

  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => {
    container.querySelector<HTMLButtonElement>('.ai-sidebar .ai-conversation-list > button')!.click()
    await new Promise(resolve => setTimeout(resolve, 10))
  })
  expect(pushChunk).not.toBeNull()

  // 重连 snapshot 立即可见，不从第 0 字重打。
  await act(async () => {
    pushChunk!(`event: snapshot\ndata: ${JSON.stringify({ active: true, conversation_id: 'conv-smooth', request_id: 'req-s', model_key: 'default', content: '已有前缀：' })}\n\n`)
    await Promise.resolve()
  })
  expect(container.querySelector('.ai-message-assistant .ai-answer')?.textContent?.trim()).toBe('已有前缀：')

  // 突发 80 字大块 delta 不会一帧瞬移，而是分帧渐进展开。
  const bigBurst = '这是一段模拟中转上游一次性积压吐出的较长回复内容，用于验证前端动画帧渐进展开策略避免块状跳动卡顿并最终完整落盘。'
  await act(async () => {
    pushChunk!(`event: delta\ndata: ${JSON.stringify({ type: 'delta', conversation_id: 'conv-smooth', request_id: 'req-s', model_key: 'default', delta: bigBurst, ts: '2026-12-24T04:00:01Z' })}\n\n`)
    await Promise.resolve()
  })
  expect(frames.length).toBeGreaterThan(0)
  await act(async () => { frames.shift()!(16) })
  const firstStepText = container.querySelector('.ai-message-assistant .ai-answer')?.textContent?.trim() || ''
  expect(firstStepText.length).toBeGreaterThan('已有前缀：'.length)
  expect(firstStepText.length).toBeLessThan(('已有前缀：' + bigBurst).length)

  // 跑完剩余动画帧后完整显示全部正文。
  await act(async () => {
    let guard = 40
    while (frames.length && guard-- > 0) frames.shift()!(16)
  })
  expect(container.querySelector('.ai-message-assistant .ai-answer')?.textContent?.trim()).toBe('已有前缀：' + bigBurst)
})

it('toggles AI answer style between vivid teal glow and clean document mode with localStorage persistence', async () => {
  window.localStorage.removeItem('yia-ai-answer-style')
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/overview')) {
      return reply({
        model: 'gpt-6.1-sol',
        models: [{ id: 'default', name: 'Neon', model: 'neon-model' }],
        private_knowledge_enabled: false,
        web_search_enabled: true,
        conversations: [],
        memory: '',
        daily_limit: 50,
        used: 0,
        knowledge_documents: 0,
      })
    }
    throw new Error('Unexpected fetch: ' + url)
  }))

  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  const chat = container.querySelector<HTMLElement>('.ai-chat')!
  const toggle = container.querySelector<HTMLButtonElement>('.ai-style-toggle')!
  expect(chat.dataset.answerStyle).toBe('vivid')
  expect(toggle.getAttribute('aria-pressed')).toBe('false')
  expect(toggle.textContent).toBe('冰青')

  await act(async () => { toggle.click() })
  expect(chat.dataset.answerStyle).toBe('clean')
  expect(toggle.getAttribute('aria-pressed')).toBe('true')
  expect(toggle.textContent).toBe('素雅')
  expect(window.localStorage.getItem('yia-ai-answer-style')).toBe('clean')

  // 重新挂载后保持记忆的素雅模式，再点击切回冰青模式。
  await act(async () => root.unmount())
  root = createRoot(container)
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  const chatAgain = container.querySelector<HTMLElement>('.ai-chat')!
  const toggleAgain = container.querySelector<HTMLButtonElement>('.ai-style-toggle')!
  expect(chatAgain.dataset.answerStyle).toBe('clean')
  await act(async () => { toggleAgain.click() })
  expect(chatAgain.dataset.answerStyle).toBe('vivid')
  expect(window.localStorage.getItem('yia-ai-answer-style')).toBe('vivid')
  window.localStorage.removeItem('yia-ai-answer-style')

  // 无痕/受限存储（setItem 抛错）下，仍应在当前会话内支持往返切换而不卡死在 clean。
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('QuotaExceededError') })
  await act(async () => { toggleAgain.click() })
  expect(chatAgain.dataset.answerStyle).toBe('clean')
  await act(async () => { toggleAgain.click() })
  expect(chatAgain.dataset.answerStyle).toBe('vivid')
})

it('falls back from 8s SSE polling to 2s polling immediately when SSE disconnects unexpectedly', async () => {
  vi.useFakeTimers()
  try {
    const encoder = new TextEncoder()
    let pushChunk: ((text: string) => void) | null = null
    let closeStream: (() => void) | null = null
    let convPolls = 0

    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/overview')) {
        return reply({
          model: 'gpt-6.1-sol',
          models: [{ id: 'default', name: 'Neon', model: 'neon-model' }],
          private_knowledge_enabled: false,
          web_search_enabled: true,
          conversations: [{ id: 'conv-drop', title: '断流回退', context_mode: 'general', model_key: 'default', update_at: '2026-12-24T04:00:00Z' }],
          memory: '',
          daily_limit: 50,
          used: 1,
          knowledge_documents: 0,
        })
      }
      if (url.includes('/conversation?id=conv-drop')) {
        convPolls += 1
        return reply({
          id: 'conv-drop',
          title: '断流回退',
          context_mode: 'general',
          model_key: 'default',
          update_at: '2026-12-24T04:00:00Z',
          messages: [
            { id: 'u1', role: 'user', content: '断流', status: 'completed', create_at: '2026-12-24T04:00:00Z', sources: [] },
            { id: 'a1', role: 'assistant', model_key: 'default', content: '', status: 'pending', create_at: '2026-12-24T04:00:00Z', sources: [] },
          ],
        })
      }
      if (url.includes('/admin/ai/events?')) {
        const stream = new ReadableStream<Uint8Array>({
          start(controller) {
            pushChunk = text => controller.enqueue(encoder.encode(text))
            closeStream = () => controller.close()
          },
        })
        return new Response(stream, { status: 200, headers: { 'Content-Type': 'text/event-stream; charset=utf-8' } })
      }
      throw new Error('Unexpected fetch: ' + url)
    }))

    await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
    await act(async () => { container.querySelector<HTMLButtonElement>('.ai-sidebar .ai-conversation-list > button')!.click() })
    await act(async () => { await Promise.resolve() })
    expect(convPolls).toBe(1)
    expect(pushChunk).not.toBeNull()

    // SSE 连接成功并推送活跃快照后，下一轮兜底轮询放宽到 8s；随后 SSE 意外断开。
    await act(async () => {
      pushChunk!(`event: snapshot\ndata: ${JSON.stringify({ active: true, conversation_id: 'conv-drop', request_id: 'req-d', model_key: 'default', content: '半截' })}\n\n`)
      await Promise.resolve()
    })
    await act(async () => { vi.advanceTimersByTime(2000); await Promise.resolve() })
    expect(convPolls).toBe(2) // 初次 2s 轮询触发并按 connected=true 排了 8s 定时器

    await act(async () => { closeStream!(); await Promise.resolve() })
    await act(async () => { vi.advanceTimersByTime(8000); await Promise.resolve() })
    expect(convPolls).toBe(3) // 8s 到期后检测到 connected=false，重新切回 2s 轮询
    await act(async () => { vi.advanceTimersByTime(2000); await Promise.resolve() })
    expect(convPolls).toBe(4)
  } finally {
    vi.useRealTimers()
  }
})
