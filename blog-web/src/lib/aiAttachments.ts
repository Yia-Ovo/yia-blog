import type { AIAttachment } from '../api/ai'

export const AI_TEXT_EXTENSIONS = '.txt,.md,.log,.go,.js,.jsx,.ts,.tsx,.json,.css,.html,.sql,.py,.java,.c,.cpp,.h,.rs,.sh,.yaml,.yml,.toml,.csv,.xml'
export const AI_FILE_ACCEPT = `image/jpeg,image/png,image/webp,image/heic,image/heif,application/pdf,.pdf,${AI_TEXT_EXTENSIONS}`
const imageLimit = 512 * 1024

function readFile(file: Blob, method: 'readAsDataURL' | 'readAsArrayBuffer'): Promise<string | ArrayBuffer> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => reader.result === null ? reject(new Error('附件读取失败，请重新选择。')) : resolve(reader.result)
    reader.onerror = () => reject(new Error('附件读取失败，请重新选择。'))
    reader[method](file)
  })
}

export function attachmentImage(a: AIAttachment): string | undefined {
  return (a.media_type === 'image/jpeg' || a.media_type === 'image/png') && /^[A-Za-z0-9+/]+={0,2}$/.test(a.data) ? `data:${a.media_type};base64,${a.data}` : undefined
}

export async function prepareAttachment(file: File): Promise<AIAttachment> {
  if (!file.name || [...file.name].length > 120 || /[/\\\u0000-\u001f\u007f]/.test(file.name)) throw new Error('附件文件名无效。')
  if (file.type === 'application/pdf' || /\.pdf$/i.test(file.name)) {
    if (!file.size || file.size > 5 * 1024 * 1024) throw new Error('PDF 文件最多 5 MB，请压缩后重试。')
    const data = await readFile(file, 'readAsArrayBuffer') as ArrayBuffer
    const { readPDFAttachment } = await import('./aiPdfAttachments')
    return readPDFAttachment(data, file.name)
  }
  if (file.type.startsWith('image/') || /\.(jpe?g|png|webp|heic|heif)$/i.test(file.name)) {
    if (!file.size || file.size > 10 * 1024 * 1024) throw new Error('原图最多 10 MB，请先缩小图片。')
    const source = await readFile(file, 'readAsDataURL') as string
    const picture = new Image()
    await new Promise<void>((resolve, reject) => { picture.onload = () => resolve(); picture.onerror = () => reject(new Error('浏览器无法读取这张图片，请转换为 JPG 或 PNG。')); picture.src = source })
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
  if (!extension || !AI_TEXT_EXTENSIONS.split(',').includes(extension)) throw new Error('暂时只支持图片、文字与代码文件。')
  if (!file.size || file.size > 64 * 1024) throw new Error('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。')
  let data: string
  try { data = new TextDecoder('utf-8', { fatal: true }).decode(await readFile(file, 'readAsArrayBuffer') as ArrayBuffer) }
  catch { throw new Error('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。') }
  if (!data.trim() || [...data].length > 8000 || /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/.test(data)) throw new Error('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。')
  return { name: file.name, media_type: 'text/plain', data }
}
