import type { AIModelKey, AIModelOption } from '../api/ai'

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
