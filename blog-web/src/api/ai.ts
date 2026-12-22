import { request } from './http'

export interface AISource { path: string; line: number; updated_at: string; excerpt: string }
export interface AIAttachment { name: string; media_type: 'image/jpeg' | 'image/png' | 'text/plain'; data: string }
export interface AIMessage { id: string; role: 'user' | 'assistant'; content: string; status: 'pending' | 'completed' | 'failed'; create_at: string; sources: AISource[]; model_key?: AIModelKey; attachments?: AIAttachment[]; client_request_id?: string; bridge_attachments?: AIBridgeAttachment[]; shared_source?: 'codex' | 'claude' | 'web' }
export type AIContextMode = 'general' | 'project'
export type AIModelKey = 'default' | 'gemini' | 'cc'
export interface AIModelOption { id: AIModelKey; name: string; model: string }
export interface AIConversation { fork_snapshot_id?: string; fork_notes?: string; id: string; context_mode: AIContextMode; model_key?: AIModelKey; origin_import_id?: string; shared_record_id?: string; title: string; update_at: string; messages?: AIMessage[] }
export interface AISharedView { revision: number; context: string; context_hash: string; total: number; next_before: number; messages: { id: string; source: 'codex' | 'claude' | 'web'; role: 'user' | 'assistant'; content: string; create_at: string }[] }
export interface AIImportedThread { id: string; title: string; updated_at: string; total_messages: number; next_before: number; messages?: AIMessage[] }
export interface AISyncImport { id: string; title: string; workspace: 'yia-blog' | 'yia-project'; updated_at: string; messages: Pick<AIMessage, 'id' | 'role' | 'content' | 'create_at'>[] }
export interface AIOverview { fork_snapshots?: boolean; model: string; models?: AIModelOption[]; memory: string; project_memory?: string; daily_limit: number; used: number; knowledge_documents: number; private_knowledge_enabled: boolean; web_search_enabled?: boolean; conversations: AIConversation[] }
export interface AICodeJob { id: string; prompt: string; context_mode: AIContextMode; status: string; summary: string; diff?: string; checks?: string; branch: string; url?: string; tests_passed: boolean; review_digest?: string; created_at: string; updated_at: string }
export interface AIWorkspace { enabled: boolean; daily_limit: number; jobs: AICodeJob[] }
export interface AIBridgeAttachment { id: string; name: string; media_type: string; size: number; sha256: string }
export interface AIBridgeJob { id: string; thread_id: string; content: string; status: 'queued' | 'claimed' | 'running' | 'completed' | 'failed' | 'uncertain'; executor?: 'desktop' | 'api'; answer?: string; turn_id?: string; message: string; created_at: string; updated_at: string; reviewed_at?: string; attachments?: AIBridgeAttachment[] }
export interface AIBridge { device_id: string; device_name: string; online: boolean; last_seen: string; thread_ids: string[]; jobs: AIBridgeJob[]; files_enabled?: boolean }
export interface AIBridgePair { code: string; expires_at: string }
export interface AIForkPlan { id: string; source_id: string; title: string; model_key: AIModelKey; digest: string; source_updated_at: string; created_at: string; total_messages: number; messages: AIMessage[] }

export const aiApi = {
  prepareFork: (id: string, import_id: string, model_key: AIModelKey, signal?: AbortSignal) => request<AIForkPlan>('/admin/ai/fork', { identity: 'admin', method: 'POST', body: { id, import_id, model_key }, signal, preferServerMessage: true }),
  forkSource: (id: string, before = 0, signal?: AbortSignal) => request<AIImportedThread>('/admin/ai/fork/source', { identity: 'admin', query: { id, before }, signal }),
  shared: (before = 0, signal?: AbortSignal) => request<AISharedView>('/admin/ai/shared', { identity: 'admin', query: { before }, signal }),
  overview: (signal?: AbortSignal) => request<AIOverview>('/admin/ai/overview', { identity: 'admin', signal }),
  conversation: (id: string, signal?: AbortSignal) => request<AIConversation>('/admin/ai/conversation', { identity: 'admin', query: { id }, signal }),
  send: (conversation_id: string, request_id: string, content: string, signal?: AbortSignal, context_mode: AIContextMode = 'general', import_id?: string, attachments?: AIAttachment[], model_key: AIModelKey = 'default', shared_record_id?: string, fork?: { fork_snapshot_id: string; fork_notes: string }, web_search?: boolean) => request<AIConversation>('/admin/ai/send', { identity: 'admin', method: 'POST', body: { conversation_id, request_id, content, context_mode, import_id, attachments, model_key: model_key === 'default' ? undefined : model_key, shared_record_id, ...fork, ...(web_search ? { web_search: true } : {}) }, signal, preferServerMessage: true }),
  imports: (signal?: AbortSignal) => request<AIImportedThread[]>('/admin/ai/imports', { identity: 'admin', signal }),
  imported: (id: string, before = 0, signal?: AbortSignal) => request<AIImportedThread>('/admin/ai/import', { identity: 'admin', query: { id, before }, signal }),
  syncImport: (thread: AISyncImport, signal?: AbortSignal) => request<null>('/admin/ai/import', { identity: 'admin', method: 'POST', body: thread, signal, preferServerMessage: true }),
  remove: (id: string) => request<null>('/admin/ai/delete', { identity: 'admin', method: 'POST', body: { id } }),
  workspace: (signal?: AbortSignal) => request<AIWorkspace>('/admin/ai/workspace', { identity: 'admin', signal }),
  bridge: (signal?: AbortSignal) => request<AIBridge>('/admin/ai/bridge', { identity: 'admin', signal }),
  pairBridge: () => request<AIBridgePair>('/admin/ai/bridge/pair', { identity: 'admin', method: 'POST', body: {} }),
  revokeBridge: () => request<null>('/admin/ai/bridge/revoke', { identity: 'admin', method: 'POST', body: {} }),
  reviewBridge: (id: string, signal?: AbortSignal) => request<AIBridgeJob>('/admin/ai/bridge/review', { identity: 'admin', method: 'POST', body: { id }, signal, preferServerMessage: true }),
  uploadBridgeAttachment: (id: string, thread_id: string, file: File, signal?: AbortSignal, uploadName = file.name) => {
    const body = new FormData()
    body.append('id', id); body.append('thread_id', thread_id); body.append('file', file, uploadName)
    return request<AIBridgeAttachment>('/admin/ai/bridge/attachment', { identity: 'admin', method: 'POST', body, signal, timeoutMs: 60000, preferServerMessage: true })
  },
  previewBridgeAttachment: (thread_id: string, attachment_id: string, original = false, signal?: AbortSignal) => request<Blob>('/admin/ai/bridge/attachment/preview', { identity: 'admin', method: 'POST', body: { thread_id, attachment_id, original }, responseType: 'image', timeoutMs: original ? 120000 : 30000, signal, preferServerMessage: true }),
  downloadBridgeAttachmentChunk: (thread_id: string, attachment_id: string, offset: number, limit: number, signal?: AbortSignal) => request<Blob>('/admin/ai/bridge/attachment/download', { identity: 'admin', method: 'POST', body: { thread_id, attachment_id, offset, limit }, responseType: 'binary', timeoutMs: 60000, signal, preferServerMessage: true }),
  sendBridge: (id: string, thread_id: string, content: string, signal?: AbortSignal, attachment_ids?: string[], web_search?: boolean) => request<AIBridgeJob>('/admin/ai/bridge/send', { identity: 'admin', method: 'POST', body: { id, thread_id, content, ...(attachment_ids?.length ? { attachment_ids } : {}), ...(web_search ? { web_search: true } : {}) }, signal, preferServerMessage: true }),
  createJob: (id: string, prompt: string, context_mode: AIContextMode) => request<AICodeJob>('/admin/ai/job', { identity: 'admin', method: 'POST', body: { id, prompt, context_mode }, preferServerMessage: true }),
  publishJob: (id: string, review_digest: string) => request<null>('/admin/ai/job/publish', { identity: 'admin', method: 'POST', body: { id, review_digest }, preferServerMessage: true }),
}
