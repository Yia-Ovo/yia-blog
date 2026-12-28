import { getDocument, GlobalWorkerOptions } from 'pdfjs-dist'
import workerURL from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import type { AIAttachment } from '../api/ai'

GlobalWorkerOptions.workerSrc = workerURL

/** readPDFAttachment 在本机提取 PDF 正文，沿用服务端已有的文字附件格式。 */
export async function readPDFAttachment(data: ArrayBuffer, name: string, signal?: AbortSignal): Promise<AIAttachment> {
  if (signal?.aborted) throw new DOMException('操作已取消', 'AbortError')
  const loading = getDocument({ data: new Uint8Array(data), useSystemFonts: false })
  let timedOut = false
  let destruction: Promise<void> | undefined
  const destroy = () => {
    if (!destruction) {
      try { destruction = Promise.resolve(loading.destroy()).catch(() => {}) }
      catch { destruction = Promise.resolve() }
    }
    return destruction
  }
  let interrupt!: (error: Error) => void
  const interruption = new Promise<never>((_, reject) => { interrupt = reject })
  const abort = () => { interrupt(new DOMException('操作已取消', 'AbortError')); void destroy() }
  const timeout = setTimeout(() => { timedOut = true; interrupt(new Error('PDF 解析超时，请拆分文件或改用页面截图。')); void destroy() }, 15000)
  signal?.addEventListener('abort', abort, { once: true })
  const check = () => {
    if (timedOut) throw new Error('PDF 解析超时，请拆分文件或改用页面截图。')
    if (signal?.aborted) throw new DOMException('操作已取消', 'AbortError')
  }
  try {
    const pdf = await Promise.race([loading.promise, interruption])
    check()
    if (pdf.numPages > 20) throw new Error('PDF 最多 20 页，请选择需要的页面。')
    const pages: string[] = []
    let characters = 0
    for (let number = 1; number <= pdf.numPages; number++) {
      check()
      const page = await Promise.race([pdf.getPage(number), interruption])
      try {
        const content = await Promise.race([page.getTextContent(), interruption])
        check()
        const text = content.items.map(item => 'str' in item ? `${item.str}${item.hasEOL ? '\n' : ' '}` : '').join('').trim()
        characters += [...text].length + (pages.length ? 2 : 0)
        if (characters > 8000) throw new Error('PDF 正文最多 8000 字，请选择需要的页面。')
        if (text) pages.push(text)
      } finally { page.cleanup() }
    }
    const text = pages.join('\n\n')
    if (!text.trim()) throw new Error('PDF 中没有可读取的文字，请改用页面截图。')
    if (new TextEncoder().encode(text).length > 64 * 1024 || /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/.test(text)) throw new Error('PDF 文字无法读取，请改用页面截图。')
    // .txt 后缀表明发送的是提取后的正文；保留原 PDF 名称，避免误称上传了原文件。
    const stem = [...name].slice(0, 116).join('')
    return { name: `${stem}.txt`, media_type: 'text/plain', data: text }
  } catch (error) {
    check()
    if (error instanceof Error && error.message.startsWith('PDF ')) throw error
    throw new Error('PDF 无法读取，请确认文件完整且未加密，或改用页面截图。')
  } finally { clearTimeout(timeout); signal?.removeEventListener('abort', abort); await destroy() }
}
