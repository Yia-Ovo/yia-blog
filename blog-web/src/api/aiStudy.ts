import { request } from './http'

export interface AIStudyTurn {
  request_id: string
  conversation_id: string
  question: string
  answer: string
  completed_at: string
}

export interface AIStudySnapshot {
  origin_link_id: string
  project_id: string
  study_id: string
  revision: number
  summary: string
  progress: string
  pending_question: string
  archive_sha256: string
  updated_at: string
  recent_turns: AIStudyTurn[]
  model: 'gpt-6.1-sol'
}

// archive 必须来自真实原档；状态摘要不能代替完整原档上传。
export interface AIStudySaveCommand {
  origin_link_id: string
  study_id?: string
  request_id: string
  expected_revision: number
  summary: string
  progress: string
  pending_question: string
  archive: string
}

export const aiStudyApi = {
  snapshot: (origin_link_id: string, study_id?: string, signal?: AbortSignal) => request<AIStudySnapshot>('/admin/ai/study', { identity: 'admin', query: { origin_link_id, study_id }, signal, preferServerMessage: true }),
  save: (command: AIStudySaveCommand, signal?: AbortSignal) => request<AIStudySnapshot>('/admin/ai/study/save', { identity: 'admin', method: 'POST', body: command, signal, preferServerMessage: true }),
}
