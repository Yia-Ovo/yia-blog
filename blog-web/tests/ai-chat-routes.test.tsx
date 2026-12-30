import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { aiApi, type AICloudChatView, type AIConversation, type AIModelOption } from '../src/api/ai'
import { aiProjectLinkApi, type ProjectLink } from '../src/api/aiProjectLink'
import { aiStudyApi } from '../src/api/aiStudy'
import { clearProjectDetailCache } from '../src/components/AIProjectLinkPanel'
import * as attachmentTools from '../src/lib/aiAttachments'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const models: AIModelOption[] = [
  { id: 'default', name: 'Default', model: 'default-test' },
  { id: 'sol', name: 'Sol', model: 'gpt-6.1-sol' },
  { id: 'cc', name: 'CC', model: 'cc-test' },
  { id: 'gemini', name: 'Neon', model: 'neon-test' },
  { id: 'future-model', name: 'Future', model: 'future-test' },
]
const link: ProjectLink = {
  link_id: 'link_cloud_route_001', project_id: 'yia-blog', workspace_id: 'workspace_cloud_route', workspace_label: '原电脑训练',
  engine: 'cc', native_session_id: 'native_cloud_route01', instance_id: 'instance_cloud_route', device_id: 'device_cloud_route01',
  online: false, enabled: true, switch_epoch: 1, last_accepted_sequence: 0, writer_state: 'offline', allow_sol_fallback: true,
  capabilities: { protocol: 'stream_json', supports_resume: true, supports_interrupt: true, supports_attachments: false, supports_remote_approval: false },
  last_ledger_seq: 0, created_at: '', updated_at: '', last_heartbeat_at: '',
}
const topic = 'yia-blog:gx-police-ai-exam'
const conversation = (id: string, title: string): AIConversation => ({
  id, title, context_mode: 'general', model_key: 'default', update_at: '2026-12-27T10:00:00Z',
  messages: [{ id: id + '-answer', role: 'assistant', status: 'completed', content: title + '的原回答', model_key: 'cc', create_at: '', sources: [] }],
})
const A = conversation('route_conversation_A', '会话 A')
const B = conversation('route_conversation_B', '会话 B')
const study: AIConversation = { ...conversation('route_existing_study', '服务器同主题训练'), context_mode: 'project', model_key: 'cc', study_id: topic, origin_link_id: 'old_trusted_link_001', origin_link_project_id: 'yia-blog' }

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}
function fixture(includeStudy = false, used = 0) {
  const chats = new Map([A, B, ...(includeStudy ? [study] : [])].map(item => [item.id, structuredClone(item)]))
  vi.spyOn(aiApi, 'overview').mockImplementation(async () => ({
    model: 'Default', models, memory: '', daily_limit: 50, used, knowledge_documents: 0, private_knowledge_enabled: true,
    conversations: [...chats.values()].map(item => ({ ...item, messages: undefined })),
  }))
  const read = vi.spyOn(aiApi, 'conversation').mockImplementation(async id => structuredClone(chats.get(id)!))
  vi.spyOn(aiApi, 'imports').mockResolvedValue([])
  vi.spyOn(aiApi, 'bridge').mockResolvedValue({ device_id: '', device_name: '', online: false, last_seen: '', thread_ids: [], jobs: [] })
  vi.spyOn(aiProjectLinkApi, 'list').mockResolvedValue({ links: [link] })
  vi.spyOn(aiProjectLinkApi, 'detail').mockResolvedValue({ link, handoffs: [], inputs: [] })
  vi.spyOn(aiStudyApi, 'snapshot').mockImplementation(async (origin_link_id, study_id) => ({
    origin_link_id, study_id: study_id || topic, project_id: 'yia-blog', revision: 1, summary: '', progress: '', pending_question: '第 165 题原文',
    archive_sha256: 'a'.repeat(64), updated_at: '', recent_turns: [], model: 'gpt-6.1-sol',
  }))
  const open = vi.spyOn(aiApi, 'openCloudChat').mockImplementation(async command => {
    const current = chats.get(study.id) || structuredClone(study)
    if (command.model_key) current.model_key = command.model_key
    chats.set(current.id, current)
    return { conversation: structuredClone(current), models }
  })
  const select = vi.spyOn(aiApi, 'selectChatModel').mockImplementation(async (id, key) => {
    const current = chats.get(id)!
    current.model_key = key
    return structuredClone(current)
  })
  const send = vi.spyOn(aiApi, 'send')
  const pcSend = vi.spyOn(aiProjectLinkApi, 'send')
  return { chats, open, select, read, send, pcSend }
}
async function choose(container: HTMLElement, title: string) {
  const button = await waitFor(() => {
    const item = Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-conversation-list > button')).find(item => item.textContent?.includes(title))
    expect(item).toBeTruthy()
    return item!
  })
  await act(async () => button.click())
}
async function openWorkspace() {
  const view = render(<MemoryRouter><AIView /></MemoryRouter>)
  await waitFor(() => expect(view.container.querySelector('#ai-question')).toBeTruthy())
  return view
}
async function pick(container: HTMLElement, label: string, option: RegExp) {
  await act(async () => within(container).getByRole('button', { name: label }).click())
  await act(async () => screen.getByRole('option', { name: option }).click())
}

beforeEach(() => {
  clearProjectDetailCache(); clearSession('admin'); clearSession('user'); setLocale('zh-CN')
  saveSession('admin', { token: 'cloud-route-test-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 503 })))
})
afterEach(() => { cleanup(); clearProjectDetailCache(); clearSession('admin'); clearSession('user'); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('sends registered model selections and cloud opens with admin authentication and cancellation', async () => {
  const requests: { url: string; options: RequestInit }[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    requests.push({ url, options })
    return new Response(JSON.stringify({ code: 200, data: url.includes('/open') ? { conversation: study, models } : A }))
  }))
  const controller = new AbortController()
  await aiApi.openCloudChat({ origin_link_id: link.link_id, study_id: topic, model_key: 'future-model', context_mode: 'project' }, controller.signal)
  await aiApi.selectChatModel(A.id, 'future-model', controller.signal)
  expect(requests.map(item => item.url)).toEqual([expect.stringContaining('/admin/ai/chat/open'), expect.stringContaining('/admin/ai/chat/model')])
  expect(JSON.parse(requests[0]!.options.body as string)).toMatchObject({ origin_link_id: link.link_id, study_id: topic, model_key: 'future-model' })
  expect(JSON.parse(requests[1]!.options.body as string)).toEqual({ conversation_id: A.id, model_key: 'future-model' })
  for (const item of requests) {
    expect((item.options.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer cloud-route-test-token')
    expect(item.options.signal).toBeInstanceOf(AbortSignal)
    expect(item.options.credentials).toBe('omit')
  }
})

it.each([390, 1366])('opens the server-selected same-study chat with the chosen model at %spx without sending a PC task', async width => {
  vi.stubGlobal('innerWidth', width)
  const state = fixture()
  const view = await openWorkspace()
  await choose(view.container, link.workspace_label)
  const input = await within(view.container).findByLabelText('向项目发送输入')
  fireEvent.change(input, { target: { value: '继续第165题' } })
  expect(view.container.querySelector('.ai-project-link-composer-meta')?.textContent).toContain('CC')
  await pick(view.container, '选择云端模型', /^Sol/)
  expect(state.open).toHaveBeenCalledWith({ origin_link_id: link.link_id, study_id: topic, context_mode: 'project', model_key: 'sol' }, expect.any(AbortSignal))
  expect(view.container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(study.title)
  expect((view.container.querySelector('#ai-question') as HTMLTextAreaElement).value).toBe('继续第165题')
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('sol')
  expect(state.send).not.toHaveBeenCalled(); expect(state.pcSend).not.toHaveBeenCalled()
  expect(state.chats.get(study.id)?.origin_link_id).toBe(study.origin_link_id)
})

it('shares a persisted model and newly completed original answer with another idle device while preserving its draft', async () => {
  const state = fixture()
  const first = await openWorkspace(), second = await openWorkspace()
  await choose(first.container, A.title); await choose(second.container, A.title)
  fireEvent.change(second.container.querySelector('#ai-question')!, { target: { value: '另一端未发草稿' } })
  await pick(first.container, '选择模型', /^Future/)
  expect(state.select).toHaveBeenCalledWith(A.id, 'future-model', expect.any(AbortSignal), undefined)
  const updated = state.chats.get(A.id)!
  updated.messages!.push({ id: 'phone-new-answer', role: 'assistant', status: 'completed', content: '手机新批改原文末尾_END', model_key: 'sol', create_at: '', sources: [] })
  await waitFor(() => {
    expect(second.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('future-model')
    expect(second.container.textContent).toContain('手机新批改原文末尾_END')
  }, { timeout: 4500 })
  expect((second.container.querySelector('#ai-question') as HTMLTextAreaElement).value).toBe('另一端未发草稿')
  expect(second.container.textContent).toContain('cc-test')
  expect(state.send).not.toHaveBeenCalled()
  expect(state.read.mock.calls.filter(([id]) => id === A.id).length).toBeGreaterThan(2)
}, 10000)

it('keeps the original model, draft and attachment when the server rejects a model change', async () => {
  const state = fixture()
  state.select.mockRejectedValueOnce(new Error('模型尚未配置'))
  vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue({ name: '原附件.txt', media_type: 'text/plain', data: '完整附件内容' })
  const view = await openWorkspace()
  await choose(view.container, A.title)
  fireEvent.change(view.container.querySelector('#ai-question')!, { target: { value: '保留待发问题' } })
  const upload = view.container.querySelector<HTMLInputElement>('input[aria-label="选择附件"]')!
  await act(async () => fireEvent.change(upload, { target: { files: [new File(['原文'], '原附件.txt', { type: 'text/plain' })] } }))
  await pick(view.container, '选择模型', /^Sol/)
  expect(view.container.textContent).toContain('模型尚未配置')
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('default')
  expect((view.container.querySelector('#ai-question') as HTMLTextAreaElement).value).toBe('保留待发问题')
  expect(view.container.querySelector('.ai-attachment-draft')?.textContent).toContain('原附件.txt')
  expect(state.send).not.toHaveBeenCalled()
})

it('replaces the send shortcut with model saving feedback while keeping the full model picker mounted', async () => {
  const state = fixture(), pending = deferred<AIConversation>()
  state.select.mockReturnValueOnce(pending.promise)
  const view = await openWorkspace()
  await choose(view.container, A.title)
  const hints = view.container.querySelectorAll('.ai-composer-hint').length
  await pick(view.container, '选择模型', /^Sol/)
  const submit = view.container.querySelector<HTMLElement>('.ai-input-submit')!
  const shortcut = view.container.querySelector('.ai-composer-shortcut')!
  expect(shortcut.textContent).toBe('正在保存模型选择…')
  expect(shortcut.getAttribute('role')).toBe('status')
  expect(submit.querySelector('.ai-model-picker')).not.toBeNull()
  expect(submit.querySelector('.ai-model-saving')?.textContent).toBe('正在保存模型选择…')
  expect(view.container.querySelectorAll('.ai-composer-hint')).toHaveLength(hints)
  await act(async () => pending.resolve({ ...A, model_key: 'sol' }))
  expect(shortcut.textContent).toBe('回车发送，Shift + 回车换行。')
  expect(shortcut.hasAttribute('role')).toBe(false)
  expect(submit.querySelector('.ai-model-saving')).toBeNull()
  expect(view.container.querySelector('.ai-model-picker-trigger')?.textContent).toBe('gpt-6.1-sol')
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('sol')
  expect(view.container.querySelectorAll('.ai-composer-hint')).toHaveLength(hints)
})

it('cancels a model change and discards its late response after switching to another conversation', async () => {
  const state = fixture(), pending = deferred<AIConversation>()
  state.select.mockReturnValueOnce(pending.promise)
  const view = await openWorkspace()
  await choose(view.container, A.title)
  await pick(view.container, '选择模型', /^Sol/)
  expect(within(view.container).getByRole('button', { name: '发送' }).hasAttribute('disabled')).toBe(true)
  await choose(view.container, B.title)
  fireEvent.change(view.container.querySelector('#ai-question')!, { target: { value: 'B的新草稿' } })
  expect(state.select.mock.calls[0]![2]?.aborted).toBe(true)
  await act(async () => pending.resolve({ ...A, model_key: 'sol' }))
  expect(view.container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(B.title)
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('default')
  expect((view.container.querySelector('#ai-question') as HTMLTextAreaElement).value).toBe('B的新草稿')
  expect(view.container.textContent).toContain(B.title + '的原回答')
})

it('keeps the PC draft and exposes a cloud-open failure instead of showing a fake successful switch', async () => {
  const state = fixture()
  state.open.mockRejectedValueOnce(new Error('云端Sol未配置'))
  const view = await openWorkspace()
  await choose(view.container, link.workspace_label)
  fireEvent.change(await within(view.container).findByLabelText('向项目发送输入'), { target: { value: '原电脑草稿' } })
  await pick(view.container, '选择云端模型', /^Sol/)
  expect(view.container.textContent).toContain('云端Sol未配置')
  expect((view.container.querySelector('#project-link-input') as HTMLTextAreaElement).value).toBe('原电脑草稿')
  expect(view.container.querySelector('.ai-project-link-composer-meta')?.textContent).toContain('CC')
  expect(state.send).not.toHaveBeenCalled(); expect(state.pcSend).not.toHaveBeenCalled()
})

it('aborts a cloud open when navigating away and ignores the old chat response', async () => {
  const state = fixture(), pending = deferred<AICloudChatView>()
  state.open.mockReturnValueOnce(pending.promise)
  const view = await openWorkspace()
  await choose(view.container, link.workspace_label)
  await pick(view.container, '选择云端模型', /^Sol/)
  await choose(view.container, B.title)
  fireEvent.change(view.container.querySelector('#ai-question')!, { target: { value: 'B保留原文' } })
  expect(state.open.mock.calls[0]![1]?.aborted).toBe(true)
  await act(async () => pending.resolve({ conversation: { ...study, model_key: 'sol' }, models }))
  expect(view.container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(B.title)
  expect((view.container.querySelector('#ai-question') as HTMLTextAreaElement).value).toBe('B保留原文')
  expect(view.container.querySelector('.ai-project-link-chat')).toBeNull()
})


it('rejects a cloud-open response from another topic and keeps the original project draft', async () => {
  const state = fixture()
  state.open.mockResolvedValueOnce({ conversation: { ...study, study_id: 'other:wrong-topic' }, models })
  const view = await openWorkspace()
  await choose(view.container, link.workspace_label)
  fireEvent.change(await within(view.container).findByLabelText('向项目发送输入'), { target: { value: '保留原项目输入' } })
  await pick(view.container, '选择云端模型', /^Sol/)
  expect(view.container.textContent).toContain('服务响应格式不正确，请稍后重试。')
  expect((view.container.querySelector('#project-link-input') as HTMLTextAreaElement).value).toBe('保留原项目输入')
  expect(state.send).not.toHaveBeenCalled()
})

it('rejects a model acknowledgement for another conversation without changing the selected chat', async () => {
  const state = fixture()
  state.select.mockResolvedValueOnce({ ...B, model_key: 'sol' })
  const view = await openWorkspace()
  await choose(view.container, A.title)
  fireEvent.change(view.container.querySelector('#ai-question')!, { target: { value: 'A的待发原文' } })
  await pick(view.container, '选择模型', /^Sol/)
  expect(view.container.textContent).toContain('服务响应格式不正确，请稍后重试。')
  expect(view.container.querySelector('.ai-chat-toolbar h2')?.textContent).toBe(A.title)
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('default')
  expect((view.container.querySelector('#ai-question') as HTMLTextAreaElement).value).toBe('A的待发原文')
})

it('keeps a newer remote model and answer when an older model acknowledgement arrives late', async () => {
  const state = fixture(), pending = deferred<AIConversation>()
  state.select.mockReturnValueOnce(pending.promise)
  const view = await openWorkspace()
  await choose(view.container, A.title)
  await pick(view.container, '选择模型', /^Sol/)
  const remote = state.chats.get(A.id)!
  remote.update_at = '2026-12-27T10:00:10Z'; remote.model_key = 'gemini'
  remote.messages!.push({ id: 'remote-newer-original', role: 'assistant', status: 'completed', content: '另一端较新的原文_END', model_key: 'gemini', create_at: '', sources: [] })
  await waitFor(() => expect(view.container.textContent).toContain('另一端较新的原文_END'), { timeout: 4500 })
  await act(async () => pending.resolve({ ...A, model_key: 'sol', update_at: '2026-12-27T10:00:01Z' }))
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('gemini')
  expect(view.container.textContent).toContain('另一端较新的原文_END')
}, 10000)

it('requires a model acknowledgement to match the requested model', async () => {
  const state = fixture()
  state.select.mockResolvedValueOnce({ ...A, model_key: 'gemini' })
  const view = await openWorkspace()
  await choose(view.container, A.title)
  await pick(view.container, '选择模型', /^Sol/)
  expect(view.container.textContent).toContain('服务响应格式不正确，请稍后重试。')
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('default')
  expect(state.send).not.toHaveBeenCalled()
})

it('shows the daily quota only to trial administrators', async () => {
  fixture(false, 12)
  saveSession('admin', { token: 'trial-route-test-token', expire: '', data: { id: 2, role: 1, status: 1, avatar: '' } })
  const trial = await openWorkspace()
  const quota = trial.container.querySelector<HTMLElement>('.ai-quota')!
  expect(quota.textContent).toBe('今日已用 12 / 50')
  expect(quota.dataset.tooltip).toBe('今日已用 12 次，剩余 38 次')
  trial.unmount()
  saveSession('admin', { token: 'cloud-route-test-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  const owner = await openWorkspace()
  expect(owner.container.querySelector('.ai-quota')).toBeNull()
})
