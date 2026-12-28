import type { AIAttachment } from '../api/ai'
import type { AIOfficeKind } from './aiOfficeCore'
import officeWorkerURL from './aiOfficeWorker?worker&url'

export const AI_OFFICE_EXTENSIONS = '.docx,.docm,.xlsx,.xlsm,.doc,.xls'
const MAX_BYTES = 5 * 1024 * 1024
const READ_TIMEOUT_MS = 15000

export function officeFileKind(name: string): AIOfficeKind | undefined {
  if (/\.(docx|docm)$/i.test(name)) return 'word'
  if (/\.(xlsx|xlsm)$/i.test(name)) return 'excel'
  if (/\.(doc|xls)$/i.test(name)) throw new Error('旧版 DOC / XLS 暂不支持，请另存为 DOCX / XLSX 后重试。')
  return undefined
}

/** readOfficeAttachment 的所有结束路径都会释放 Worker，取消不落入后台解析。 */
export function readOfficeAttachment(data: ArrayBuffer, name: string, signal?: AbortSignal): Promise<AIAttachment> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) { reject(new DOMException('操作已取消', 'AbortError')); return }
    const kind = officeFileKind(name)
    if (!kind) { reject(new Error('Office 文件格式不支持，请选择 DOCX / XLSX。')); return }
    if (!data.byteLength || data.byteLength > MAX_BYTES) { reject(new Error('Office 文件最多 5 MB，请压缩后重试。')); return }
    if (typeof Worker === 'undefined') { reject(new Error('当前浏览器不支持 Office 解析，请更新浏览器或另存为文字文件。')); return }
    let worker: Worker
    let wrapperURL: string | undefined
    try {
      const source = new URL(officeWorkerURL, import.meta.url)
      if (source.origin !== window.location.origin) {
        // 主 Worker 须与网页同源；队列保留 CDN 模块载入前收到的文件。
        const wrapper = `const queue = []; self.onmessage = event => queue.push(event); await import(${JSON.stringify(source.href)}); for (const event of queue) self.onmessage?.(event);`
        wrapperURL = URL.createObjectURL(new Blob([wrapper], { type: 'text/javascript' }))
      }
      worker = new Worker(wrapperURL || source, { type: 'module' })
    } catch {
      if (wrapperURL) URL.revokeObjectURL(wrapperURL)
      reject(new Error('Office 文件读取失败，请重新选择。')); return
    }
    let settled = false
    const finish = (error?: Error, text?: string) => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      signal?.removeEventListener('abort', abort)
      worker.onmessage = null
      worker.onerror = null
      worker.onmessageerror = null
      worker.terminate()
      if (wrapperURL) URL.revokeObjectURL(wrapperURL)
      if (error) reject(error)
      else resolve({ name: `${[...name].slice(0, 116).join('')}.txt`, media_type: 'text/plain', data: text! })
    }
    const abort = () => finish(new DOMException('操作已取消', 'AbortError'))
    const timer = setTimeout(() => finish(new Error('Office 解析超时，请拆分文件或另存为文字文件。')), READ_TIMEOUT_MS)
    signal?.addEventListener('abort', abort, { once: true })
    worker.onmessage = (event: MessageEvent<unknown>) => {
      const result = event.data
      if (!result || typeof result !== 'object') { finish(new Error('Office 文件读取失败，请重新选择。')); return }
      if ('error' in result && typeof result.error === 'string') { finish(new Error(result.error)); return }
      if ('text' in result && typeof result.text === 'string' && result.text.trim()
        && [...result.text].length <= 8000 && !/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/.test(result.text)) finish(undefined, result.text)
      else finish(new Error('Office 文件读取失败，请重新选择。'))
    }
    worker.onerror = () => finish(new Error('Office 文件读取失败，请重新选择。'))
    worker.onmessageerror = () => finish(new Error('Office 文件读取失败，请重新选择。'))
    try { worker.postMessage({ data, kind }, [data]) } catch { finish(new Error('Office 文件读取失败，请重新选择。')) }
  })
}
