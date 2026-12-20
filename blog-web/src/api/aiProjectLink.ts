import { ApiError, request } from './http'
import { clearSession, sessions, subscribeSessions } from '../stores/session'

export type ProjectEngine = 'sol' | 'cc' | 'neon'
export type WriterState = 'idle' | 'running' | 'stopping' | 'uncertain' | 'offline'
export type HandoffStage = 'awaiting_stop_ack' | 'waiting_sol' | 'activated' | 'aborted'
export type TriggerReason = 'engine_unavailable' | 'explicit_failure' | 'user_manual' | 'uncertain_resolved'
export interface ProjectLink {
  link_id: string; project_id: string; workspace_id: string; workspace_label: string
  engine: ProjectEngine; native_session_id: string; instance_id: string; device_id: string
  enabled: boolean; online: boolean; switch_epoch: number; last_accepted_sequence: number
  writer_state: WriterState; allow_sol_fallback: boolean
  capabilities: { protocol: 'app_server' | 'stream_json' | 'acp'; supports_resume: boolean; supports_interrupt: boolean; supports_attachments: boolean; supports_remote_approval: boolean }
  history_anchor?: string; last_ledger_seq: number; created_at: string; updated_at: string; last_heartbeat_at: string; disabled_at?: string
}
export interface ProjectInput {
  request_id: string; link_id: string; switch_epoch: number; sequence: number; source: 'mobile' | 'terminal'
  engine: ProjectEngine; native_session_id: string; turn_id?: string; content: string; attachment_ids?: string[]
  status: 'queued' | 'claimed' | 'running' | 'completed' | 'failed' | 'uncertain' | 'cancelled' | 'stale_archived'
  answer?: string; message?: string; reviewed_at?: string; created_at: string; updated_at: string
}
export interface ProjectHandoff {
  handoff_id: string; link_id: string; from_epoch: number; to_epoch: number; from_engine: ProjectEngine
  from_session_id: string; to_engine: ProjectEngine; to_session_id?: string; trigger_reason: TriggerReason
  stage: HandoffStage; stop_confirmed_at?: string; stop_confirmed_by_instance_id?: string
  ledger_id?: string; ledger_digest?: string; uncertain_input_id?: string; created_at: string; updated_at: string
}
export interface SessionLedger {
  ledger_id: string; link_id: string; engine: ProjectEngine; native_session_id: string; switch_epoch: number
  ledger_seq: number; captured_at: string; git_head?: string; git_branch?: string; git_status_summary?: string; git_diff_stat?: string
  verified_commands?: { command: string; exit_code: number; summary: string; executed_at: string }[]
  user_decisions?: string[]; unfinished_items?: string[]; uncertain_items?: string[]; transcript_anchor?: string; content_sha256: string
}
export interface ProjectDetail { link: ProjectLink; inputs: ProjectInput[]; handoffs: ProjectHandoff[]; latest_ledger?: SessionLedger }
export interface ProjectApproval {
  approval_id: string; request_id: string; link_id: string; switch_epoch: number; tool_name: string; tool_summary: string
  status: 'pending' | 'resolved' | 'expired'; decision?: 'allow' | 'deny'; reason?: string; created_at: string; expires_at: string; resolved_at?: string
}
export interface ProjectSnapshot { link: ProjectLink; pending_approvals: ProjectApproval[] }
export type ProjectEventType = 'stream_delta' | 'tool_event' | 'approval_request' | 'approval_resolved' | 'writer_state' | 'handoff_stage' | 'input_queued'
export interface ProjectEvent {
  type: ProjectEventType; link_id: string; switch_epoch: number; ts: string; request_id?: string; approval_id?: string
  delta?: string; tool_name?: string; tool_summary?: string; writer_state?: WriterState; stage?: HandoffStage
  handoff_id?: string; to_session_id?: string; decision?: 'allow' | 'deny'; reason?: string; expires_at?: string
}
// 调用者保留此命令直到收到成功回执；网络失败重试复用同一编号与正文。
export function createProjectInput(link_id: string, content: string) {
  return { link_id, content, request_id: 'req_' + crypto.randomUUID().replaceAll('-', '') }
}
export const aiProjectLinkApi = {
  list: (signal?: AbortSignal) => request<{ links: ProjectLink[] }>('/admin/ai/link/list', { identity: 'admin', signal }),
  detail: (link_id: string, signal?: AbortSignal) => request<ProjectDetail>('/admin/ai/link/detail', { identity: 'admin', query: { link_id }, signal }),
  disable: (link_id: string, signal?: AbortSignal) => request<ProjectLink>('/admin/ai/link/disable', { identity: 'admin', method: 'POST', body: { link_id }, signal }),
  delete: (link_id: string, signal?: AbortSignal) => request<{ deleted: boolean }>('/admin/ai/link/delete', { identity: 'admin', method: 'POST', body: { link_id }, signal }),
  send: (command: ReturnType<typeof createProjectInput>, signal?: AbortSignal) => request<ProjectInput>('/admin/ai/link/send', { identity: 'admin', method: 'POST', body: command, signal }),
  review: (link_id: string, request_id: string, signal?: AbortSignal) => request<ProjectInput>('/admin/ai/link/review', { identity: 'admin', method: 'POST', body: { link_id, request_id }, signal }),
  handoff: (link_id: string, trigger_reason: TriggerReason, target_sol_session_id?: string, signal?: AbortSignal) => request<ProjectHandoff>('/admin/ai/link/handoff/sol', { identity: 'admin', method: 'POST', body: { link_id, trigger_reason, target_sol_session_id: target_sol_session_id || undefined }, signal }),
  approval: (link_id: string, approval_id: string, decision: 'allow' | 'deny', signal?: AbortSignal) => request<ProjectApproval>('/admin/ai/link/approval', { identity: 'admin', method: 'POST', body: { link_id, approval_id, decision }, signal }),
}
export interface ProjectEventHandlers {
  snapshot: (snapshot: ProjectSnapshot) => void
  event: (event: ProjectEvent) => void
}
const eventTypes = new Set(['stream_delta', 'tool_event', 'approval_request', 'approval_resolved', 'writer_state', 'handoff_stage', 'input_queued'])
const base = (import.meta.env.VITE_API_BASE_URL || '/api/blog/v1').replace(/\/$/, '')

// fetch 可携带管理员独立鉴权头；连接不自动重放输入或重试审批。
export async function subscribeProjectLinkEvents(linkId: string, handlers: ProjectEventHandlers, signal: AbortSignal): Promise<void> {
  const token = sessions.admin?.token
  if (!token) throw new ApiError(11009, '请先登录。')
  const controller = new AbortController()
  let reader: ReadableStreamDefaultReader<Uint8Array> | undefined
  const abort = () => { controller.abort(); void reader?.cancel().catch(() => {}) }
  signal.addEventListener('abort', abort, { once: true })
  const unsubscribe = subscribeSessions(() => { if (sessions.admin?.token !== token) abort() })
  if (signal.aborted) abort()
  try {
    const response = await fetch(base + '/admin/ai/link/events?link_id=' + encodeURIComponent(linkId), {
      headers: { Accept: 'text/event-stream', 'Admin-Authorization': 'Bearer ' + token }, credentials: 'omit', signal: controller.signal,
    })
    if (!response.ok || !response.headers.get('Content-Type')?.startsWith('text/event-stream')) {
      let code = response.status
      if (response.ok) { const body = await response.json() as { code?: number }; code = body.code || 500 }
      const error = new ApiError(code, '实时连接不可用，请重新连接。')
      if (error.authExpired) clearSession('admin', token)
      throw error
    }
    if (!response.body) throw new Error('实时连接不可用，请重新连接。')
    reader = response.body.getReader()
    const decoder = new TextDecoder('utf-8', { fatal: true })
    let buffer = '', frameType = '', data: string[] = [], frameSize = 0
    const line = (value: string) => {
      if (!value) {
        if (data.length && !controller.signal.aborted && (frameType === 'snapshot' || eventTypes.has(frameType))) {
          const payload: unknown = JSON.parse(data.join('\n'))
          if (frameType === 'snapshot') {
            const snapshot = payload as ProjectSnapshot
            if (snapshot?.link?.link_id !== linkId || !Array.isArray(snapshot.pending_approvals)) throw new Error('实时事件格式不正确。')
            handlers.snapshot(snapshot)
          } else if (eventTypes.has(frameType)) {
            const event = payload as ProjectEvent
            if (event?.link_id !== linkId || event.type !== frameType || !Number.isSafeInteger(event.switch_epoch)) throw new Error('实时事件格式不正确。')
            handlers.event(event)
          }
        }
        frameType = ''; data = []; frameSize = 0; return
      }
      if (value.startsWith(':')) return
      frameSize += value.length
      if (frameSize > 262144) throw new Error('实时事件过大。')
      const colon = value.indexOf(':')
      const field = colon < 0 ? value : value.slice(0, colon)
      const body = colon < 0 ? '' : value.slice(colon + 1).replace(/^ /, '')
      if (field === 'event') frameType = body
      if (field === 'data') data.push(body)
    }
    while (!controller.signal.aborted) {
      const chunk = await reader.read()
      if (chunk.done) {
        buffer += decoder.decode()
        if (buffer.endsWith('\r')) line(buffer.slice(0, -1))
        break
      }
      buffer += decoder.decode(chunk.value, { stream: true })
      // CR/LF 可跨网络分片；保留末尾 CR 直到下个分片到达。
      let end: number
      while ((end = buffer.search(/[\r\n]/)) >= 0) {
        if (buffer[end] === '\r' && end === buffer.length - 1) break
        const width = buffer[end] === '\r' && buffer[end + 1] === '\n' ? 2 : 1
        line(buffer.slice(0, end)); buffer = buffer.slice(end + width)
      }
      if (buffer.length > 262144) throw new Error('实时事件过大。')
    }
    if (!controller.signal.aborted) throw new Error('实时连接已中断，请重新连接。')
  } catch (error) {
    if (!controller.signal.aborted) throw error
  } finally {
    abort(); reader?.releaseLock(); unsubscribe(); signal.removeEventListener('abort', abort)
  }
}
