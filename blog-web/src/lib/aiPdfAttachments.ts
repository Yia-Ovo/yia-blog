import { getDocument, GlobalWorkerOptions } from 'pdfjs-dist'
import workerURL from 'pdfjs-dist/build/pdf.worker.min.mjs?url'
import type { AIAttachment } from '../api/ai'

GlobalWorkerOptions.workerSrc = workerURL

/** readPDFAttachment 在本机提取 PDF 正文，沿用服务端已有的文字附件格式。 */
export async function readPDFAttachment(data: ArrayBuffer, name: string): Promise<AIAttachment> {
  const loading = getDocument({ data: new Uint8Array(data), useSystemFonts: false })
  try {
    const pdf = await loading.promise
    if (pdf.numPages > 20) throw new Error('PDF 最多 20 页，请选择需要的页面。')
    const pages: string[] = []
    let characters = 0
    for (let number = 1; number <= pdf.numPages; number++) {
      const page = await pdf.getPage(number)
      try {
        const content = await page.getTextContent()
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
    if (error instanceof Error && error.message.startsWith('PDF ')) throw error
    throw new Error('PDF 无法读取，请确认文件完整且未加密，或改用页面截图。')
  } finally { await loading.destroy() }
}
