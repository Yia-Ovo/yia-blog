import type { AIBridgeAttachment } from '../api/ai'

export const AI_BRIDGE_FILE_LIMIT = 5 * 1024 * 1024
export interface AIBridgeAttachmentDraft { id: string; file: File; uploaded?: AIBridgeAttachment }

export function prepareBridgeAttachment(file: File): AIBridgeAttachmentDraft {
  const stem = file.name.split('.')[0]!
  if (!file.name.trim() || [...file.name].length > 120 || new TextEncoder().encode(file.name).length > 240
    || /[<>:"/\\|?*\u0000-\u001f\u007f-\u009f]/.test(file.name) || /[. ]$/.test(file.name)
    || /^(con|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³])$/i.test(stem)) throw new Error('附件文件名无效。')
  if (file.size > AI_BRIDGE_FILE_LIMIT) throw new Error('每个文件最多 5 MB。')
  return { id: crypto.randomUUID(), file }
}

export function verifyBridgeAttachment(value: AIBridgeAttachment, draft: AIBridgeAttachmentDraft): AIBridgeAttachment {
  if (!value || value.id !== draft.id || typeof value.name !== 'string' || !value.name
    || value.size !== draft.file.size || typeof value.media_type !== 'string' || !value.media_type
    || typeof value.sha256 !== 'string' || !/^[a-f0-9]{64}$/.test(value.sha256)) throw new Error('上传响应不完整，请重新发送。')
  return value
}

export function bridgeAttachmentSize(size: number): string {
  return size < 1024 * 1024 ? `${Math.ceil(size / 1024)} KB` : `${(size / (1024 * 1024)).toFixed(1)} MB`
}
