import type { AIConversation } from '../api/ai'

export const AI_STUDY_SAVE_KEYWORD = '长期记忆化'
export const AI_STUDY_DEFAULT_TOPIC = 'gx-police-ai-exam'

// 仅整条纯文字口令触发保存；引用、解释和附件仍作为普通提问。
export function isAIStudySaveKeyword(content: string, attachmentCount = 0): boolean {
  return attachmentCount === 0 && content.trim() === AI_STUDY_SAVE_KEYWORD
}

export function aiStudyId(projectId: string, topic = AI_STUDY_DEFAULT_TOPIC): string {
  return topic.startsWith(projectId + ':') ? topic : `${projectId}:${topic}`
}

// 同主题允许切模型；已有会话的可信来源保持不变。
export function latestAIStudyConversation(conversations: AIConversation[], studyId: string): AIConversation | undefined {
  return conversations.filter(item => item.study_id === studyId && item.origin_link_id && item.context_mode === 'project')
    .sort((a, b) => (Date.parse(b.update_at) || 0) - (Date.parse(a.update_at) || 0) || b.id.localeCompare(a.id))[0]
}
