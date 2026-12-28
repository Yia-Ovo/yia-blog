import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { aiApi, type AIConversation } from '../src/api/ai'
import { aiProjectLinkApi, type ProjectLink } from '../src/api/aiProjectLink'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const link: ProjectLink = {
  link_id: 'link_source_00000001', project_id: 'yia-blog', workspace_id: 'workspace_source_0001', workspace_label: '原项目终端',
  engine: 'cc', native_session_id: 'session_source_0001', instance_id: 'instance_source_0001', device_id: 'device_source_0001',
  online: false, enabled: true, switch_epoch: 1, last_accepted_sequence: 0, writer_state: 'offline', allow_sol_fallback: true,
  capabilities: { protocol: 'stream_json', supports_resume: true, supports_interrupt: true, supports_attachments: false, supports_remote_approval: false },
  last_ledger_seq: 0, created_at: '', updated_at: '', last_heartbeat_at: '',
}
beforeEach(() => {
  setLocale('zh-CN'); clearSession('admin'); clearSession('user')
  saveSession('admin', { token: 'cloud-source-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  Object.defineProperties(HTMLDialogElement.prototype, { showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } }, close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } } })
  vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 503 })))
})
afterEach(() => { cleanup(); clearSession('admin'); clearSession('user'); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('captures the original link before cloud switch, keeps retry identity, reopens its binding and clears a normal new chat source', async () => {
  const conversations: AIConversation[] = []
  vi.spyOn(aiApi, 'openCloudChat').mockImplementation(async command => {
    const current: AIConversation = conversations.find(item => item.study_id === command.study_id) || { id: 'server_source_chat01', title: '云端接续', context_mode: 'project', origin_link_id: command.origin_link_id, study_id: command.study_id, model_key: command.model_key || 'sol', update_at: '', messages: [] }
    if (!conversations.some(item => item.id === current.id)) conversations.push(current)
    return { conversation: current, models: [{ id: 'default', name: 'Default', model: 'default-test' }, { id: 'sol', name: 'Sol', model: 'gpt-6.1-sol' }] }
  })
  vi.spyOn(aiApi, 'overview').mockImplementation(async () => ({ model: 'Sol', models: [{ id: 'default', name: 'Default', model: 'default-test' }, { id: 'sol', name: 'Sol', model: 'gpt-6.1-sol' }], memory: '', daily_limit: 50, used: 0, knowledge_documents: 0, private_knowledge_enabled: true, conversations: [...conversations] }))
  vi.spyOn(aiApi, 'conversation').mockImplementation(async id => conversations.find(value => value.id === id)!)
  vi.spyOn(aiApi, 'imports').mockResolvedValue([])
  vi.spyOn(aiApi, 'bridge').mockResolvedValue({ device_id: '', device_name: '', online: false, last_seen: '', thread_ids: [], jobs: [] })
  vi.spyOn(aiProjectLinkApi, 'list').mockResolvedValue({ links: [link] })
  vi.spyOn(aiProjectLinkApi, 'detail').mockResolvedValue({ link, inputs: [], handoffs: [] })
  let first = true
  const send = vi.spyOn(aiApi, 'send').mockImplementation(async (id, _request, content, _signal, mode, _import, _attachments, model, _shared, _fork, _search, origin, study) => {
    if (first) { first = false; throw new TypeError('lost receipt') }
    const saved: AIConversation = { id, title: origin ? '云端接续' : '普通新会话', context_mode: mode || 'general', model_key: model, study_id: study, update_at: '', ...(origin ? { origin_link_id: origin } : {}), messages: [{ id: 'question-' + conversations.length, role: 'user', status: 'completed', content, create_at: '', sources: [] }] }
    const index = conversations.findIndex(value => value.id === id)
    if (index >= 0) conversations[index] = saved; else conversations.push(saved)
    return saved
  })
  const { container } = render(<MemoryRouter><AIView /></MemoryRouter>)
  await act(async () => { await Promise.resolve() })
  const historyButton = (title: string) => Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-conversation-list button[data-history-source]')).find(value => value.textContent?.includes(title))!
  await act(async () => historyButton(link.workspace_label).click())
  await act(async () => screen.getByRole('button', { name: '云端继续刷题' }).click())
  const question = () => container.querySelector<HTMLTextAreaElement>('#ai-question')!
  const ask = async (text: string) => { fireEvent.change(question(), { target: { value: text } }); await act(async () => fireEvent.submit(container.querySelector('form')!)) }
  await ask('继承原项目')
  await act(async () => fireEvent.submit(container.querySelector('form')!))
  expect(send.mock.calls[0]![11]).toBe(link.link_id)
  expect(send.mock.calls[1]![11]).toBe(link.link_id)
  expect(send.mock.calls[1]![0]).toBe(send.mock.calls[0]![0])
  expect(send.mock.calls[1]![1]).toBe(send.mock.calls[0]![1])
  const cloudId = send.mock.calls[1]![0]
  const newChat = Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar button')).find(value => value.textContent?.includes('新建对话'))!
  await act(async () => newChat.click())
  await ask('普通问题')
  expect(send.mock.calls[2]![11]).toBeUndefined()
  await act(async () => historyButton('云端接续').click())
  await ask('继续绑定来源')
  expect(send.mock.calls[3]![0]).toBe(cloudId)
  expect(send.mock.calls[3]![11]).toBe(link.link_id)
})
