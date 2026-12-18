import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIProjectLinkPanel from '../src/components/AIProjectLinkPanel'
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
async function open() {
  render(<AIProjectLinkPanel privateEnabled />)
  fireEvent.click(screen.getByRole('button', { name: '项目双端互通' }))
  await screen.findByRole('button', { name: '关闭互通' })
  await waitFor(() => expect(streams).toHaveLength(1))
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
    if (url.endsWith('/approval')) return reply({ ...approval(body.approval_id), decision: body.decision, status: 'resolved' })
    if (url.endsWith('/send')) return reply({ ...state.inputs[0], ...body, status: 'queued', sequence: 3, source: 'mobile' })
    if (url.endsWith('/handoff/sol')) return reply({ handoff_id: 'ho_test_0000000001', link_id: link.link_id, from_epoch: 1, to_epoch: 2, from_engine: 'cc', from_session_id: link.native_session_id, to_engine: 'sol', stage: 'awaiting_stop_ack', trigger_reason: body.trigger_reason, created_at: new Date().toISOString(), updated_at: new Date().toISOString() })
    throw new Error('unexpected request: ' + url)
  }))
})
afterEach(() => { cleanup(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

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

it('renders sequence order, source labels, streamed text and tool cards; closes and restores focus', async () => {
  await open()
  const timeline = screen.getByRole('list')
  expect(within(timeline).getAllByRole('listitem').map(item => item.textContent)).toEqual([expect.stringContaining('Question 1'), expect.stringContaining('Question 2')])
  expect(timeline.textContent).toContain('手机'); expect(timeline.textContent).toContain('电脑终端'); expect(timeline.textContent).toContain('旧版本迟到归档')
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: 'first ' })
  await emit('stream_delta', { request_id: 'req_test_0000000001', delta: 'second' })
  expect(screen.getByText('first second')).toBeTruthy()
  await emit('tool_event', { tool_name: 'read_source', tool_summary: './domain/service' })
  expect(screen.getByText('./domain/service')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: '关闭项目互通' }))
  await waitFor(() => expect(streams[0]!.signal.aborted).toBe(true))
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '项目双端互通' }))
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

it.each(['allow', 'deny'] as const)('submits remote %s and immediately updates resolved state', async decision => {
  pendingApprovals = [approval()]
  await open()
  const button = screen.getByRole('button', { name: decision === 'allow' ? '允许（Allow）' : '拒绝（Deny）' })
  await waitFor(() => expect((button as HTMLButtonElement).disabled).toBe(false))
  fireEvent.click(button)
  await screen.findByText(decision === 'allow' ? '已允许' : '已拒绝')
  expect(requests[0]!.body).toEqual({ link_id: link.link_id, approval_id: approval().approval_id, decision })
  expect((button as HTMLButtonElement).disabled).toBe(true)
})

it('receives approvals, disables expired and old-epoch allows, and applies resolved events', async () => {
  await open()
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
  await open()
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
  await open()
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
  await open()
  fireEvent.change(screen.getByLabelText('向项目发送输入'), { target: { value: 'keep this input' } })
  fireEvent.click(screen.getByRole('button', { name: '发送项目输入' }))
  await screen.findByRole('button', { name: '重试原输入' })
  fireEvent.click(screen.getByRole('button', { name: '重试原输入' }))
  await waitFor(() => expect(requests).toHaveLength(2))
  expect(requests[1]!.body).toEqual(requests[0]!.body)
})

it('shows handoff stages and the latest logical ledger summary', async () => {
  await open()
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

it('disables linking explicitly, retaining history and preventing send', async () => {
  await open()
  fireEvent.click(screen.getByRole('button', { name: '关闭互通' }))
  await screen.findByText('互通已关闭，历史保留，不能发送新输入。')
  expect(screen.getByText('Question 1')).toBeTruthy()
  expect((screen.getByLabelText('向项目发送输入') as HTMLTextAreaElement).disabled).toBe(true)
  expect(requests[0]!.path).toContain('/disable')
})

it('does not expose the entry to normal admins or accounts without private knowledge', () => {
  saveSession('admin', { token: 'normal', expire: '', data: { id: 2, role: 1, status: 1, avatar: '' } })
  const view = render(<AIProjectLinkPanel privateEnabled />)
  expect(screen.queryByRole('button', { name: '项目双端互通' })).toBeNull()
  expect(fetch).not.toHaveBeenCalled()
  act(() => saveSession('admin', { token: 'owner', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } }))
  view.rerender(<AIProjectLinkPanel privateEnabled={false} />)
  expect(screen.queryByRole('button', { name: '项目双端互通' })).toBeNull()
})

it('aborts and cancels the reader when the component unmounts', async () => {
  await open(); cleanup()
  await waitFor(() => expect(streams[0]!.cancelled).toBe(true))
  expect(streams[0]!.signal.aborted).toBe(true)
})

it('cancels the old binding on switch and supports Escape with focus restoration', async () => {
  const second = { ...link, link_id: 'lnk_test_0000000002', workspace_label: 'Second workspace' }
  const original = fetch
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith('/list')) return reply({ links: [link, second] })
    if (url.includes('/detail?link_id=' + second.link_id)) return reply({ ...detail(), link: second, inputs: [] })
    return original(url, options)
  }))
  await open()
  fireEvent.click(within(screen.getByRole('navigation', { name: '项目绑定' })).getByRole('button', { name: /Second workspace/ }))
  await waitFor(() => expect(streams).toHaveLength(2))
  expect(streams[0]!.signal.aborted).toBe(true)
  expect(streams[1]!.id).toBe(second.link_id)
  fireEvent(screen.getByRole('dialog'), new Event('cancel', { cancelable: true }))
  await waitFor(() => expect(streams[1]!.signal.aborted).toBe(true))
  expect(document.activeElement).toBe(screen.getByRole('button', { name: '项目双端互通' }))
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
