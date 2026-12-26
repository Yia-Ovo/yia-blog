import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { aiApi, type AIAttachment, type AIConversation, type AIOverview } from '../src/api/ai'
import { aiProjectLinkApi } from '../src/api/aiProjectLink'
import * as attachmentTools from '../src/lib/aiAttachments'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const A: AIConversation = { id: 'review-A', title: '会话 A', context_mode: 'general', update_at: '', messages: [{ id: 'a-answer', role: 'assistant', status: 'completed', content: 'A 的回答', create_at: '', sources: [] }] }
const B: AIConversation = { id: 'review-B', title: '会话 B', context_mode: 'general', update_at: '', messages: [{ id: 'b-answer', role: 'assistant', status: 'completed', content: 'B 的回答', create_at: '', sources: [] }] }
const attachment: AIAttachment = { name: 'B.txt', media_type: 'text/plain', data: 'B 附件内容' }
function fixture(privateKnowledge = false) {
  let conversations = [A, B]
  vi.spyOn(aiApi, 'overview').mockImplementation(async () => ({ model: 'Sol', models: [{ id: 'default', name: 'Sol', model: 'sol-test' }], private_knowledge_enabled: privateKnowledge, knowledge_documents: 12, memory: '', daily_limit: 50, used: 0, conversations } satisfies AIOverview))
  vi.spyOn(aiApi, 'conversation').mockImplementation(async id => id === A.id ? A : B)
  vi.spyOn(aiApi, 'imports').mockResolvedValue([])
  vi.spyOn(aiApi, 'bridge').mockResolvedValue({ device_id: '', device_name: '', online: false, last_seen: '', thread_ids: [], jobs: [] })
  vi.spyOn(aiProjectLinkApi, 'list').mockResolvedValue({ links: [] })
  vi.spyOn(aiApi, 'learning').mockResolvedValue({ records: [] })
  vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue(attachment)
  return { removeA: () => { conversations = [B] } }
}
beforeEach(() => {
  setLocale('zh-CN'); clearSession('admin'); clearSession('user')
  saveSession('admin', { token: 'review-web-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { if (!this.open) return; this.open = false; this.dispatchEvent(new Event('close')) } },
  })
})
afterEach(() => { cleanup(); clearSession('admin'); clearSession('user'); vi.restoreAllMocks() })
async function choose(container: HTMLElement, title: string) {
  const button = Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-conversation-list > button')).find(value => value.textContent?.includes(title))!
  await act(async () => button.click())
}
async function attach(container: HTMLElement) {
  const picker = container.querySelector<HTMLInputElement>('input[aria-label="选择附件"]')!
  await act(async () => fireEvent.change(picker, { target: { files: [new File(['B'], 'B.txt', { type: 'text/plain' })] } }))
}

it('keeps B editable with its attachments after A deletion completes late', async () => {
  const state = fixture()
  let resolve!: (value: null) => void
  vi.spyOn(aiApi, 'remove').mockImplementation(() => new Promise<null>(done => { resolve = done }))
  const { container } = render(<MemoryRouter><AIView /></MemoryRouter>)
  await act(async () => { await Promise.resolve() })
  await choose(container, A.title)
  fireEvent.click(screen.getByRole('button', { name: '删除对话' }))
  await choose(container, B.title)
  const input = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  fireEvent.change(input, { target: { value: 'B 继续开发的草稿' } })
  await attach(container)
  expect(screen.getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(false)
  state.removeA()
  await act(async () => { resolve(null); await Promise.resolve() })
  expect(container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(B.title)
  expect(input.value).toBe('B 继续开发的草稿')
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('B.txt')
  expect(container.textContent).toContain('B 的回答')
  expect(screen.getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(false)
})

it('views project sources in the real chat without losing its draft, attachment or scroll position', async () => {
  fixture(true)
  const send = vi.spyOn(aiApi, 'send').mockResolvedValue(B)
  const { container } = render(<MemoryRouter><AIView /></MemoryRouter>)
  await act(async () => { await Promise.resolve() })
  await choose(container, B.title)
  const input = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  fireEvent.change(input, { target: { value: 'B 的待发草稿' } }); await attach(container)
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!; pane.scrollTop = 100
  const trigger = container.querySelector<HTMLButtonElement>('.ai-project-toggle')!; trigger.focus()
  await act(async () => trigger.click())
  fireEvent.click(screen.getByRole('button', { name: '关闭项目资料' }))
  expect(container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(B.title)
  expect(input.value).toBe('B 的待发草稿')
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('B.txt')
  expect(pane.scrollTop).toBe(100)
  expect(document.activeElement).toBe(trigger)
  expect(send).not.toHaveBeenCalled()
})
