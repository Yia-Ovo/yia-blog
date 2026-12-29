import { ApiError, request } from './http'
import { clearSession, sessions, subscribeSessions } from '../stores/session'

export interface AISource { path: string; line: number; updated_at: string; excerpt: string }
export interface AIAttachment { name: string; media_type: 'image/jpeg' | 'image/png' | 'text/plain'; data: string }
export interface AIMessage { id: string; role: 'user' | 'assistant'; content: string; status: 'pending' | 'completed' | 'failed'; create_at: string; sources: AISource[]; model_key?: AIModelKey; attachments?: AIAttachment[]; client_request_id?: string; bridge_attachments?: AIBridgeAttachment[]; shared_source?: 'codex' | 'claude' | 'web' }
export type AIContextMode = 'general' | 'project'
export type AIKnownModelKey = 'default' | 'gemini' | 'cc' | 'sol'
// 注册模型使用稳定键；新增通道无需重新定义前端枚举。
export type AIModelKey = AIKnownModelKey | (string & Record<never, never>)
export interface AIModelOption { id: AIModelKey; name: string; model: string }
export interface AIConversation { study_id?: string; origin_link_project_id?: string; origin_link_id?: string; fork_snapshot_id?: string; fork_notes?: string; id: string; context_mode: AIContextMode; model_key?: AIModelKey; origin_import_id?: string; shared_record_id?: string; title: string; update_at: string; messages?: AIMessage[] }
export interface AICloudChatOpen { origin_link_id: string; study_id?: string; conversation_id?: string; model_key?: AIModelKey; context_mode?: AIContextMode }
export interface AICloudChatView { conversation: AIConversation; models: AIModelOption[] }
export interface AISharedView { revision: number; context: string; context_hash: string; total: number; next_before: number; messages: { id: string; source: 'codex' | 'claude' | 'web'; role: 'user' | 'assistant'; content: string; create_at: string }[] }
export interface AIImportedThread { id: string; title: string; updated_at: string; total_messages: number; next_before: number; messages?: AIMessage[] }
export interface AISyncImport { id: string; title: string; workspace: 'yia-blog' | 'yia-project'; updated_at: string; messages: Pick<AIMessage, 'id' | 'role' | 'content' | 'create_at'>[] }
export interface AIOverview { fork_snapshots?: boolean; model: string; models?: AIModelOption[]; memory: string; project_memory?: string; daily_limit: number; used: number; knowledge_documents: number; private_knowledge_enabled: boolean; web_search_enabled?: boolean; conversations: AIConversation[] }
export interface AICodeJob { id: string; prompt: string; context_mode: AIContextMode; status: string; summary: string; diff?: string; checks?: string; branch: string; url?: string; tests_passed: boolean; review_digest?: string; created_at: string; updated_at: string }
export interface AIWorkspace { enabled: boolean; daily_limit: number; jobs: AICodeJob[] }
export interface AIBridgeAttachment { id: string; name: string; media_type: string; size: number; sha256: string }
export type AIBridgePreviewVariant = 'thumb' | 'display' | 'original'
export interface AIBridgeJob { id: string; thread_id: string; content: string; status: 'queued' | 'claimed' | 'running' | 'completed' | 'failed' | 'uncertain' | 'cancelled'; executor?: 'desktop' | 'api'; answer?: string; turn_id?: string; message: string; created_at: string; updated_at: string; reviewed_at?: string; attachments?: AIBridgeAttachment[] }
export interface AIBridgeCancelResult { jobs: AIBridgeJob[]; cancelled_ids: string[]; not_cancelled: { id: string; status: string; reason: 'not_found' | 'not_queued' | 'claimed' | 'running' }[] }
export interface AIBridge { device_id: string; device_name: string; online: boolean; last_seen: string; thread_ids: string[]; jobs: AIBridgeJob[]; files_enabled?: boolean }
export interface AIBridgePair { code: string; expires_at: string }
export interface AIForkPlan { id: string; source_id: string; title: string; model_key: AIModelKey; digest: string; source_updated_at: string; created_at: string; total_messages: number; messages: AIMessage[] }

export interface AILearningRecord { id: string; conversation_id: string; question: string; answer: string; correction: string; score?: number; next_step: string; review_at?: string; updated_at?: string }

export const aiApi = {
  openCloudChat: (command: AICloudChatOpen, signal?: AbortSignal) => request<AICloudChatView>('/admin/ai/chat/open', { identity: 'admin', method: 'POST', body: command, signal, preferServerMessage: true }),
  selectChatModel: (conversation_id: string, model_key: AIModelKey, signal?: AbortSignal, origin_link_id?: string) => request<AIConversation>('/admin/ai/chat/model', { identity: 'admin', method: 'POST', body: { conversation_id, model_key, ...(origin_link_id ? { origin_link_id } : {}) }, signal, preferServerMessage: true }),
  prepareFork: (id: string, import_id: string, model_key: AIModelKey, signal?: AbortSignal) => request<AIForkPlan>('/admin/ai/fork', { identity: 'admin', method: 'POST', body: { id, import_id, model_key }, signal, preferServerMessage: true }),
  forkSource: (id: string, before = 0, signal?: AbortSignal) => request<AIImportedThread>('/admin/ai/fork/source', { identity: 'admin', query: { id, before }, signal }),
  shared: (before = 0, signal?: AbortSignal) => request<AISharedView>('/admin/ai/shared', { identity: 'admin', query: { before }, signal }),
  overview: (signal?: AbortSignal) => request<AIOverview>('/admin/ai/overview', { identity: 'admin', signal }),
  conversation: (id: string, signal?: AbortSignal) => request<AIConversation>('/admin/ai/conversation', { identity: 'admin', query: { id }, signal }),
  send: (conversation_id: string, request_id: string, content: string, signal?: AbortSignal, context_mode: AIContextMode = 'general', import_id?: string, attachments?: AIAttachment[], model_key: AIModelKey = 'default', shared_record_id?: string, fork?: { fork_snapshot_id: string; fork_notes: string }, web_search?: boolean, origin_link_id?: string, study_id?: string) => request<AIConversation>('/admin/ai/send', { identity: 'admin', method: 'POST', body: { conversation_id, request_id, content, context_mode, import_id, attachments, model_key: model_key === 'default' ? undefined : model_key, shared_record_id, ...fork, ...(web_search ? { web_search: true } : {}), ...(origin_link_id ? { origin_link_id } : {}), ...(study_id ? { study_id } : {}) }, signal, preferServerMessage: true }),
  imports: (signal?: AbortSignal) => request<AIImportedThread[]>('/admin/ai/imports', { identity: 'admin', signal }),
  imported: (id: string, before = 0, signal?: AbortSignal) => request<AIImportedThread>('/admin/ai/import', { identity: 'admin', query: { id, before }, signal }),
  syncImport: (thread: AISyncImport, signal?: AbortSignal) => request<null>('/admin/ai/import', { identity: 'admin', method: 'POST', body: thread, signal, preferServerMessage: true }),
  remove: (id: string, signal?: AbortSignal) => request<null>('/admin/ai/delete', { identity: 'admin', method: 'POST', body: { id }, signal }),
  messageAction: (conversation_id: string, message_id: string, action: 'stop' | 'withdraw', signal?: AbortSignal) => request<AIConversation>('/admin/ai/message/action', { identity: 'admin', method: 'POST', body: { conversation_id, message_id, action }, signal, preferServerMessage: true }),
  setMemory: (memory: string, context_mode: AIContextMode, signal?: AbortSignal) => request<null>('/admin/ai/memory', { identity: 'admin', method: 'POST', body: { memory, context_mode }, signal, preferServerMessage: true }),
  learning: (conversation_id?: string, signal?: AbortSignal) => request<{ records: AILearningRecord[] }>('/admin/ai/learning', { identity: 'admin', query: { conversation_id }, signal }),
  saveLearning: (record: AILearningRecord, signal?: AbortSignal) => request<AILearningRecord>('/admin/ai/learning', { identity: 'admin', method: 'POST', body: record, signal, preferServerMessage: true }),
  deleteLearning: (id: string, signal?: AbortSignal) => request<null>('/admin/ai/learning/delete', { identity: 'admin', method: 'POST', body: { id }, signal, preferServerMessage: true }),
  workspace: (signal?: AbortSignal) => request<AIWorkspace>('/admin/ai/workspace', { identity: 'admin', signal }),
  bridge: (signal?: AbortSignal) => request<AIBridge>('/admin/ai/bridge', { identity: 'admin', signal }),
  cancelBridge: (thread_id: string, job_ids: string[], signal?: AbortSignal) => request<AIBridgeCancelResult>('/admin/ai/bridge/cancel', { identity: 'admin', method: 'POST', body: { thread_id, job_ids }, signal, preferServerMessage: true }),
  pairBridge: () => request<AIBridgePair>('/admin/ai/bridge/pair', { identity: 'admin', method: 'POST', body: {} }),
  revokeBridge: () => request<null>('/admin/ai/bridge/revoke', { identity: 'admin', method: 'POST', body: {} }),
  reviewBridge: (id: string, signal?: AbortSignal) => request<AIBridgeJob>('/admin/ai/bridge/review', { identity: 'admin', method: 'POST', body: { id }, signal, preferServerMessage: true }),
  uploadBridgeAttachment: (id: string, thread_id: string, file: File, signal?: AbortSignal, uploadName = file.name) => {
    const body = new FormData()
    body.append('id', id); body.append('thread_id', thread_id); body.append('file', file, uploadName)
    return request<AIBridgeAttachment>('/admin/ai/bridge/attachment', { identity: 'admin', method: 'POST', body, signal, timeoutMs: 60000, preferServerMessage: true })
  },
  previewBridgeAttachment: (thread_id: string, attachment_id: string, original = false, signal?: AbortSignal, variant?: AIBridgePreviewVariant) => request<Blob>('/admin/ai/bridge/attachment/preview', { identity: 'admin', method: 'POST', body: variant ? { thread_id, attachment_id, original: variant === 'original', variant } : { thread_id, attachment_id, original }, responseType: 'image', timeoutMs: (variant ? variant === 'original' : original) ? 120000 : 30000, signal, preferServerMessage: true }),
  downloadBridgeAttachmentChunk: (thread_id: string, attachment_id: string, offset: number, limit: number, signal?: AbortSignal) => request<Blob>('/admin/ai/bridge/attachment/download', { identity: 'admin', method: 'POST', body: { thread_id, attachment_id, offset, limit }, responseType: 'binary', timeoutMs: 60000, signal, preferServerMessage: true }),
  sendBridge: (id: string, thread_id: string, content: string, signal?: AbortSignal, attachment_ids?: string[], web_search?: boolean) => request<AIBridgeJob>('/admin/ai/bridge/send', { identity: 'admin', method: 'POST', body: { id, thread_id, content, ...(attachment_ids?.length ? { attachment_ids } : {}), ...(web_search ? { web_search: true } : {}) }, signal, preferServerMessage: true }),
  createJob: (id: string, prompt: string, context_mode: AIContextMode) => request<AICodeJob>('/admin/ai/job', { identity: 'admin', method: 'POST', body: { id, prompt, context_mode }, preferServerMessage: true }),
  publishJob: (id: string, review_digest: string) => request<null>('/admin/ai/job/publish', { identity: 'admin', method: 'POST', body: { id, review_digest }, preferServerMessage: true }),
}

export interface AIStreamSnapshot {
  conversation_id: string
  request_id?: string
  model_key?: AIModelKey
  content?: string
  status?: string
  active: boolean
}

export interface AIStreamEvent {
  type: 'delta' | 'status' | 'done' | 'error'
  conversation_id: string
  request_id: string
  model_key?: AIModelKey
  delta?: string
  message?: string
  ts: string
}

export interface AIStreamHandlers {
  snapshot?: (snapshot: AIStreamSnapshot) => void
  event: (event: AIStreamEvent) => void
}

const aiStreamEventTypes = new Set(['delta', 'status', 'done', 'error'])
const aiApiBase = (import.meta.env.VITE_API_BASE_URL || '/api/blog/v1').replace(/\/$/, '')

// 使用 fetch + Admin-Authorization 订阅网页 AI 实时吐字流；切账号或组件卸载立即取消连接。
export async function subscribeConversationEvents(conversationId: string, handlers: AIStreamHandlers, signal: AbortSignal): Promise<void> {
  const token = sessions.admin?.token
  if (!token) throw new ApiError(11009, '请先登录。')
  const controller = new AbortController()
  let reader: ReadableStreamDefaultReader<Uint8Array> | undefined
  const abort = () => { controller.abort(); void reader?.cancel().catch(() => {}) }
  signal.addEventListener('abort', abort, { once: true })
  const unsubscribe = subscribeSessions(() => { if (sessions.admin?.token !== token) abort() })
  if (signal.aborted) abort()
  try {
    const response = await fetch(aiApiBase + '/admin/ai/events?id=' + encodeURIComponent(conversationId), {
      headers: { Accept: 'text/event-stream', 'Admin-Authorization': 'Bearer ' + token }, credentials: 'omit', signal: controller.signal,
    })
    if (!response.ok || !response.headers.get('Content-Type')?.startsWith('text/event-stream')) {
      let code = response.status
      if (response.ok) { const body = await response.json() as { code?: number }; code = body.code || 500 }
      const error = new ApiError(code, '实时连接不可用。')
      if (error.authExpired) clearSession('admin', token)
      throw error
    }
    if (!response.body) throw new Error('实时连接不可用。')
    reader = response.body.getReader()
    const decoder = new TextDecoder('utf-8', { fatal: true })
    let buffer = '', frameType = '', data: string[] = [], frameSize = 0
    const line = (value: string) => {
      if (!value) {
        if (data.length && !controller.signal.aborted && (frameType === 'snapshot' || aiStreamEventTypes.has(frameType))) {
          const payload: unknown = JSON.parse(data.join('\n'))
          if (frameType === 'snapshot') {
            const snap = payload as AIStreamSnapshot
            if (snap?.conversation_id === conversationId) handlers.snapshot?.(snap)
          } else if (aiStreamEventTypes.has(frameType)) {
            const event = payload as AIStreamEvent
            if (event?.conversation_id === conversationId && event.type === frameType) handlers.event(event)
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
      let end: number
      while ((end = buffer.search(/[\r\n]/)) >= 0) {
        if (buffer[end] === '\r' && end === buffer.length - 1) break
        const width = buffer[end] === '\r' && buffer[end + 1] === '\n' ? 2 : 1
        line(buffer.slice(0, end)); buffer = buffer.slice(end + width)
      }
      if (buffer.length > 262144) throw new Error('实时事件过大。')
    }
  } catch (error) {
    if (!controller.signal.aborted) throw error
  } finally {
    abort(); reader?.releaseLock(); unsubscribe(); signal.removeEventListener('abort', abort)
  }
}
