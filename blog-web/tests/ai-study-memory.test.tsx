import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import AIStudyStatus from '../src/components/AIStudyStatus'
import AIProjectLinkChat, { clearProjectDetailCache } from '../src/components/AIProjectLinkPanel'
import { aiApi, type AIConversation, type AIModelKey } from '../src/api/ai'
import { aiStudyApi, type AIStudySnapshot } from '../src/api/aiStudy'
import { aiProjectLinkApi, type ProjectLink } from '../src/api/aiProjectLink'
import { aiStudyId, isAIStudySaveKeyword, latestAIStudyConversation } from '../src/lib/aiStudy'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const topic = 'yia-blog:gx-police-ai-exam'
const link: ProjectLink = {
  link_id: 'link_study_mobile_001', project_id: 'yia-blog', workspace_id: 'workspace_study_0001', workspace_label: '手机同项目训练',
  engine: 'cc', native_session_id: 'native_study_0001', instance_id: 'instance_study_0001', device_id: 'device_study_0001',
  online: false, enabled: true, switch_epoch: 1, last_accepted_sequence: 0, writer_state: 'offline', allow_sol_fallback: true,
  capabilities: { protocol: 'stream_json', supports_resume: true, supports_interrupt: true, supports_attachments: false, supports_remote_approval: false },
  last_ledger_seq: 0, created_at: '', updated_at: '', last_heartbeat_at: '',
}
function snapshot(origin = link.link_id, study = topic, summary = ''): AIStudySnapshot {
  return { origin_link_id: origin, project_id: 'yia-blog', study_id: study, revision: summary ? 1 : 0, summary, progress: '', pending_question: '', archive_sha256: summary ? 'a'.repeat(64) : '', updated_at: summary ? '2026-12-27T10:00:00Z' : '', recent_turns: [], model: 'gpt-6.1-sol' }
}
function chat(id: string, study_id = topic, origin_link_id = link.link_id, model_key: AIModelKey = 'sol'): AIConversation {
  return { id, study_id, origin_link_id, origin_link_project_id: 'yia-blog', model_key, title: '同主题云端历史', context_mode: 'project', update_at: '2026-12-27T10:00:00Z', messages: [] }
}
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(complete => { resolve = complete })
  return { promise, resolve }
}
const reply = (data: unknown) => new Response(JSON.stringify({ code: 200, data }), { headers: { 'Content-Type': 'application/json' } })

beforeEach(() => {
  clearProjectDetailCache(); setLocale('zh-CN'); clearSession('admin'); clearSession('user')
  saveSession('admin', { token: 'study-test-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  vi.stubGlobal('fetch', vi.fn(async () => new Response(null, { status: 503 })))
})
afterEach(() => { cleanup(); clearProjectDetailCache(); clearSession('admin'); clearSession('user'); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('recognizes only the whole attachment-free save keyword and isolates canonical study topics', () => {
  expect(isAIStudySaveKeyword('  长期记忆化\n')).toBe(true)
  for (const value of ['“长期记忆化”', '`长期记忆化`', '请解释长期记忆化', '长期记忆化后继续']) expect(isAIStudySaveKeyword(value)).toBe(false)
  expect(isAIStudySaveKeyword('长期记忆化', 1)).toBe(false)
  expect(aiStudyId('yia-blog')).toBe(topic)
  expect(aiStudyId('yia-blog', topic)).toBe(topic)
  expect(aiStudyId('another-project')).not.toBe(topic)
  const older = { ...chat('study_old_00000001'), update_at: '2026-12-26T10:00:00Z' }
  const current = chat('study_new_00000001', topic, 'old_link_study_00001', 'cc')
  expect(latestAIStudyConversation([older, current, chat('another_topic_0001', 'yia-blog:math'), chat('another_project_01', 'other:gx-police-ai-exam')], topic)).toBe(current)
})

it('sends stable study identity and genuine archive unchanged with cancellation and admin authentication', async () => {
  const requests: { url: string; options: RequestInit }[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => { requests.push({ url, options }); return reply(snapshot()) }))
  const controller = new AbortController()
  await aiStudyApi.snapshot(link.link_id, topic, controller.signal)
  const command = { origin_link_id: link.link_id, study_id: topic, request_id: 'save_study_00000001', expected_revision: 0, summary: '真实摘要', progress: '训练到第三题', pending_question: '下一题原文', archive: '# 真实电脑原档\n完整正文' }
  await aiStudyApi.save(command, controller.signal)
  await aiApi.send('cloud_study_0000001', 'request_study_00001', '下一题', controller.signal, 'project', undefined, undefined, 'sol', undefined, undefined, undefined, link.link_id, topic)
  expect(new URL(requests[0]!.url, 'http://localhost').searchParams.get('study_id')).toBe(topic)
  expect(JSON.parse(requests[1]!.options.body as string)).toEqual(command)
  expect(JSON.parse(requests[2]!.options.body as string)).toMatchObject({ model_key: 'sol', context_mode: 'project', origin_link_id: link.link_id, study_id: topic })
  for (const item of requests) {
    expect(item.options.signal).toBeInstanceOf(AbortSignal)
    expect(item.options.credentials).toBe('omit')
    expect((item.options.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer study-test-token')
  }
})

it('cancels old status reads and ignores late responses after source, topic and account changes', async () => {
  const first = deferred<AIStudySnapshot>(), second = deferred<AIStudySnapshot>(), third = deferred<AIStudySnapshot>()
  const read = vi.spyOn(aiStudyApi, 'snapshot').mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise).mockReturnValueOnce(third.promise)
  const { rerender, container } = render(<AIStudyStatus originLinkId={link.link_id} studyId={topic} adminToken="study-test-token" />)
  rerender(<AIStudyStatus originLinkId="new_link_study_00001" studyId="yia-blog:math" adminToken="study-test-token" />)
  expect(read.mock.calls[0]![2]?.aborted).toBe(true)
  await act(async () => first.resolve(snapshot(link.link_id, topic, '旧端私有摘要')))
  expect(container.textContent).not.toContain('旧端私有摘要')
  rerender(<AIStudyStatus originLinkId="new_link_study_00001" studyId="yia-blog:math" adminToken="another-admin-token" />)
  expect(read.mock.calls[1]![2]?.aborted).toBe(true)
  await act(async () => second.resolve(snapshot('new_link_study_00001', 'yia-blog:math', '旧账号摘要')))
  expect(container.textContent).not.toContain('旧账号摘要')
  await act(async () => third.resolve(snapshot('new_link_study_00001', 'yia-blog:math', '新账号真实摘要')))
  expect(container.textContent).toContain('新账号真实摘要')
})

it('shows unsent drafts in four languages and clears stale ready status when reading fails', async () => {
  vi.spyOn(aiStudyApi, 'snapshot').mockResolvedValueOnce(snapshot(link.link_id, topic, '已存摘要')).mockRejectedValueOnce(new Error('无法读取训练'))
  const { container, rerender } = render(<AIStudyStatus originLinkId={link.link_id} studyId={topic} adminToken="study-test-token" unsent />)
  await waitFor(() => expect(container.textContent).toContain('已存摘要'))
  expect(container.textContent).toContain('当前草稿尚未发送，未计入云端记忆。')
  for (const [locale, label] of [['en', 'Cloud study'], ['ja', 'クラウド学習'], ['vi', 'Học trên đám mây']] as const) {
    await act(async () => setLocale(locale))
    expect(container.textContent).toContain(label)
  }
  await act(async () => setLocale('zh-CN'))
  rerender(<AIStudyStatus originLinkId={link.link_id} studyId={topic} adminToken="study-test-token" refreshKey="new-turn" unsent />)
  await waitFor(() => expect(container.textContent).toContain('无法读取训练'))
  expect(container.textContent).not.toContain('云端记忆已就绪')
  expect(container.textContent).not.toContain('已存摘要')
})

it('keeps an offline project draft out of the PC queue and explicitly passes it to cloud study', async () => {
  vi.spyOn(aiProjectLinkApi, 'detail').mockResolvedValue({ link, inputs: [], handoffs: [] })
  const send = vi.spyOn(aiProjectLinkApi, 'send')
  const continueCloud = vi.fn()
  render(<AIProjectLinkChat linkId={link.link_id} adminToken="study-test-token" initialLink={link} onContinueCloud={continueCloud} />)
  await screen.findByRole('button', { name: '云端继续刷题' })
  fireEvent.change(screen.getByLabelText('向项目发送输入'), { target: { value: '继续第三题' } })
  fireEvent.click(screen.getByRole('button', { name: '发送项目输入' }))
  await screen.findByText('电脑离线，输入已保留；请使用“云端继续刷题”。')
  expect(send).not.toHaveBeenCalled()
  expect((screen.getByLabelText('向项目发送输入') as HTMLTextAreaElement).value).toBe('继续第三题')
  fireEvent.click(screen.getByRole('button', { name: '云端继续刷题' }))
  expect(continueCloud).toHaveBeenCalledWith('继续第三题')
})

it('routes the exact project keyword to cloud while keeping quoted text as a normal offline draft', async () => {
  vi.spyOn(aiProjectLinkApi, 'detail').mockResolvedValue({ link, inputs: [], handoffs: [] })
  const send = vi.spyOn(aiProjectLinkApi, 'send'), continueCloud = vi.fn()
  render(<AIProjectLinkChat linkId={link.link_id} adminToken="study-test-token" initialLink={link} onContinueCloud={continueCloud} />)
  await screen.findByRole('button', { name: '云端继续刷题' })
  fireEvent.change(screen.getByLabelText('向项目发送输入'), { target: { value: '长期记忆化' } })
  fireEvent.click(screen.getByRole('button', { name: '发送项目输入' }))
  expect(continueCloud).toHaveBeenCalledWith('长期记忆化')
  expect(send).not.toHaveBeenCalled()
  continueCloud.mockClear()
  fireEvent.change(screen.getByLabelText('向项目发送输入'), { target: { value: '“长期记忆化”是什么意思' } })
  fireEvent.click(screen.getByRole('button', { name: '发送项目输入' }))
  expect(continueCloud).not.toHaveBeenCalled()
})

it('retains an unconfirmed PC request across unmount and retries its original identity without switching cloud', async () => {
  const online = { ...link, online: true, writer_state: 'idle' as const }
  vi.spyOn(aiProjectLinkApi, 'detail').mockResolvedValue({ link: online, inputs: [], handoffs: [] })
  const send = vi.spyOn(aiProjectLinkApi, 'send').mockRejectedValue(new Error('回执丢失'))
  const continueCloud = vi.fn()
  const first = render(<AIProjectLinkChat linkId={link.link_id} adminToken="study-test-token" initialLink={online} onContinueCloud={continueCloud} />)
  await waitFor(() => expect((screen.getByLabelText('向项目发送输入') as HTMLTextAreaElement).disabled).toBe(false))
  fireEvent.change(screen.getByLabelText('向项目发送输入'), { target: { value: '保留原任务' } })
  fireEvent.click(screen.getByRole('button', { name: '发送项目输入' }))
  await screen.findByText('回执丢失')
  first.unmount()
  render(<AIProjectLinkChat linkId={link.link_id} adminToken="study-test-token" initialLink={online} onContinueCloud={continueCloud} />)
  await screen.findByRole('button', { name: '重试原输入' })
  fireEvent.click(document.querySelector<HTMLElement>('.ai-project-link-chat .ai-workspace-tools summary')!)
  fireEvent.click(screen.getByRole('button', { name: '打开会话控制' }))
  const studyDetails = document.querySelector<HTMLDetailsElement>('.ai-study-status')!
  fireEvent.click(studyDetails.querySelector('summary')!)
  expect((screen.getByRole('button', { name: '云端继续刷题' }) as HTMLButtonElement).disabled).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: '重试原输入' }))
  await waitFor(() => expect(send).toHaveBeenCalledTimes(2))
  expect(send.mock.calls[1]![0]).toEqual(send.mock.calls[0]![0])
  expect(continueCloud).not.toHaveBeenCalled()
})

function setupWorkspace(initial: AIConversation[] = []) {
  const conversations = [...initial]
  const models = [{ id: 'default', name: 'Default', model: 'default-test' }, { id: 'sol', name: 'Sol', model: 'gpt-6.1-sol' }, { id: 'gemini', name: 'Neon', model: 'gemini-test' }, { id: 'cc', name: 'CC', model: 'cc-test' }]
  vi.spyOn(aiApi, 'openCloudChat').mockImplementation(async command => {
    const current = latestAIStudyConversation(conversations, command.study_id || topic) || chat('server_study_chat_001', command.study_id, command.origin_link_id)
    if (command.model_key) current.model_key = command.model_key
    if (!conversations.some(item => item.id === current.id)) conversations.push(current)
    return { conversation: current, models }
  })
  vi.spyOn(aiApi, 'selectChatModel').mockImplementation(async (id, key) => {
    const current = conversations.find(item => item.id === id)!
    current.model_key = key
    return current
  })
  vi.spyOn(aiApi, 'overview').mockImplementation(async () => ({ model: 'Default', models, memory: '', daily_limit: 50, used: 0, knowledge_documents: 0, private_knowledge_enabled: true, conversations: [...conversations] }))
  vi.spyOn(aiApi, 'conversation').mockImplementation(async id => conversations.find(item => item.id === id)!)
  vi.spyOn(aiApi, 'imports').mockResolvedValue([])
  vi.spyOn(aiApi, 'bridge').mockResolvedValue({ device_id: '', device_name: '', online: false, last_seen: '', thread_ids: [], jobs: [] })
  vi.spyOn(aiStudyApi, 'snapshot').mockImplementation(async (origin, study) => snapshot(origin, study))
  vi.spyOn(aiProjectLinkApi, 'list').mockResolvedValue({ links: [link] })
  vi.spyOn(aiProjectLinkApi, 'detail').mockResolvedValue({ link, inputs: [], handoffs: [] })
  const pcSend = vi.spyOn(aiProjectLinkApi, 'send')
  const send = vi.spyOn(aiApi, 'send').mockImplementation(async (id, request, content, _signal, mode, _import, _attachments, model, _shared, _fork, _search, origin, study) => {
    const value: AIConversation = { ...chat(id, study, origin, model), context_mode: mode || 'general', title: '已存云端训练', messages: [{ id: 'q-' + request, role: 'user', content, status: 'completed', create_at: '', sources: [], client_request_id: request }, { id: 'a-' + request, role: 'assistant', content: content === '长期记忆化' ? '服务器真实保存回执' : '训练回复', status: 'completed', create_at: '', sources: [], model_key: model }] }
    const index = conversations.findIndex(item => item.id === id)
    if (index < 0) conversations.push(value); else conversations[index] = value
    return value
  })
  return { send, pcSend }
}
async function openWorkspace() {
  const view = render(<MemoryRouter><AIView /></MemoryRouter>)
  const projectButton = await waitFor(() => {
    const button = Array.from(view.container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-conversation-list button[data-history-source="link"]')).find(item => item.textContent?.includes(link.workspace_label))
    expect(button).toBeTruthy()
    return button!
  })
  await act(async () => projectButton.click())
  await screen.findByRole('button', { name: '云端继续刷题' })
  return view
}
async function ask(container: HTMLElement, text: string) {
  fireEvent.change(container.querySelector('#ai-question')!, { target: { value: text } })
  await act(async () => fireEvent.submit(container.querySelector('#ai-composer')!))
}

it('starts mobile offline cloud study with Sol and retains origin, topic and request identity on save failure', async () => {
  vi.stubGlobal('innerWidth', 390)
  const { send, pcSend } = setupWorkspace()
  send.mockRejectedValueOnce(new Error('保存结果未确认'))
  const view = await openWorkspace()
  await act(async () => screen.getByRole('button', { name: '云端继续刷题' }).click())
  await ask(view.container, '长期记忆化')
  expect((view.container.querySelector('#ai-question') as HTMLTextAreaElement).value).toBe('长期记忆化')
  expect(view.container.textContent).not.toContain('服务器真实保存回执')
  expect(view.container.textContent).toContain('发送结果待确认')
  await act(async () => fireEvent.submit(view.container.querySelector('#ai-composer')!))
  expect(send.mock.calls[0]!.slice(0, 3)).toEqual(send.mock.calls[1]!.slice(0, 3))
  expect(send.mock.calls[0]![4]).toBe('project')
  expect(send.mock.calls[0]![7]).toBe('sol')
  expect(send.mock.calls[0]![11]).toBe(link.link_id)
  expect(send.mock.calls[0]![12]).toBe(topic)
  expect(view.container.textContent).toContain('服务器真实保存回执')
  expect(pcSend).not.toHaveBeenCalled()
})

it('reuses the latest same-study history across links and models, preserves its trusted source and supports model changes', async () => {
  const existing = chat('cloud_same_study_001', topic, 'old_trusted_link_0001', 'cc')
  const { send } = setupWorkspace([existing, chat('unrelated_topic_001', 'yia-blog:math')])
  const view = await openWorkspace()
  await act(async () => screen.getByRole('button', { name: '云端继续刷题' }).click())
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('cc')
  await act(async () => screen.getByRole('button', { name: '选择模型' }).click())
  await act(async () => screen.getByRole('option', { name: /Neon/ }).click())
  await ask(view.container, '切模型继续同主题')
  expect(send.mock.calls[0]![0]).toBe(existing.id)
  expect(send.mock.calls[0]![7]).toBe('gemini')
  expect(send.mock.calls[0]![11]).toBe(existing.origin_link_id)
  expect(send.mock.calls[0]![12]).toBe(topic)
})

it('keeps ordinary project and general messages free of implicit study identity', async () => {
  const requests: Record<string, unknown>[] = []
  vi.stubGlobal('fetch', vi.fn(async (_url: string, options: RequestInit) => { requests.push(JSON.parse(options.body as string) as Record<string, unknown>); return reply({}) }))
  await aiApi.send('ordinary_project_001', 'ordinary_request_01', 'Review code', undefined, 'project', undefined, undefined, 'cc', undefined, undefined, undefined, link.link_id)
  await aiApi.send('ordinary_general_01', 'ordinary_request_02', 'Hello')
  for (const request of requests) expect(request).not.toHaveProperty('study_id')
})

it('offers manual cloud study while the PC task is running without changing or replaying that task', async () => {
  const online = { ...link, online: true, writer_state: 'running' as const }
  vi.spyOn(aiProjectLinkApi, 'detail').mockResolvedValue({ link: online, handoffs: [], inputs: [{ request_id: 'pc_running_study_01', link_id: link.link_id, switch_epoch: 1, sequence: 1, source: 'terminal', engine: 'cc', native_session_id: link.native_session_id, content: '电脑原任务', status: 'running', created_at: '', updated_at: '' }] })
  vi.spyOn(aiStudyApi, 'snapshot').mockResolvedValue(snapshot())
  const pcSend = vi.spyOn(aiProjectLinkApi, 'send'), handoff = vi.spyOn(aiProjectLinkApi, 'handoff'), disable = vi.spyOn(aiProjectLinkApi, 'disable'), continueCloud = vi.fn()
  render(<AIProjectLinkChat linkId={link.link_id} adminToken="study-test-token" initialLink={online} onContinueCloud={continueCloud} />)
  await screen.findByText('电脑原任务')
  fireEvent.click(document.querySelector<HTMLElement>('.ai-project-link-chat .ai-workspace-tools summary')!)
  fireEvent.click(screen.getByRole('button', { name: '打开会话控制' }))
  fireEvent.click(document.querySelector('.ai-study-status summary')!)
  fireEvent.click(screen.getByRole('button', { name: '云端继续刷题' }))
  expect(continueCloud).toHaveBeenCalledWith('')
  expect(pcSend).not.toHaveBeenCalled(); expect(handoff).not.toHaveBeenCalled(); expect(disable).not.toHaveBeenCalled()
  expect(screen.getByText('电脑原任务')).toBeTruthy()
})

it('aborts an in-flight cloud save on account departure and discards its late receipt', async () => {
  const { send } = setupWorkspace()
  const pendingSave = deferred<AIConversation>()
  send.mockReturnValueOnce(pendingSave.promise)
  const first = await openWorkspace()
  await act(async () => screen.getByRole('button', { name: '云端继续刷题' }).click())
  fireEvent.change(first.container.querySelector('#ai-question')!, { target: { value: '长期记忆化' } })
  await act(async () => fireEvent.submit(first.container.querySelector('#ai-composer')!))
  expect(send).toHaveBeenCalledOnce()
  first.unmount()
  expect(send.mock.calls[0]![3]?.aborted).toBe(true)
  saveSession('admin', { token: 'next-study-admin', expire: '', data: { id: 2, role: 0, status: 1, avatar: '' } })
  const next = render(<MemoryRouter><AIView /></MemoryRouter>)
  await waitFor(() => expect(next.container.querySelector('#ai-question')).toBeTruthy())
  fireEvent.change(next.container.querySelector('#ai-question')!, { target: { value: '新账号草稿' } })
  await act(async () => pendingSave.resolve({ ...chat('old_cloud_study_001'), messages: [{ id: 'old_receipt_000001', role: 'assistant', content: '旧账号保存成功回执', status: 'completed', create_at: '', sources: [] }] }))
  expect((next.container.querySelector('#ai-question') as HTMLTextAreaElement).value).toBe('新账号草稿')
  expect(next.container.textContent).not.toContain('旧账号保存成功回执')
})

it('retains an unsent model choice when reopening the same study through project controls', async () => {
  setupWorkspace([chat('cloud_model_choice_01', topic, link.link_id, 'cc')])
  const view = await openWorkspace()
  await act(async () => screen.getByRole('button', { name: '云端继续刷题' }).click())
  await act(async () => screen.getByRole('button', { name: '选择模型' }).click())
  await act(async () => screen.getByRole('option', { name: /Neon/ }).click())
  const projectButton = Array.from(view.container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-conversation-list button[data-history-source="link"]')).find(button => button.textContent?.includes(link.workspace_label))!
  await act(async () => projectButton.click())
  await act(async () => screen.getByRole('button', { name: '云端继续刷题' }).click())
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('gemini')
})

it('keeps the model menu focused when the delayed cloud-open frame runs', async () => {
  const frames = new Map<number, FrameRequestCallback>()
  let nextFrame = 0
  vi.stubGlobal('requestAnimationFrame', vi.fn((callback: FrameRequestCallback) => {
    frames.set(++nextFrame, callback)
    return nextFrame
  }))
  vi.stubGlobal('cancelAnimationFrame', vi.fn((id: number) => frames.delete(id)))
  setupWorkspace([chat('cloud_model_focus_01', topic, link.link_id, 'cc')])
  const view = await openWorkspace()
  await act(async () => screen.getByRole('button', { name: '云端继续刷题' }).click())
  await act(async () => screen.getByRole('button', { name: '选择模型' }).click())
  const focusedOption = document.activeElement
  expect(focusedOption?.getAttribute('role')).toBe('option')
  await act(async () => {
    const pending = [...frames.values()]
    frames.clear()
    for (const callback of pending) callback(performance.now())
  })
  expect(document.activeElement).toBe(focusedOption)
  expect(screen.getByRole('listbox', { name: '选择模型' })).toBeTruthy()
  await act(async () => screen.getByRole('option', { name: /Neon/ }).click())
  expect(view.container.querySelector('.ai-model-picker-trigger')?.getAttribute('data-model-key')).toBe('gemini')
})

it('does not expose a previous account project draft when the panel identity changes in place', async () => {
  vi.spyOn(aiProjectLinkApi, 'detail').mockResolvedValue({ link, handoffs: [], inputs: [] })
  const view = render(<AIProjectLinkChat linkId={link.link_id} adminToken="study-test-token" initialLink={link} />)
  await waitFor(() => expect((screen.getByLabelText('向项目发送输入') as HTMLTextAreaElement).disabled).toBe(false))
  fireEvent.change(screen.getByLabelText('向项目发送输入'), { target: { value: '旧账号私有草稿' } })
  view.rerender(<AIProjectLinkChat linkId={link.link_id} adminToken="new-account-token" initialLink={link} />)
  expect((screen.getByLabelText('向项目发送输入') as HTMLTextAreaElement).value).toBe('')
})
