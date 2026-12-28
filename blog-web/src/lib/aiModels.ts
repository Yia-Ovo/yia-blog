import type { AIMessage, AIModelKey, AIModelOption } from '../api/ai'

const channelNames: Partial<Record<AIModelKey, string>> = { gemini: 'Neon', cc: 'CC', sol: 'Sol' }

// 通道名称与请求键分开；默认通道保留服务器配置的名称。
export function aiModelName(option: Pick<AIModelOption, 'id' | 'name' | 'model'>): string {
  return option.id === 'cc' ? option.model : channelNames[option.id] || option.name
}

// 旧消息缺少模型字段时不猜来源；已停用通道仍能辨认原有回复。
export function aiReplyModelName(key: AIModelKey | undefined, options: AIModelOption[]): string | undefined {
  if (!key) return undefined
  const option = options.find(option => option.id === key)
  return option ? aiModelName(option) : channelNames[key] || key
}

/** 消息来源保持可辨认，缺失模型字段时不猜测通道。 */
export function aiMessageLabel(message: AIMessage, modelOptions: AIModelOption[], t: (message: string) => string) {
  if (message.shared_source) return `${message.role === 'user' ? t('你') + ' · ' : ''}${({ codex: 'Codex', claude: 'CC', web: t('网页') })[message.shared_source]}`
  if (message.role === 'user') return t('你')
  const source = aiReplyModelName(message.model_key, modelOptions)
  return source ? `${source} · ${t('服务器回复')}` : t(message.id.startsWith('api-answer-') ? '服务器回复' : 'AI 助手')
}
