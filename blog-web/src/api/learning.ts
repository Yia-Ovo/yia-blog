import { request } from './http'

export interface LearningProgress { document_id: string; revision: string; percent: number; completed: boolean; updated_at: string }
export interface LearningDocument { id: string; path: string; title: string; category: string; format: string; revision: string; updated_at: string; content?: string; progress?: LearningProgress }
export const learningApi = {
  list: (q = '', signal?: AbortSignal) => request<{ documents: LearningDocument[] }>('/admin/learning/documents', { identity: 'admin', query: { q }, signal }),
  document: (id: string, signal?: AbortSignal) => request<LearningDocument>('/admin/learning/document', { identity: 'admin', query: { id }, signal }),
  progress: (id: string, revision: string, percent: number, completed: boolean) => request<null>('/admin/learning/progress', { identity: 'admin', method: 'POST', body: { id, revision, percent, completed }, preferServerMessage: true }),
}
