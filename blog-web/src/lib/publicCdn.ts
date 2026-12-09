import catalog from '../../../blog-server/assets/appearance/catalog.json'
import { artworkURL } from '../api/appearance'
import { loadArtwork } from './artwork'
import type { LoadedArtwork } from './artwork'

const publicPictures = new Set<string>(catalog)
const allowedOrigin = /^https:\/\/(?:yia-static-pilot\.pages\.dev|[a-f0-9]{8}\.yia-static-pilot\.pages\.dev|static\.sryia\.cn)(?::443)?\/?$/i
const publicPicturePath = /^\/api\/blog\/v1\/appearance\/images\/([a-f0-9]{20}\.jpg)$/

/** 配置只允许已验证项目及其八位hash部署域；空值或无效值关闭CDN。 */
export function parsePublicCdnOrigin(value: unknown): string | undefined {
  if (typeof value !== 'string' || !allowedOrigin.test(value)) return undefined
  return new URL(value).origin
}

/** 启用后跟随当前模块的固定部署域，避免图片误跟随另一个更新中的别名。 */
export function publicCdnOrigin(configuration: unknown = import.meta.env.VITE_PUBLIC_CDN_ORIGIN, moduleURL = import.meta.url): string | undefined {
  const configured = parsePublicCdnOrigin(configuration)
  if (!configured) return undefined
  try {
    const current = new URL(moduleURL)
    if (!current.username && !current.password) return parsePublicCdnOrigin(current.origin) ?? configured
  } catch { /* 非浏览器模块地址不影响显式配置。 */ }
  return configured
}

/** 仅映射实际API来源的受控画作，不放宽头像、文章图片或私有附件的地址检查。 */
export function publicArtworkURL(source: string, configuration: unknown = import.meta.env.VITE_PUBLIC_CDN_ORIGIN, moduleURL = import.meta.url): string | undefined {
  const origin = publicCdnOrigin(configuration, moduleURL)
  if (!origin || /[\\%?#\s]/.test(source) || /(?:^|\/)\.\.?(?:\/|$)/.test(source)) return undefined
  try {
    const actual = new URL(artworkURL(source))
    const id = publicPicturePath.exec(actual.pathname)?.[1]
    if (!id || !publicPictures.has(id) || actual.search || actual.hash) return undefined
    return `${origin}/appearance/${id}`
  } catch { return undefined }
}

const abortReason = (signal: AbortSignal) => signal.reason ?? new DOMException('Cancelled', 'AbortError')

function tryCdnArtwork(url: string, parent: AbortSignal): Promise<LoadedArtwork> {
  return new Promise((resolve, reject) => {
    const controller = new AbortController()
    let finished = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const cleanup = () => { clearTimeout(timer); parent.removeEventListener('abort', parentAbort) }
    const cancel = (reason: unknown) => {
      if (finished) return
      finished = true
      controller.abort(reason)
      cleanup()
      reject(reason)
    }
    const parentAbort = () => cancel(abortReason(parent))
    parent.addEventListener('abort', parentAbort, { once: true })
    if (parent.aborted) { parentAbort(); return }
    timer = setTimeout(() => cancel(new DOMException('CDN artwork timed out', 'TimeoutError')), 5000)
    // 迟到的解码结果仍需撤销Blob；父取消后也不启动尚未执行的加载。
    Promise.resolve().then(() => {
      if (controller.signal.aborted) throw abortReason(controller.signal)
      return loadArtwork(url, controller.signal)
    }).then(loaded => {
      if (finished || parent.aborted) {
        URL.revokeObjectURL(loaded.objectURL)
        if (!finished) parentAbort()
        return
      }
      finished = true
      cleanup()
      resolve(loaded)
    }, error => {
      if (finished) return
      finished = true
      controller.abort(error)
      cleanup()
      reject(error)
    })
  })
}

/** CDN最多尝试5秒，失败回原站；两个尝试共用hook的20秒父取消预算。 */
export async function loadPublicArtwork(source: string, signal: AbortSignal, configuration: unknown = import.meta.env.VITE_PUBLIC_CDN_ORIGIN, moduleURL = import.meta.url): Promise<LoadedArtwork> {
  const original = artworkURL(source)
  const cdn = publicArtworkURL(source, configuration, moduleURL)
  if (!cdn) return loadArtwork(original, signal)
  if (signal.aborted) throw abortReason(signal)
  try {
    return await tryCdnArtwork(cdn, signal)
  } catch {
    if (signal.aborted) throw abortReason(signal)
    return loadArtwork(original, signal)
  }
}
