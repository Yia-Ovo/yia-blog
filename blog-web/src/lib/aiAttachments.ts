import type { AIAttachment } from '../api/ai'
import { AI_OFFICE_EXTENSIONS, officeFileKind, readOfficeAttachment } from './aiOfficeAttachments'

export const AI_TEXT_EXTENSIONS = '.txt,.md,.log,.go,.js,.jsx,.ts,.tsx,.json,.css,.html,.sql,.py,.java,.c,.cpp,.h,.rs,.sh,.yaml,.yml,.toml,.csv,.xml'
export const AI_FILE_ACCEPT = `image/jpeg,image/png,image/webp,image/heic,image/heif,application/pdf,.pdf,${AI_OFFICE_EXTENSIONS},${AI_TEXT_EXTENSIONS}`
export const AI_PASTE_FILE_THRESHOLD = 4000
const AI_ATTACHMENT_MAX_COUNT = 3
const AI_TEXT_FILE_MAX_RUNES = 8000
const AI_TEXT_FILE_MAX_BYTES = 64 * 1024
const AI_ATTACHMENT_TEXT_MAX_RUNES = 12000
const DISALLOWED_TEXT_CONTROL = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/
const imageLimit = 512 * 1024

const utf8Bytes = (text: string) => new TextEncoder().encode(text).length

export function looksLikeMarkdown(text: string): boolean {
  // 明确的 Markdown 块级结构（代码块、标题、表格）直接判定为 .md。
  if (/^```[\w-]*[ \t]*$/m.test(text)) return true
  if (/^#{1,6}[ \t]+\S/m.test(text)) return true
  if (/^\|.+\|[ \t]*\n\|[ \t:|-]+\|[ \t]*$/m.test(text)) return true
  // 行内或列表特征至少命中两类才判为 .md，避免普通带编号正文误判。
  let signals = 0
  if (/\[[^\]\n]+\]\(https?:\/\/[^)\s]+\)/.test(text)) signals++
  if ((text.match(/(^|\n)(?:[-*+]|[0-9]+\.)[ \t]+\S/g)?.length || 0) >= 2) signals++
  if (/^>[ \t]+\S/m.test(text)) signals++
  if (/\*\*[^*\n]+\*\*/.test(text)) signals++
  if (/`[^`\n]+`/.test(text)) signals++
  return signals >= 2
}

export function pastedTextExtension(text: string): '.md' | '.txt' {
  return looksLikeMarkdown(text) ? '.md' : '.txt'
}

function nextPastedFileNames(extension: '.md' | '.txt', existingNames: string[], count: number): string[] {
  const taken = new Set(existingNames)
  for (let index = 1; ; index++) {
    const candidates = count === 1
      ? [`pasted-text-${index}${extension}`]
      : Array.from({ length: count }, (_, part) => `pasted-text-${index}-part${part + 1}${extension}`)
    if (candidates.every(name => !taken.has(name))) return candidates
  }
}

export function createPastedTextFile(text: string, existingNames: string[]): File {
  const normalized = text.replace(/\r\n?/g, '\n')
  const extension = pastedTextExtension(normalized)
  const [name] = nextPastedFileNames(extension, existingNames, 1)
  return new File([normalized], name!, { type: extension === '.md' ? 'text/markdown' : 'text/plain' })
}

function splitTextForWebAttachments(normalized: string): string[] {
  const runes = Array.from(normalized)
  const chunks: string[] = []
  let start = 0
  while (start < runes.length) {
    let end = Math.min(runes.length, start + AI_TEXT_FILE_MAX_RUNES)
    // 优先在尾部 1000 字内的换行处切分，避免把长文本拦腰截断。
    if (end < runes.length) {
      const searchFrom = Math.max(start + 1, end - 1000)
      for (let cursor = end; cursor > searchFrom; cursor--) {
        if (runes[cursor - 1] === '\n' && runes.slice(start, cursor).join('').trim()) {
          end = cursor
          break
        }
      }
    }
    let chunk = runes.slice(start, end).join('')
    while (end > start && utf8Bytes(chunk) > AI_TEXT_FILE_MAX_BYTES) {
      end -= Math.max(1, Math.ceil((utf8Bytes(chunk) - AI_TEXT_FILE_MAX_BYTES) / 4))
      chunk = runes.slice(start, end).join('')
    }
    if (end <= start) throw new Error('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。')
    if (chunk.trim()) chunks.push(chunk)
    start = end
  }
  return chunks
}

export function preparePastedTextAttachments(text: string, existing: AIAttachment[]): AIAttachment[] {
  const normalized = text.replace(/\r\n?/g, '\n')
  if (!normalized.trim() || DISALLOWED_TEXT_CONTROL.test(normalized)) {
    throw new Error('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。')
  }
  const existingRunes = existing.filter(a => a.media_type === 'text/plain').reduce((total, a) => total + [...a.data].length, 0)
  if (existingRunes + [...normalized].length > AI_ATTACHMENT_TEXT_MAX_RUNES) {
    throw new Error('本次文字附件合计最多 12000 字。')
  }
  const remainingSlots = AI_ATTACHMENT_MAX_COUNT - existing.length
  if (remainingSlots <= 0) throw new Error('每次最多添加 3 个附件。')
  const chunks = splitTextForWebAttachments(normalized)
  if (chunks.length > remainingSlots) throw new Error('每次最多添加 3 个附件。')
  const extension = pastedTextExtension(normalized)
  const names = nextPastedFileNames(extension, existing.map(a => a.name), chunks.length)
  return chunks.map((data, index) => ({ name: names[index]!, media_type: 'text/plain', data }))
}

function throwIfAborted(signal?: AbortSignal): void {
  if (signal?.aborted) throw new DOMException('操作已取消', 'AbortError')
}

function readFile(file: Blob, method: 'readAsDataURL' | 'readAsArrayBuffer', signal?: AbortSignal): Promise<string | ArrayBuffer> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) { reject(new DOMException('操作已取消', 'AbortError')); return }
    const reader = new FileReader()
    const cleanup = () => signal?.removeEventListener('abort', abort)
    const abort = () => { cleanup(); reader.abort(); reject(new DOMException('操作已取消', 'AbortError')) }
    reader.onload = () => { cleanup(); reader.result === null ? reject(new Error('附件读取失败，请重新选择。')) : resolve(reader.result) }
    reader.onerror = () => { cleanup(); reject(new Error('附件读取失败，请重新选择。')) }
    reader.onabort = () => { cleanup(); reject(new DOMException('操作已取消', 'AbortError')) }
    signal?.addEventListener('abort', abort, { once: true })
    try { reader[method](file) } catch { cleanup(); reject(new Error('附件读取失败，请重新选择。')) }
  })
}

export function attachmentImage(a: AIAttachment): string | undefined {
  return (a.media_type === 'image/jpeg' || a.media_type === 'image/png') && /^[A-Za-z0-9+/]+={0,2}$/.test(a.data) ? `data:${a.media_type};base64,${a.data}` : undefined
}

export async function prepareAttachment(file: File, signal?: AbortSignal): Promise<AIAttachment> {
  throwIfAborted(signal)
  if (!file.name || [...file.name].length > 120 || /[/\\\u0000-\u001f\u007f]/.test(file.name)) throw new Error('附件文件名无效。')
  if (officeFileKind(file.name)) {
    if (!file.size || file.size > 5 * 1024 * 1024) throw new Error('Office 文件最多 5 MB，请压缩后重试。')
    const data = await readFile(file, 'readAsArrayBuffer', signal) as ArrayBuffer
    return readOfficeAttachment(data, file.name, signal)
  }
  if (file.type === 'application/pdf' || /\.pdf$/i.test(file.name)) {
    if (!file.size || file.size > 5 * 1024 * 1024) throw new Error('PDF 文件最多 5 MB，请压缩后重试。')
    const data = await readFile(file, 'readAsArrayBuffer', signal) as ArrayBuffer
    const { readPDFAttachment } = await import('./aiPdfAttachments')
    throwIfAborted(signal)
    return readPDFAttachment(data, file.name, signal)
  }
  if (file.type.startsWith('image/') || /\.(jpe?g|png|webp|heic|heif)$/i.test(file.name)) {
    if (!file.size || file.size > 10 * 1024 * 1024) throw new Error('原图最多 10 MB，请先缩小图片。')
    const source = await readFile(file, 'readAsDataURL', signal) as string
    const picture = new Image()
    await new Promise<void>((resolve, reject) => {
      const cleanup = () => { signal?.removeEventListener('abort', abort); picture.onload = null; picture.onerror = null }
      const abort = () => { cleanup(); picture.removeAttribute('src'); reject(new DOMException('操作已取消', 'AbortError')) }
      picture.onload = () => { cleanup(); resolve() }
      picture.onerror = () => { cleanup(); reject(new Error('浏览器无法读取这张图片，请转换为 JPG 或 PNG。')) }
      if (signal?.aborted) { abort(); return }
      signal?.addEventListener('abort', abort, { once: true })
      picture.src = source
    })
    throwIfAborted(signal)
    const scale = Math.min(1, 1600 / Math.max(picture.naturalWidth, picture.naturalHeight))
    const canvas = document.createElement('canvas')
    canvas.width = Math.max(1, Math.round(picture.naturalWidth * scale)); canvas.height = Math.max(1, Math.round(picture.naturalHeight * scale))
    const context = canvas.getContext('2d')
    if (!context) throw new Error('图片处理失败，请重新选择。')
    context.fillStyle = '#ffffff'; context.fillRect(0, 0, canvas.width, canvas.height); context.drawImage(picture, 0, 0, canvas.width, canvas.height)
    for (const quality of [0.82, 0.7, 0.58, 0.46]) {
      const uri = canvas.toDataURL('image/jpeg', quality)
      const data = uri.split(',')[1]
      if (uri.startsWith('data:image/jpeg;base64,') && data && data.length <= 4 * Math.ceil(imageLimit / 3)) return { name: file.name, media_type: 'image/jpeg', data }
    }
    throw new Error('图片过大，请压缩后重试。')
  }
  const extension = /\.[^.]+$/.exec(file.name)?.[0].toLowerCase()
  if (!extension || !AI_TEXT_EXTENSIONS.split(',').includes(extension)) throw new Error('支持图片、PDF、Word、Excel、文字与代码文件。')
  if (!file.size || file.size > 64 * 1024) throw new Error('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。')
  let data: string
  try { data = new TextDecoder('utf-8', { fatal: true }).decode(await readFile(file, 'readAsArrayBuffer', signal) as ArrayBuffer) }
  catch (cause) { throwIfAborted(signal); if (cause instanceof DOMException && cause.name === 'AbortError') throw cause; throw new Error('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。') }
  if (!data.trim() || [...data].length > 8000 || /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/.test(data)) throw new Error('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。')
  return { name: file.name, media_type: 'text/plain', data }
}
