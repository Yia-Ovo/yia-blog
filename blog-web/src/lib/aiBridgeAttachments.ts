import type { AIBridgeAttachment } from '../api/ai'
import { ApiError } from '../api/http'

export const AI_BRIDGE_FILE_LIMIT = 5 * 1024 * 1024
export const AI_BRIDGE_CHUNK_BYTES = 256 * 1024
const AI_BRIDGE_CHUNK_RETRIES = 3

function waitRetryDelay(ms: number, signal?: AbortSignal): Promise<void> {
  if (signal?.aborted) return Promise.reject(new DOMException('Request cancelled', 'AbortError'))
  return new Promise((resolve, reject) => {
    const onAbort = () => {
      window.clearTimeout(timer)
      reject(new DOMException('Request cancelled', 'AbortError'))
    }
    const timer = window.setTimeout(() => {
      signal?.removeEventListener('abort', onAbort)
      resolve()
    }, ms)
    signal?.addEventListener('abort', onAbort, { once: true })
  })
}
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

async function readBlobBuffer(blob: Blob): Promise<ArrayBuffer> {
  if (typeof blob.arrayBuffer === 'function') return blob.arrayBuffer()
  return new Promise<ArrayBuffer>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(reader.result as ArrayBuffer)
    reader.onerror = () => reject(reader.error || new Error('下载内容校验失败，请重试。'))
    reader.readAsArrayBuffer(blob)
  })
}

async function sha256HexBytes(bytes: Uint8Array<ArrayBuffer>): Promise<string | null> {
  const subtle = typeof crypto !== 'undefined' ? crypto.subtle : undefined
  if (!subtle || typeof subtle.digest !== 'function') return null
  const digest = await subtle.digest('SHA-256', bytes)
  return Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('')
}

// 分片下载原文件并在弱网波动时自动重试单片，最后核对总字节与 SHA256。
export async function downloadBridgeAttachment(
  threadID: string,
  value: AIBridgeAttachment,
  fetchChunk: (threadID: string, attachmentID: string, offset: number, limit: number, signal?: AbortSignal) => Promise<Blob>,
  signal?: AbortSignal,
  onProgress?: (loaded: number, total: number) => void,
  chunkBytes = AI_BRIDGE_CHUNK_BYTES,
): Promise<Blob> {
  const total = value.size
  if (!Number.isSafeInteger(total) || total < 0 || total > AI_BRIDGE_FILE_LIMIT) {
    throw new Error('附件元数据无效，无法下载。')
  }
  // 拷贝到当前执行域的 Uint8Array，既兼容跨 realm 测试环境（如 Node 22 + jsdom），也避免二次读取 Blob 计算哈希。
  const combined = new Uint8Array(total)
  let loaded = 0
  onProgress?.(0, total)
  do {
    if (signal?.aborted) throw new DOMException('Request cancelled', 'AbortError')
    const expected = total === 0 ? 0 : Math.min(chunkBytes, total - loaded)
    const limit = expected || chunkBytes
    let chunk: Blob | null = null
    for (let attempt = 0; attempt < AI_BRIDGE_CHUNK_RETRIES; attempt++) {
      try {
        chunk = await fetchChunk(threadID, value.id, loaded, limit, signal)
        break
      } catch (cause) {
        if (signal?.aborted) throw cause
        if (cause instanceof ApiError && cause.code !== 0 && cause.code !== 429 && cause.code < 500) throw cause
        if (attempt + 1 >= AI_BRIDGE_CHUNK_RETRIES) throw cause
        if (cause instanceof ApiError && cause.code === 429) {
          await waitRetryDelay(250 * (attempt + 1), signal)
        }
      }
    }
    if (!chunk || chunk.size !== expected) throw new Error('下载内容不完整，请重试。')
    const raw = await readBlobBuffer(chunk)
    if (raw.byteLength !== expected) throw new Error('下载内容不完整，请重试。')
    if (expected > 0) combined.set(new Uint8Array(raw), loaded)
    loaded += expected
    onProgress?.(loaded, total)
  } while (loaded < total)
  if (loaded !== total) throw new Error('下载内容不完整，请重试。')
  if (/^[a-f0-9]{64}$/.test(value.sha256)) {
    const hash = await sha256HexBytes(combined)
    if (hash && hash !== value.sha256) throw new Error('下载内容校验失败，请重试。')
  }
  return new Blob([combined], { type: value.media_type || 'application/octet-stream' })
}
