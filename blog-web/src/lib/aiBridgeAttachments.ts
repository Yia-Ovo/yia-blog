import type { AIBridgeAttachment } from '../api/ai'

export const AI_BRIDGE_FILE_LIMIT = 5 * 1024 * 1024
export interface AIBridgeAttachmentDraft { id: string; file: File; uploadName?: string; uploaded?: AIBridgeAttachment }

const nameBytes = (name: string) => new TextEncoder().encode(name).length
const fitsName = (name: string) => [...name].length <= 120 && name.length <= 120 && nameBytes(name) <= 240

function compatibleName(name: string, id: string): string {
  if (fitsName(name)) return name
  const dot = name.lastIndexOf('.')
  const extension = dot > 0 ? name.slice(dot) : ''
  const stem = dot > 0 ? name.slice(0, dot) : name
  const suffix = `-${id.slice(0, 8)}${extension}`
  if (!fitsName(`file${suffix}`)) throw new Error('附件文件名无效。')
  let prefix = ''
  for (const character of stem) {
    if (!fitsName(`${prefix}${character}${suffix}`)) break
    prefix += character
  }
  return `${prefix.trimEnd() || 'file'}${suffix}`
}

export function prepareBridgeAttachment(file: File): AIBridgeAttachmentDraft {
  const name = file.name.normalize('NFC')
  const stem = name.split('.')[0]!
  if (!name.trim() || /^[a-z]:/i.test(name) || /[<>"/\\|?*\u0000-\u001f\u007f-\u009f]/.test(name) || /[. ]$/.test(name)
    || /^(con|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³])$/i.test(stem)) throw new Error('附件文件名无效。')
  if (file.size > AI_BRIDGE_FILE_LIMIT) throw new Error('每个文件最多 5 MB。')
  const id = crypto.randomUUID()
  // iOS 标题可含英文冒号；仅替换传输名称，原 File 与字节保留，重试复用。
  const uploadName = compatibleName(name.replace(/:/g, '：'), id)
  return { id, file, ...(uploadName !== file.name ? { uploadName } : {}) }
}

export function verifyBridgeAttachment(value: AIBridgeAttachment, draft: AIBridgeAttachmentDraft): AIBridgeAttachment {
  if (!value || value.id !== draft.id || value.name !== (draft.uploadName ?? draft.file.name)
    || value.size !== draft.file.size || typeof value.media_type !== 'string' || !value.media_type
    || typeof value.sha256 !== 'string' || !/^[a-f0-9]{64}$/.test(value.sha256)) throw new Error('上传响应不完整，请重新发送。')
  return value
}

export function bridgeAttachmentSize(size: number): string {
  return size < 1024 * 1024 ? `${Math.ceil(size / 1024)} KB` : `${(size / (1024 * 1024)).toFixed(1)} MB`
}
