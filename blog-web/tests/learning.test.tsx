import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import LearningView from '../src/views/LearningView'
import AIView from '../src/views/AIView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import { renderLearningMarkdown } from '../src/lib/learningMarkdown'

let root: Root, container: HTMLDivElement
const doc = { id: 'a'.repeat(64), path: '.private/03-学习笔记/notes.md', title: '权限笔记', category: '03-学习笔记', format: 'md', revision: 'b'.repeat(64), updated_at: '2026-11-08T00:00:00Z', content: '# 权限笔记\n\n正文仅供自己学习。', progress: { document_id: 'a'.repeat(64), revision: 'b'.repeat(64), percent: 63, completed: false, updated_at: '2026-11-08T00:01:00Z' } }
const reply = (data: unknown) => new Response(JSON.stringify({ code: 200, data }))
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, { showModal: { configurable: true, value: function(this: HTMLDialogElement) { this.open = true } }, close: { configurable: true, value: function(this: HTMLDialogElement) { this.open = false } } })
  clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  saveSession('admin', { token: 'owner-fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => { await act(async () => root.unmount()); container.remove(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks() })
async function render(path = '/admin/learning') { await act(async () => root.render(<MemoryRouter initialEntries={[path]}><Routes><Route path="/admin/learning" element={<LearningView />} /><Route path="/admin/ai" element={<AIView />} /></Routes></MemoryRouter>)) }

it('reads a full private document, restores progress and saves explicit completion without a model request', async () => {
  const saves: unknown[] = [], requests: string[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    requests.push(url); expect((options.headers as Record<string,string>)['Admin-Authorization']).toBe('Bearer owner-fixture')
    if (url.includes('/progress')) { saves.push(JSON.parse(options.body as string)); return reply(null) }
    if (url.includes('/documents')) return reply({ documents: [doc] })
    return reply(doc)
  }))
  await render('/admin/learning?doc='+doc.id)
  expect(container.querySelector('.learning-body')?.textContent).toContain('正文仅供自己学习')
  expect(container.querySelector('.learning-progress')?.textContent).toContain('63%')
  await act(async () => container.querySelector<HTMLButtonElement>('.learning-progress button')!.click())
  expect(saves[0]).toEqual({ id: doc.id, revision: doc.revision, percent: 63, completed: true })
  expect(requests.some(url => url.includes('/ai/'))).toBe(false)
})

it('searches content and opens the mobile directory without exposing duplicate input IDs', async () => {
  const requests: string[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string) => { requests.push(url); return reply({ documents: [doc] }) }))
  await render()
  expect(container.textContent).toContain('继续上次阅读')
  expect(container.querySelectorAll('#learning-search')).toHaveLength(1)
  const input = container.querySelector<HTMLInputElement>('#learning-search')!
  await act(async () => { Object.getOwnPropertyDescriptor(HTMLInputElement.prototype,'value')!.set!.call(input,'权限'); input.dispatchEvent(new Event('input',{bubbles:true})) })
  await act(async () => input.form!.dispatchEvent(new Event('submit',{bubbles:true,cancelable:true})))
  expect(requests.some(url => new URL(url,'https://example.test').searchParams.get('q') === '权限')).toBe(true)
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="打开学习目录"]')!.click())
  expect(container.querySelector<HTMLDialogElement>('dialog')!.open).toBe(true)
})

it('prefills a project question for review and does not automatically send document content to AI', async () => {
  let sends = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/ai/send')) { sends++; return reply(null) }
    if (url.includes('/ai/overview')) return reply({ model:'gpt-6.1-sol',daily_limit:50,used:0,private_knowledge_enabled:true,knowledge_documents:1,memory:'',conversations:[] })
    if (url.includes('/ai/imports')) return reply([])
    if (url.includes('/ai/bridge')) return reply(null)
    if (url.includes('/documents')) return reply({ documents: [doc] })
    return reply(doc)
  }))
  await render('/admin/learning?doc='+doc.id)
  await act(async () => container.querySelector<HTMLButtonElement>('.learning-document-heading button')!.click())
  const question = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  expect(question.value).toContain('权限笔记'); expect(question.value).toContain(doc.path)
  expect(container.querySelector('.ai-context-switch button[aria-pressed="true"]')?.textContent).toContain('项目资料')
  expect(sends).toBe(0)
})

it('does not retain a document or catalog when the server refuses access', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({code:15001,data:null,msg:'denied'}))))
  await render()
  expect(container.querySelector('.learning-body')).toBeNull()
  expect(container.textContent).toContain('学习资料仅向资料所有者开放')
})

it('removes private media requests and maps only known relative document links', () => {
  const second={...doc,id:'c'.repeat(64),path:'.private/03-学习笔记/next.md'}
  const html=renderLearningMarkdown('[下一篇](next.md) [配置](../05-部署运维/config.md) ![图](https://example.test/track) <script>bad()</script>',doc,[doc,second])
  expect(html).toContain('data-learning-id="'+second.id+'"')
  expect(html).not.toContain('src=');expect(html).not.toContain('<script>');expect(html).not.toContain('href="../05-部署运维')
})
