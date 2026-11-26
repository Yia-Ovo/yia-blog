import type { LearningDocument } from '../api/learning'
import { renderMarkdown } from './markdown'

// 私有正文不自动请求外部图片；目录内相对链接映射为已授权的文档ID。
export function renderLearningMarkdown(source: string, current: LearningDocument, documents: LearningDocument[]) {
  const template = document.createElement('template')
  template.innerHTML = renderMarkdown(source)
  template.content.querySelectorAll('img, video, audio, source').forEach(item => item.remove())
  const paths = new Map(documents.map(item => [item.path, item.id]))
  template.content.querySelectorAll('a[href]').forEach(link => {
    const raw = link.getAttribute('href') || ''
    if (/^(https?:|mailto:)/i.test(raw)) return
    if (raw.startsWith('#')) return
    try {
      const url = new URL(raw, `https://learning.invalid/${current.path}`)
      const id = paths.get(decodeURIComponent(url.pathname.slice(1)))
      if (url.origin !== 'https://learning.invalid' || !id) { link.removeAttribute('href'); return }
      link.setAttribute('href', `/admin/learning?doc=${encodeURIComponent(id)}${url.hash}`)
      link.setAttribute('data-learning-id', id)
    } catch { link.removeAttribute('href') }
  })
  return template.innerHTML
}
