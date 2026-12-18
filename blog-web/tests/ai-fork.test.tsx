import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { it, expect, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { saveSession, clearSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

it('binds a frozen plan and notes to first send and retry without refreshing original history', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true); setLocale('zh-CN')
  Object.defineProperties(HTMLDialogElement.prototype, { showModal: { configurable: true, value: function(this: HTMLDialogElement) { this.open = true } }, close: { configurable: true, value: function(this: HTMLDialogElement) { this.open = false } } })
  saveSession('admin', { token: 'fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  const node = document.createElement('div'); document.body.append(node); const root = createRoot(node)
  const messages = [{ id: 'u1', role: 'user', status: 'completed', content: '原问题', create_at: '', sources: [] }, { id: 'a1', role: 'assistant', status: 'completed', content: '冻结的完整回答', create_at: '', sources: [] }]
  const posts: Record<string, unknown>[] = []; let reads = 0
  const reply = (data: unknown) => new Response(JSON.stringify({ code: 200, data }))
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/overview')) return reply({ model: 'Sol', fork_snapshots: true, private_knowledge_enabled: true, daily_limit: 50, used: 0, knowledge_documents: 0, conversations: [] })
    if (url.includes('/imports')) return reply([{ id: 'original-00000001', title: '原聊天', updated_at: '' }])
    if (url.includes('/import?')) { reads++; return reply({ id: 'original-00000001', title: '原聊天', total_messages: 30, next_before: 0, messages }) }
    if (url.endsWith('/fork')) { const body = JSON.parse(options.body as string); return reply({ ...body, source_id: body.import_id, title: '原聊天', digest: 'a'.repeat(64), total_messages: 30, messages }) }
    if (url.endsWith('/send')) { posts.push(JSON.parse(options.body as string)); throw new TypeError('lost receipt') }
    return reply(null)
  }))
  try {
    await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
    await act(async () => node.querySelector<HTMLButtonElement>('[data-history-source="codex"]')!.click())
    await act(async () => node.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
    await act(async () => document.querySelector<HTMLButtonElement>('.ai-model-picker-options [data-model-key="default"]')!.click())
    expect(node.textContent).toContain('固定快照 · 已纳入 2 / 30 条文字')
    const change = async (id: string, value: string) => { const field = node.querySelector<HTMLTextAreaElement>(id)!; await act(async () => { Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(field, value); field.dispatchEvent(new Event('input', { bubbles: true })) }) }
    await change('#ai-fork-notes', '已确认：保留项目约束'); await change('#ai-question', '接着解释')
    const before = reads
    for (let i = 0; i < 2; i++) await act(async () => node.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
    expect(posts).toHaveLength(2); expect(posts[0]).toEqual(posts[1])
    expect(posts[0]).toMatchObject({ fork_notes: '已确认：保留项目约束', import_id: 'original-00000001' })
    expect(posts[0]!.fork_snapshot_id).toBe(posts[0]!.conversation_id)
    expect(node.querySelector<HTMLTextAreaElement>('#ai-fork-notes')!.disabled).toBe(true)
    expect(reads).toBe(before)
  } finally { await act(async () => root.unmount()); node.remove(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks() }
})
