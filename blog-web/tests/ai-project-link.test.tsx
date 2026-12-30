import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { useState } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIProjectLinkChat from '../src/components/AIProjectLinkPanel'
import AIView from '../src/views/AIView'
import { aiProjectLinkApi, createProjectInput, subscribeProjectLinkEvents } from '../src/api/aiProjectLink'
import type { ProjectApproval, ProjectDetail, ProjectEvent, ProjectLink } from '../src/api/aiProjectLink'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const link: ProjectLink = {
  link_id: 'lnk_test_0000000001', project_id: 'yia-blog', workspace_id: 'ws_test_00000001', workspace_label: 'Main workspace',
  engine: 'cc', native_session_id: 'sess_cc_00000001', instance_id: 'inst_test_00000001', device_id: 'dev_test_00000001',
  online: true, enabled: true, switch_epoch: 1, last_accepted_sequence: 2, writer_state: 'idle', allow_sol_fallback: true,
  capabilities: { protocol: 'stream_json', supports_resume: true, supports_interrupt: true, supports_attachments: false, supports_remote_approval: true },
  last_ledger_seq: 1, created_at: '2026-12-18T00:00:00Z', updated_at: '2026-12-18T00:00:00Z', last_heartbeat_at: '2026-12-18T00:00:00Z',
}
const detail = (): ProjectDetail => ({
  link: { ...link }, handoffs: [],
  inputs: [2, 1].map(sequence => ({ request_id: 'req_test_000000000' + sequence, link_id: link.link_id, sequence, switch_epoch: 1,
    source: sequence === 1 ? 'mobile' : 'terminal', engine: 'cc', native_session_id: link.native_session_id, status: sequence === 1 ? 'running' : 'stale_archived',
    content: 'Question ' + sequence, created_at: link.created_at, updated_at: link.updated_at })),
  latest_ledger: { ledger_id: 'ledger_test_00001', link_id: link.link_id, engine: 'cc', native_session_id: link.native_session_id,
    switch_epoch: 1, ledger_seq: 1, captured_at: link.updated_at, git_head: '1234abcd5678', git_branch: 'main', transcript_anchor: 'line:88',
    verified_commands: [{ command: 'go test ./...', exit_code: 0, summary: 'PASS', executed_at: link.updated_at }], user_decisions: ['Keep original history'], content_sha256: 'a'.repeat(64) },
})
const approval = (id = 'apr_test_000000001'): ProjectApproval => ({
  approval_id: id, request_id: 'req_test_0000000001', link_id: link.link_id, switch_epoch: 1, tool_name: 'edit_source',
  tool_summary: 'Apply reviewed change', status: 'pending', created_at: new Date().toISOString(), expires_at: new Date(Date.now() + 60000).toISOString(),
})
const reply = (data: unknown) => new Response(JSON.stringify({ code: 200, data }), { headers: { 'Content-Type': 'application/json' } })
let state: ProjectDetail, pendingApprovals: ProjectApproval[], requests: { path: string; body: Record<string, string> }[]
let streams: { controller: ReadableStreamDefaultController<Uint8Array>; signal: AbortSignal; cancelled: boolean; id: string }[]
function frame(type: string, payload: unknown) { return 'event: ' + type + '\ndata: ' + JSON.stringify(payload) + '\n\n' }
function event(type: ProjectEvent['type'], extra: Partial<ProjectEvent> = {}): ProjectEvent {
  return { type, link_id: link.link_id, switch_epoch: 1, ts: new Date().toISOString(), ...extra }
}
async function emit(type: ProjectEvent['type'], extra: Partial<ProjectEvent> = {}) {
  await act(async () => { streams.at(-1)!.controller.enqueue(new TextEncoder().encode(frame(type, event(type, extra)))) })
}
async function openChat(linkId = link.link_id) {
  render(<AIProjectLinkChat linkId={linkId} initialLink={state.link} />)
  await screen.findByText('Question 1')
  await waitFor(() => expect(streams).toHaveLength(1))
}
function openProjectControls() {
  fireEvent.click(document.querySelector<HTMLElement>('.ai-project-link-chat .ai-workspace-tools summary')!)
  fireEvent.click(screen.getByRole('button', { name: '打开会话控制' }))
}
function scrollingPane() {
  const pane = screen.getByLabelText('聊天记录') as HTMLDivElement
  let height = 1000, top = 0
  Object.defineProperties(pane, {
    clientHeight: { configurable: true, get: () => 400 },
    scrollHeight: { configurable: true, get: () => height },
    scrollTop: { configurable: true, get: () => top, set: (value: number) => { top = Math.max(0, Math.min(value, height - 400)) } },
  })
  return { pane, grow: (next: number) => { height = next } }
}
function contentResizeObservers() {
  const observers: { targets: Element[]; resize: () => void; disconnect: ReturnType<typeof vi.fn> }[] = []
  vi.stubGlobal('ResizeObserver', class {
    record: typeof observers[number]
    constructor(callback: ResizeObserverCallback) {
      this.record = { targets: [], resize: () => callback([], this as unknown as ResizeObserver), disconnect: vi.fn() }
      observers.push(this.record)
    }
    observe(target: Element) { this.record.targets.push(target) }
    unobserve() {}
    disconnect() { this.record.disconnect() }
  })
  return observers
}
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function(this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function(this: HTMLDialogElement) { this.open = false } },
  })
  clearSession('admin'); clearSession('user'); setLocale('zh-CN')
  saveSession('admin', { token: 'admin-project-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  state = detail(); pendingApprovals = []; requests = []; streams = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (options.signal?.aborted) throw new DOMException('Aborted', 'AbortError')
    expect((options.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer admin-project-token')
    expect(options.credentials).toBe('omit')
    if (url.includes('/events?')) {
      const id = new URL(url, 'http://localhost').searchParams.get('link_id')!
      const record = { controller: null as unknown as ReadableStreamDefaultController<Uint8Array>, signal: options.signal as AbortSignal, cancelled: false, id }
      const body = new ReadableStream<Uint8Array>({
        start(controller) { record.controller = controller; controller.enqueue(new TextEncoder().encode(frame('snapshot', { link: { ...state.link, link_id: id }, pending_approvals: pendingApprovals }))) },
        cancel() { record.cancelled = true },
      })
      streams.push(record); return new Response(body, { headers: { 'Content-Type': 'text/event-stream' } })
    }
    if (url.endsWith('/list')) return reply({ links: [state.link] })
    if (url.includes('/detail?')) return reply(state)
    const body = JSON.parse(options.body as string); requests.push({ path: url, body })
    if (url.endsWith('/review')) {
      const input = state.inputs.find(item => item.request_id === body.request_id)!
      input.reviewed_at = new Date().toISOString(); return reply(input)
    }
    if (url.endsWith('/disable')) { state.link.enabled = false; return reply(state.link) }
    if (url.endsWith('/delete')) { return reply({ deleted: true }) }
    if (url.endsWith('/approval')) return reply({ ...approval(body.approval_id), decision: body.decision, status: 'resolved' })
    if (url.endsWith('/send')) return reply({ ...state.inputs[0], ...body, status: 'queued', sequence: 3, source: 'mobile' })
    if (url.endsWith('/handoff/sol')) return reply({ handoff_id: 'ho_test_0000000001', link_id: link.link_id, from_epoch: 1, to_epoch: 2, from_engine: 'cc', from_session_id: link.native_session_id, to_engine: 'sol', stage: 'awaiting_stop_ack', trigger_reason: body.trigger_reason, created_at: new Date().toISOString(), updated_at: new Date().toISOString() })
    throw new Error('unexpected request: ' + url)
  }))
})
afterEach(() => { cleanup(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

it('keeps the project reading icon and input draft while hiding and restoring its composer', async () => {
  state.inputs = state.inputs.map(item => ({ ...item, status: 'completed', answer: '项目回复原文' }))
  function ReadingChat() {
    const [reading, setReading] = useState(false)
    return <section className="ai-page" data-reading={reading ? 'true' : undefined}><AIProjectLinkChat linkId={link.link_id} initialLink={state.link} readingMode={reading} onToggleReading={() => setReading(value => !value)} /></section>
  }
  const { container } = render(<ReadingChat />)
  await screen.findByText('Question 1')
  const field = container.querySelector<HTMLTextAreaElement>('#project-link-input')!
  fireEvent.change(field, { target: { value: '项目未发送草稿' } })
  const form = container.querySelector<HTMLFormElement>('#project-link-composer')!, button = container.querySelector<HTMLButtonElement>('.ai-reading-toggle')!, icon = button.querySelector('svg')!
  fireEvent.click(button)
  expect(form.hidden).toBe(true); expect(button.querySelector('svg')).toBe(icon)
  expect(button.getAttribute('data-tooltip')).toBe('继续提问'); expect(field.value).toBe('项目未发送草稿')
  fireEvent.click(button)
  expect(form.hidden).toBe(false); expect(container.querySelector('#project-link-input')).toBe(field)
  expect(button.querySelector('svg')).toBe(icon); expect(field.value).toBe('项目未发送草稿')
  expect(requests).toEqual([])
})

it('puts a failed project send into the shortcut slot without adding a hint row', async () => {
  await openChat()
  const originalFetch = globalThis.fetch
  vi.stubGlobal('fetch', vi.fn(async (url: RequestInfo | URL, options?: RequestInit) => {
    if (String(url).endsWith('/send')) throw new Error('项目发送失败')
    return originalFetch(url, options)
  }))
  const form = document.querySelector<HTMLFormElement>('#project-link-composer')!
  const slot = form.querySelector('.ai-composer-hint-slot')!
  const shortcut = slot.querySelector('.ai-composer-shortcut')!
  const hintCount = form.querySelectorAll('.ai-composer-hint').length
  expect(shortcut.hasAttribute('hidden')).toBe(false)
  fireEvent.change(form.querySelector('#project-link-input')!, { target: { value: '失败的项目输入' } })
  fireEvent.submit(form)
  await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('暂时连接不上服务'))
  expect(screen.getByRole('alert').closest('.ai-composer-hint-slot')).toBe(slot)
  expect(shortcut.hasAttribute('hidden')).toBe(true)
  expect(form.querySelectorAll('.ai-composer-hint')).toHaveLength(hintCount)
})

it('groups the cloud model picker with the send control like the main composer', async () => {
  render(<AIProjectLinkChat linkId={link.link_id} initialLink={state.link} onContinueCloud={() => {}} modelOptions={[{ id: 'sol', name: 'Sol', model: 'gpt-5-sol' }]} />)
  await screen.findByText('Question 1')
  const actions = document.querySelector('#project-link-composer .ai-input-actions')!
  const meta = actions.querySelector('.ai-project-link-composer-meta')!
  const submit = actions.querySelector('.ai-input-submit')!
  expect(submit.querySelector('.ai-model-picker')).not.toBeNull()
  expect(submit.querySelector('.ai-send')).not.toBeNull()
  expect(Array.from(actions.children)).toEqual([meta, submit])
})

it('uses the regular chat toolbar order and exposes project controls from the overflow menu', async () => {
  render(<AIProjectLinkChat linkId={link.link_id} initialLink={state.link} onToggleReading={() => {}} />)
  await screen.findByText('Question 1')
  const toolbar = document.querySelector<HTMLElement>('.ai-project-link-chat .ai-chat-toolbar')!
  expect(toolbar.classList.contains('ai-chat-toolbar-web')).toBe(true)
  const order = Array.from(toolbar.children).map(element => {
    const item = element as HTMLElement
    if (item.classList.contains('ai-quota')) return 'status'
    if (item.classList.contains('ai-chat-navigation-slot')) return 'navigator'
    if (item.classList.contains('ai-style-toggle')) return 'style'
    if (item.classList.contains('ai-reading-toggle')) return 'reading'
    if (item.classList.contains('ai-focus-toggle')) return 'focus'
    if (item.classList.contains('ai-workspace-tools')) return 'menu'
    return null
  }).filter(Boolean)
  expect(order).toEqual(['status', 'navigator', 'style', 'reading', 'focus', 'menu'])
  expect(toolbar.querySelector('.ai-project-controls-toggle')?.closest('.ai-workspace-tools')).not.toBeNull()
  openProjectControls()
  expect(document.querySelector('#project-link-controls')).not.toBeNull()
  expect(document.querySelector('#project-link-controls')?.textContent).toContain('Main workspace')
})

it('parses split UTF-8, CRLF, multiline SSE data and comments with admin auth; aborts on logout', async () => {
  const snapshot = vi.fn(), onEvent = vi.fn(), controller = new AbortController()
  const task = subscribeProjectLinkEvents(link.link_id, { snapshot, event: onEvent }, controller.signal)
  await waitFor(() => expect(streams).toHaveLength(1))
  const values: ProjectEvent[] = [
    event('stream_delta', { request_id: 'req_test_0000000001', delta: '你好 // comment' }),
    event('tool_event', { tool_name: 'read_source', tool_summary: './domain/service' }),
    event('approval_request', { approval_id: approval().approval_id, expires_at: approval().expires_at }),
    event('approval_resolved', { approval_id: approval().approval_id, decision: 'deny' }),
    event('writer_state', { writer_state: 'running' }),
    event('handoff_stage', { handoff_id: 'ho_test_0000000001', stage: 'waiting_sol' }),
  ]
  const text = ': ping\r\n\r\nevent: unknown\ndata: not-json\n\n' + values.map(value => 'event: ' + value.type + '\r\ndata: ' + JSON.stringify(value, null, 2).split('\n').join('\r\ndata: ') + '\r\n\r\n').join('')
  const bytes = new TextEncoder().encode(text)
  for (let offset = 0; offset < bytes.length; offset += 7) streams[0]!.controller.enqueue(bytes.slice(offset, offset + 7))
  await waitFor(() => expect(onEvent).toHaveBeenCalledTimes(values.length))
  expect(snapshot).toHaveBeenCalledOnce(); expect(onEvent.mock.calls.map(call => call[0])).toEqual(values)
  clearSession('admin'); await task
  expect(streams[0]!.signal.aborted).toBe(true); expect(streams[0]!.cancelled).toBe(true)
})

it('renders sequence order, Markdown streamed replies, collapsible controls, and tool activity inline', async () => {
  await openChat()
  expect(screen.queryByRole('button', { name: '关闭互通' })).toBeNull()
  const messages = screen.getByLabelText('聊天记录')
  const order = Array.from(messages.querySelectorAll('.ai-message-user')).map(node => node.textContent)
  expect(order).toEqual([expect.stringContaining('Question 1'), expect.stringContaining('Question 2')])
  expect(messages.textContent).toContain('手机'); expect(messages.textContent).toContain('电脑终端'); expect(messages.textContent).toContain('旧版本迟到归档')
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: '**first** ' })
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: 'second' })
  expect(messages.querySelector('.ai-answer strong')?.textContent).toBe('first')
  expect(messages.textContent).toContain('second')
  await emit('tool_event', { tool_name: 'read_source', tool_summary: './domain/service' })
  expect(screen.getByText('./domain/service')).toBeTruthy()
})

it('follows streamed project replies, pauses for manual reading, and resumes at the bottom or on a new send', async () => {
  await openChat()
  const { pane, grow } = scrollingPane()
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: 'First part' })
  expect(pane.scrollTop).toBe(600)
  grow(1200)
  // 正文增长引发的滚动事件不能取消自动跟随。
  fireEvent.scroll(pane)
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: ' second part' })
  expect(pane.scrollTop).toBe(800)
  fireEvent.wheel(pane, { deltaY: -180 }); pane.scrollTop = 620; fireEvent.scroll(pane)
  grow(1400)
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: ' third part' })
  expect(pane.scrollTop).toBe(620)
  fireEvent.wheel(pane, { deltaY: 380 }); pane.scrollTop = 1000; fireEvent.scroll(pane)
  grow(1600)
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: ' fourth part' })
  expect(pane.scrollTop).toBe(1200)
  fireEvent.wheel(pane, { deltaY: -180 }); pane.scrollTop = 1020; fireEvent.scroll(pane)
  grow(1800)
  fireEvent.change(screen.getByLabelText('向项目发送输入'), { target: { value: 'New question' } })
  fireEvent.click(screen.getByRole('button', { name: '发送项目输入' }))
  await screen.findByText('New question')
  await waitFor(() => expect(pane.scrollTop).toBe(1400))
})

it('keeps following a same-length final answer and asynchronously resized project content without moving manual readers', async () => {
  const observers = contentResizeObservers()
  await openChat()
  const { pane, grow } = scrollingPane()
  const observer = observers.find(item => item.targets[0] === pane.querySelector('.ai-message-content'))!
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: '**Stream**' })
  expect(pane.scrollTop).toBe(600)
  state.inputs = state.inputs.map(item => item.sequence === 1 ? { ...item, status: 'completed', answer: '**Final!**' } : item)
  grow(1200)
  await emit('writer_state', { writer_state: 'idle' })
  await screen.findByText('Final!')
  expect(pane.scrollTop).toBe(800)
  // 工具展开、审批或附件完成排版时，文字长度可以完全不变。
  grow(1500)
  await act(async () => { observer.resize(); await new Promise(resolve => window.requestAnimationFrame(resolve)) })
  expect(pane.scrollTop).toBe(1100)
  fireEvent.wheel(pane, { deltaY: -200 }); pane.scrollTop = 900; fireEvent.scroll(pane)
  grow(1700)
  await act(async () => { observer.resize(); await new Promise(resolve => window.requestAnimationFrame(resolve)) })
  expect(pane.scrollTop).toBe(900)
})

it('disconnects project layout observation and cancels pending follow frames on unmount', async () => {
  const observers = contentResizeObservers()
  await openChat()
  const { pane } = scrollingPane()
  const observer = observers.find(item => item.targets[0] === pane.querySelector('.ai-message-content'))!
  const requestFrame = vi.spyOn(window, 'requestAnimationFrame'), cancelFrame = vi.spyOn(window, 'cancelAnimationFrame')
  observer.resize(); observer.resize()
  expect(requestFrame).toHaveBeenCalledOnce()
  const frame = requestFrame.mock.results[0]!.value as number
  cleanup()
  expect(observer.disconnect).toHaveBeenCalledOnce()
  expect(cancelFrame).toHaveBeenCalledWith(frame)
  observer.resize()
  expect(requestFrame).toHaveBeenCalledOnce()
})

it('dispatches a CR-only final frame and reports EOF instead of silently staying connected', async () => {
  const onEvent = vi.fn(), controller = new AbortController()
  const task = subscribeProjectLinkEvents(link.link_id, { snapshot: vi.fn(), event: onEvent }, controller.signal)
  const ended = expect(task).rejects.toThrow('实时连接已中断')
  await waitFor(() => expect(streams).toHaveLength(1))
  const value = event('stream_delta', { request_id: 'req_test_0000000001', delta: 'final' })
  streams[0]!.controller.enqueue(new TextEncoder().encode('event: stream_delta\rdata: ' + JSON.stringify(value) + '\r\r'))
  streams[0]!.controller.close()
  await ended
  expect(onEvent).toHaveBeenCalledWith(value)
})

it.each(['allow', 'deny'] as const)('submits remote %s inline and immediately updates resolved state', async decision => {
  pendingApprovals = [approval()]
  await openChat()
  const button = screen.getByRole('button', { name: decision === 'allow' ? '允许（Allow）' : '拒绝（Deny）' })
  await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false))
  fireEvent.click(button)
  await screen.findByText(decision === 'allow' ? '已允许' : '已拒绝')
  expect(requests[0]!.body).toEqual({ link_id: link.link_id, approval_id: approval().approval_id, decision })
  expect((button as HTMLButtonElement).disabled).toBe(true)
})

it('receives approvals, disables expired and old-epoch allows, and applies resolved events', async () => {
  await openChat()
  await emit('approval_request', { ...approval('apr_expired_000001'), expires_at: new Date(Date.now() - 1).toISOString() })
  expect((screen.getByRole('button', { name: '允许（Allow）' }) as HTMLButtonElement).disabled).toBe(true)
  expect(screen.getByText('已过期，默认拒绝')).toBeTruthy()
  await emit('approval_resolved', { approval_id: 'apr_expired_000001', decision: 'deny' })
  expect(screen.getByText('已拒绝')).toBeTruthy()
  await emit('approval_request', { ...approval('apr_pending_000001') })
  await emit('writer_state', { switch_epoch: 2, writer_state: 'stopping' })
  expect(screen.getAllByRole('button', { name: '允许（Allow）' }).every(button => (button as HTMLButtonElement).disabled)).toBe(true)
  expect(requests).toHaveLength(0)
})

it('counts down to fail-closed expiry and pauses approval on stream interruption', async () => {
  pendingApprovals = [{ ...approval(), expires_at: new Date(Date.now() + 60000).toISOString() }]
  await openChat()
  const button = screen.getByRole('button', { name: '允许（Allow）' }) as HTMLButtonElement
  await waitFor(() => expect(button.disabled).toBe(false))
  vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 120000)
  await waitFor(() => expect(button.disabled).toBe(true), { timeout: 2000 })
  await act(async () => streams[0]!.controller.close())
  await screen.findByText('实时连接不可用，审批已暂停。')
  expect(requests).toHaveLength(0)
})

it('blocks uncertain input until reviewed, without replay; then sends a new stable request', async () => {
  state.inputs[0]!.status = 'uncertain'
  await openChat()
  const input = screen.getByLabelText('向项目发送输入') as HTMLTextAreaElement
  expect(input.disabled).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: '已核对（不重放）' }))
  await waitFor(() => expect(input.disabled).toBe(false))
  expect(requests).toHaveLength(1); expect(requests[0]!.path).toContain('/review')
  fireEvent.change(input, { target: { value: 'new question' } })
  fireEvent.click(screen.getByRole('button', { name: '发送项目输入' }))
  await waitFor(() => expect(requests).toHaveLength(2))
  expect(requests[1]!.body.request_id).toMatch(/^[a-zA-Z0-9_-]{16,64}$/)
  expect(requests[1]!.body.content).toBe('new question')
})

it('keeps the original request ID and content after a lost send response', async () => {
  const original = fetch
  let sends = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith('/send') && sends++ === 0) { requests.push({ path: url, body: JSON.parse(options.body as string) }); throw new TypeError('response lost') }
    return original(url, options)
  }))
  await openChat()
  fireEvent.change(screen.getByLabelText('向项目发送输入'), { target: { value: 'keep this input' } })
  fireEvent.click(screen.getByRole('button', { name: '发送项目输入' }))
  await screen.findByRole('button', { name: '重试原输入' })
  fireEvent.click(screen.getByRole('button', { name: '重试原输入' }))
  await waitFor(() => expect(requests).toHaveLength(2))
  expect(requests[1]!.body).toEqual(requests[0]!.body)
})

it('shows handoff stages and the latest logical ledger summary inside collapsible session controls', async () => {
  await openChat()
  openProjectControls()
  expect(screen.getByText(/1234abcd/)).toBeTruthy(); expect(screen.getByText(/line:88/)).toBeTruthy()
  expect(screen.getByText('Keep original history')).toBeTruthy(); expect(screen.getByText('go test ./...')).toBeTruthy()
  fireEvent.change(screen.getByLabelText('目标 Sol 会话（可选）'), { target: { value: 'sess_sol_00000001' } })
  fireEvent.click(screen.getByRole('button', { name: '转由 Sol 接力' }))
  await screen.findByText('awaiting_stop_ack')
  expect(requests[0]!.body).toMatchObject({ trigger_reason: 'user_manual', target_sol_session_id: 'sess_sol_00000001' })
  await emit('handoff_stage', { handoff_id: 'ho_test_0000000001', stage: 'waiting_sol' })
  await screen.findByText('waiting_sol')
  await emit('handoff_stage', { handoff_id: 'ho_test_0000000001', stage: 'activated', switch_epoch: 2, to_session_id: 'sess_sol_00000001' })
  expect(screen.getByText(/activated/)).toBeTruthy()
})

it('disables linking explicitly from session controls, retaining history and preventing send', async () => {
  await openChat()
  openProjectControls()
  fireEvent.click(screen.getByRole('button', { name: '关闭互通' }))
  await screen.findByText('互通已关闭，历史保留，不能发送新输入。')
  expect(screen.getByText('Question 1')).toBeTruthy()
  expect((screen.getByLabelText('向项目发送输入') as HTMLTextAreaElement).disabled).toBe(true)
  expect(requests[0]!.path).toContain('/disable')
})

it('allows deleting a closed project link from web/mobile after confirmation', async () => {
  state.link.enabled = false
  state.link.online = false
  const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true)
  const onDeleted = vi.fn()
  render(<AIProjectLinkChat linkId={link.link_id} initialLink={state.link} onDeleted={onDeleted} />)
  fireEvent.click(document.querySelector<HTMLElement>('.ai-project-link-chat .ai-workspace-tools summary')!)
  const buttons = await screen.findAllByRole('button', { name: '删除此记录' })
  fireEvent.click(buttons[0]!)
  await waitFor(() => expect(onDeleted).toHaveBeenCalledWith(link.link_id))
  expect(confirmSpy).toHaveBeenCalledOnce()
  expect(requests[0]!.path).toContain('/delete')
  expect(requests[0]!.body).toEqual({ link_id: link.link_id })
})

it('integrates project links into AIView history list for owner and hides them for normal admins', async () => {
  const original = fetch
  const overview = {
    model: 'yia-blog', models: [{ id: 'default', name: 'yia-blog', model: 'default' }],
    used: 0, daily_limit: 50, private_knowledge_enabled: true, knowledge_documents: 3, conversations: [],
  }
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/admin/ai/overview')) return reply(overview)
    if (url.includes('/admin/ai/imports')) return reply([])
    if (url.includes('/admin/ai/bridge')) return reply({ device_id: '', online: false, thread_ids: [], jobs: [], files_enabled: false })
    return original(url, options)
  }))
  const { unmount } = render(<MemoryRouter><AIView /></MemoryRouter>)
  const linkButtons = await screen.findAllByRole('button', { name: /Main workspace/ })
  expect(document.querySelector('.ai-sidebar')?.textContent).not.toContain('模拟面试')
  fireEvent.click(linkButtons[0]!)
  await screen.findByText('Question 1')
  expect(screen.queryByRole('button', { name: '项目双端互通' })).toBeNull()
  unmount()

  saveSession('admin', { token: 'normal', expire: '', data: { id: 2, role: 1, status: 1, avatar: '' } })
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/admin/ai/overview')) return reply({ ...overview, private_knowledge_enabled: false })
    if (url.includes('/admin/ai/link/')) throw new Error('normal admin must not query project link')
    return reply([])
  }))
  render(<MemoryRouter><AIView /></MemoryRouter>)
  await screen.findByText('今天想聊什么？')
  expect(screen.queryByRole('button', { name: /Main workspace/ })).toBeNull()
})

it('aborts and cancels the reader when the component unmounts', async () => {
  await openChat(); cleanup()
  await waitFor(() => expect(streams[0]!.cancelled).toBe(true))
  expect(streams[0]!.signal.aborted).toBe(true)
})

it('shows offline cloud continuation button when computer is offline and invokes callback', async () => {
  state.link.online = false
  const onCloud = vi.fn()
  render(<AIProjectLinkChat linkId={link.link_id} initialLink={state.link} onContinueCloud={onCloud} />)
  const btn = await screen.findByRole('button', { name: '云端继续刷题' })
  fireEvent.click(btn)
  expect(onCloud).toHaveBeenCalledOnce()
})

it('suppresses trivial ok receipt on completed replies while keeping real error messages', async () => {
  state.inputs = [
    { ...state.inputs[1]!, sequence: 1, status: 'completed', answer: 'Real answer text', message: 'ok' },
    { ...state.inputs[0]!, sequence: 2, status: 'failed', answer: '', message: 'execution timed out' },
  ]
  await openChat()
  expect(screen.getByText('Real answer text')).toBeTruthy()
  expect(screen.queryByText(/^ok$/i)).toBeNull()
  expect(screen.getByText('execution timed out')).toBeTruthy()
})

it('uses admin identity for every HTTP route and supports caller-provided abort', async () => {
  const controller = new AbortController(), command = createProjectInput(link.link_id, 'question')
  await aiProjectLinkApi.list(controller.signal)
  await aiProjectLinkApi.detail(link.link_id, controller.signal)
  await aiProjectLinkApi.send(command, controller.signal)
  await aiProjectLinkApi.review(link.link_id, state.inputs[0]!.request_id, controller.signal)
  await aiProjectLinkApi.handoff(link.link_id, 'user_manual', undefined, controller.signal)
  await aiProjectLinkApi.approval(link.link_id, approval().approval_id, 'deny', controller.signal)
  await aiProjectLinkApi.disable(link.link_id, controller.signal)
  expect(requests).toHaveLength(5)
  controller.abort()
  await expect(aiProjectLinkApi.list(controller.signal)).rejects.toThrow()
})
