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
