import { formatAIMathMarkdown } from './aiMath'
import { renderMarkdown } from './markdown'

const OPTION_LABEL_RE = /(^|\n)([A-H]\.)(?=\s)/g

function isStandaloneBoldParagraph(paragraph: HTMLParagraphElement): boolean {
  let strongCount = 0
  for (const node of Array.from(paragraph.childNodes)) {
    if (node.nodeType === Node.TEXT_NODE) {
      if ((node.textContent || '').trim() !== '') return false
      continue
    }
    if (node.nodeType === Node.ELEMENT_NODE && (node as Element).tagName === 'STRONG') {
      strongCount += 1
      if (strongCount > 1 || (node as Element).querySelector('br')) return false
      continue
    }
    return false
  }
  return strongCount === 1 && (paragraph.textContent || '').trim() !== ''
}

function markLeadingBoldLine(paragraph: HTMLParagraphElement): void {
  const nodes = Array.from(paragraph.childNodes)
  let firstIdx = 0
  while (firstIdx < nodes.length && nodes[firstIdx]!.nodeType === Node.TEXT_NODE && (nodes[firstIdx]!.textContent || '').trim() === '') {
    firstIdx += 1
  }
  const first = nodes[firstIdx]
  if (!first || first.nodeType !== Node.ELEMENT_NODE || (first as Element).tagName !== 'STRONG') return
  const strong = first as HTMLElement
  if (strong.querySelector('br') || (strong.textContent || '').trim() === '') return
  const next = nodes[firstIdx + 1]
  if (!next) return
  if (next.nodeType === Node.ELEMENT_NODE && (next as Element).tagName === 'BR') {
    strong.classList.add('ai-lead-heading-inline')
    next.remove()
    return
  }
  if (next.nodeType === Node.TEXT_NODE && next.textContent && /^\r?\n/.test(next.textContent)) {
    strong.classList.add('ai-lead-heading-inline')
    next.textContent = next.textContent.replace(/^\r?\n/, '')
  }
}

function decorateOptionLabels(paragraph: HTMLParagraphElement): void {
  const nodes = Array.from(paragraph.childNodes)
  for (let i = 0; i < nodes.length; i += 1) {
    const node = nodes[i]!
    if (node.nodeType !== Node.TEXT_NODE || !node.textContent) continue
    const text = node.textContent
    const atLineStart = i === 0 || (nodes[i - 1]?.nodeType === Node.ELEMENT_NODE && (nodes[i - 1] as Element).tagName === 'BR')
    OPTION_LABEL_RE.lastIndex = 0
    if (!OPTION_LABEL_RE.test(text)) continue
    OPTION_LABEL_RE.lastIndex = 0

    const fragment = document.createDocumentFragment()
    let cursor = 0
    let matchedAny = false
    for (const match of text.matchAll(OPTION_LABEL_RE)) {
      const index = match.index ?? -1
      if (index < 0) continue
      const lead = match[1] || ''
      const label = match[2] || ''
      if (index === 0 && lead === '' && !atLineStart) continue
      matchedAny = true
      const labelStart = index + lead.length
      if (labelStart > cursor) fragment.append(document.createTextNode(text.slice(cursor, labelStart)))
      const span = document.createElement('span')
      span.className = 'ai-option-label'
      span.textContent = label
      fragment.append(span)
      cursor = labelStart + label.length
    }
    if (!matchedAny) continue
    if (cursor < text.length) fragment.append(document.createTextNode(text.slice(cursor)))
    paragraph.replaceChild(fragment, node)
  }
}

export function renderAIAnswer(source: string): string {
  const template = document.createElement('template')
  template.innerHTML = renderMarkdown(formatAIMathMarkdown(source))
  // 禁止模型回复中的外链图片自动向第三方站点发起请求。
  template.content.querySelectorAll('img').forEach(image => image.remove())
  // 与 yia-chat 终端语义色同步：整行独立加粗标为小标题、行首选项 A./B. 标为选项标签。
  template.content.querySelectorAll('p').forEach((paragraph) => {
    if (isStandaloneBoldParagraph(paragraph)) {
      paragraph.classList.add('ai-lead-heading')
      return
    }
    markLeadingBoldLine(paragraph)
    decorateOptionLabels(paragraph)
  })
  return template.innerHTML
}
