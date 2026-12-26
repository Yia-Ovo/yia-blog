import type { AIMessage, AISource } from '../api/ai'

/** 保留所有首次引用的原文；只在视图分页，不裁剪资料。 */
export function getAIResourceSources(messages: readonly AIMessage[]): AISource[] {
  const seen = new Map<string, Set<number>>()
  const result: AISource[] = []
  for (const message of messages) for (const source of message.sources || []) {
    let lines = seen.get(source.path)
    if (!lines) { lines = new Set<number>(); seen.set(source.path, lines) }
    if (!lines.has(source.line)) { lines.add(source.line); result.push(source) }
  }
  return result
}

function httpResourceURL(value: string): URL | null {
  const candidate = value.trim()
  if (!/^https?:\/\//i.test(candidate) || /[\u0000-\u001f\u007f]/u.test(candidate)) return null
  try { const url = new URL(candidate); return ['http:', 'https:'].includes(url.protocol) && url.hostname ? url : null } catch { return null }
}

/** 只开放没有凭据的 HTTP(S) 网页来源，本地文件仍为纯文字。 */
export function getAIResourceSourceURL(value: string): string | null {
  const url = httpResourceURL(value)
  if (!url || url.username || url.password || (value.trim().split(/[/?#]/u)[2] || '').includes('@')) return null
  return url.href
}

function shortName(value: string, maximum = 44): string {
  const text = value.replace(/\s+/gu, ' ').trim(), characters = Array.from(text)
  return characters.length <= maximum ? text : characters.slice(0, maximum - 13).join('') + '…' + characters.slice(-12).join('')
}

/** 展示真实域名/文件名；完整路径和正文仍留在展开内容。 */
export function getAIResourceSourceLabel(source: Pick<AISource, 'path' | 'line'>): string {
  const url = httpResourceURL(source.path)
  let name: string
  if (url) {
    let segment = url.pathname.split('/').filter(Boolean).at(-1)
    if (segment) { try { segment = decodeURIComponent(segment) } catch { /* 损坏编码保留原文。 */ } }
    name = shortName(url.hostname, 48) + (segment ? ' / ' + shortName(segment) : '')
  } else name = shortName(source.path.split(/[\\/]/u).filter(Boolean).at(-1) || source.path)
  return name + (Number.isInteger(source.line) && source.line > 0 ? ':' + source.line : '')
}

export interface AIResourceSourcePage { items: AISource[]; page: number; pages: number; total: number }

export function paginateAIResourceSources(sources: readonly AISource[], page: number, pageSize = 6): AIResourceSourcePage {
  const size = Number.isSafeInteger(pageSize) && pageSize > 0 ? pageSize : 6
  const total = sources.length, pages = Math.max(1, Math.ceil(total / size))
  const current = Math.min(pages, Math.max(1, Number.isInteger(page) ? page : 1))
  return { items: sources.slice((current - 1) * size, current * size), page: current, pages, total }
}
