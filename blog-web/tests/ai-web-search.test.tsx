import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

let root: Root, container: HTMLDivElement
const reply = (data: unknown, code = 200, msg = '') => new Response(JSON.stringify({ code, data, msg }), { headers: { 'Content-Type': 'application/json' } })
const login = () => ({ token: 'web-search-admin-token', expire: '', data: { id: 1, role: 0 as const, status: 1 as const, avatar: '' } })
const importedThread = {
  id: 'offline-search-thread-0001',
  title: '离线联网原聊天',
  updated_at: '2026-12-22T10:00:00Z',
  total_messages: 1,
  next_before: 0,
  messages: [{ id: 'native-1', role: 'user', content: '之前的问题', status: 'completed', create_at: '2026-12-22T09:59:00Z', sources: [] }],
}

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

it('shows web search toggle when server enables it, sends web_search flag, and renders web sources as safe links', async () => {
  let sentBody: Record<string, unknown> | null = null
  const conversation = {
    id: 'conv-web-search-1',
    context_mode: 'general',
    title: '查一下 Go 1.25',
    update_at: '2026-12-22T10:01:00Z',
    messages: [
      { id: 'u1', role: 'user', content: '查一下 Go 1.25', status: 'completed', create_at: '2026-12-22T10:01:00Z', sources: [] },
      {
        id: 'a1', role: 'assistant', content: 'Go 1.25 已发布。', status: 'completed', create_at: '2026-12-22T10:01:01Z',
        sources: [{ path: 'https://go.dev/doc/devel/release', line: 0, updated_at: '2026-12-22T10:01:01Z', excerpt: 'Go 1.25 release notes.' }],
      },
    ],
  }
  vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
    if (url.includes('/overview')) return reply({ model: 'gpt-6.1-sol', private_knowledge_enabled: false, web_search_enabled: true, conversations: [], memory: '', daily_limit: 50, used: 0, knowledge_documents: 0 })
    if (url.endsWith('/admin/ai/send')) {
      sentBody = JSON.parse(options?.body as string)
      return reply({ ...conversation, id: sentBody?.conversation_id })
    }
    if (url.includes('/conversation?')) return reply(conversation)
    throw new Error('Unexpected fetch: ' + url)
  }))
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  const toggle = container.querySelector<HTMLButtonElement>('.ai-web-search-toggle')!
  expect(toggle).not.toBeNull()
  expect(toggle.getAttribute('aria-pressed')).toBe('false')
  await act(async () => toggle.click())
  expect(toggle.getAttribute('aria-pressed')).toBe('true')
  await act(async () => setInput('查一下 Go 1.25'))
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(sentBody).toMatchObject({ content: '查一下 Go 1.25', web_search: true })
  const link = container.querySelector<HTMLAnchorElement>('.ai-sources a')!
  expect(link).not.toBeNull()
  expect(link.href).toBe('https://go.dev/doc/devel/release')
  expect(link.rel).toContain('noopener')
  expect(container.querySelector('.ai-sources')?.textContent).not.toContain('release:0')
})

it('hides web search toggle in Codex original chat while PC is online and enables it when PC is offline', async () => {
  let online = true
  let bridgeSendBody: Record<string, unknown> | null = null
  vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
    if (url.includes('/overview')) return reply({ model: 'gpt-6.1-sol', private_knowledge_enabled: true, web_search_enabled: true, conversations: [], memory: '', daily_limit: 50, used: 0, knowledge_documents: 1 })
    if (url.includes('/imports')) return reply([importedThread])
    if (url.includes('/import?')) return reply(importedThread)
    if (url.endsWith('/link/list')) return reply({ links: [] })
    if (url.endsWith('/bridge')) return reply({ device_id: 'dev-1', device_name: 'PC', online, last_seen: '2026-12-22T10:00:00Z', thread_ids: [importedThread.id], jobs: [], files_enabled: true })
    if (url.endsWith('/bridge/send')) {
      bridgeSendBody = JSON.parse(options?.body as string)
      return reply({ id: bridgeSendBody?.id, thread_id: importedThread.id, content: bridgeSendBody?.content, status: 'running', executor: 'api', message: '电脑离线，由服务器回答。', created_at: '2026-12-22T10:01:00Z', updated_at: '2026-12-22T10:01:00Z' })
    }
    throw new Error('Unexpected fetch: ' + url)
  }))
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  expect(container.querySelector('.ai-web-search-toggle')).toBeNull()

  // 切换为离线状态后重新挂载，联网开关在原聊天离线云端模式下可见且发送到 /bridge/send。
  online = false
  await act(async () => root.unmount())
  root = createRoot(container)
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  const toggle = container.querySelector<HTMLButtonElement>('.ai-web-search-toggle')!
  expect(toggle).not.toBeNull()
  await act(async () => toggle.click())
  await act(async () => setInput('离线联网查一下最新 Go 版本'))
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(bridgeSendBody).toMatchObject({ thread_id: importedThread.id, content: '离线联网查一下最新 Go 版本', web_search: true })
})
