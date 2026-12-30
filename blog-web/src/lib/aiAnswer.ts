import { formatAIMathMarkdown } from './aiMath'
import { renderMarkdown } from './markdown'

const OPTION_LABEL_RE = /(^|\n)([A-H]\.)(?=\s)/g
const WORD_OR_CJK_RE = /[\p{L}\p{N}]/u
const PUNCT_OR_SYMBOL_RE = /[\p{P}\p{S}]/u
const VERDICT_ROW_RE = /^(?:[A-H][.、]?\s*)?(正确|错误)(?=\s*(?:[：:，,。；;]|$))/
const VERDICT_WORD_RE = /正确(?=\s*(?:[：:，,。；;]|$))|错误(?=\s*(?:[：:，,。；;]|$))/g
const ANSWER_LABEL_RE = /正确答案|错误答案/g

function normalizeCJKBoldInParagraph(paragraph: string): string {
  if (!paragraph.includes('**')) return paragraph
  let out = ''
  let i = 0
  const len = paragraph.length
  while (i < len) {
    if (paragraph[i] === '\\' && i + 1 < len) {
      out += paragraph.slice(i, i + 2)
      i += 2
      continue
    }
    if (paragraph[i] === '`') {
      let ticks = 1
      while (i + ticks < len && paragraph[i + ticks] === '`') ticks += 1
      const marker = '`'.repeat(ticks)
      const end = paragraph.indexOf(marker, i + ticks)
      if (end !== -1) {
        out += paragraph.slice(i, end + ticks)
        i = end + ticks
        continue
      }
      out += marker
      i += ticks
      continue
    }
    if (
      paragraph[i] === '*' &&
      paragraph[i + 1] === '*' &&
      (i === 0 || paragraph[i - 1] !== '*') &&
      i + 2 < len &&
      paragraph[i + 2] !== '*' &&
      !/\s/.test(paragraph[i + 2]!)
    ) {
      let j = i + 2
      let close = -1
      while (j < len) {
        if (paragraph[j] === '\\' && j + 1 < len) {
          j += 2
          continue
        }
        if (paragraph[j] === '`') {
          let ticks = 1
          while (j + ticks < len && paragraph[j + ticks] === '`') ticks += 1
          const end = paragraph.indexOf('`'.repeat(ticks), j + ticks)
          if (end !== -1) {
            j = end + ticks
            continue
          }
          j += ticks
          continue
        }
        if (
          paragraph[j] === '*' &&
          paragraph[j + 1] === '*' &&
          paragraph[j - 1] !== '*' &&
          (j + 2 >= len || paragraph[j + 2] !== '*')
        ) {
          // 遇到前导空白的 ** 说明是新的开启符，放弃当前未闭合起点以避免跨段误配。
          if (/\s/.test(paragraph[j - 1]!)) break
          close = j
          break
        }
        j += 1
      }
      if (close > i + 2) {
        const inner = paragraph.slice(i + 2, close)
        const beforeOpen = i > 0 ? paragraph[i - 1]! : ''
        const afterClose = close + 2 < len ? paragraph[close + 2]! : ''
        const brokenOpen = Boolean(beforeOpen) && WORD_OR_CJK_RE.test(beforeOpen) && PUNCT_OR_SYMBOL_RE.test(inner[0]!)
        const brokenClose = Boolean(afterClose) && PUNCT_OR_SYMBOL_RE.test(inner[inner.length - 1]!) && WORD_OR_CJK_RE.test(afterClose)
        if (brokenOpen || brokenClose) {
          out += `<strong>${inner}</strong>`
          i = close + 2
          continue
        }
      }
    }
    out += paragraph[i]!
    i += 1
  }
  return out
}

// CommonMark 规定标点与文字紧邻时 ** 不构成合法边界（如「。**纯算法」或「议**（重点）**再」）；
// 跳过代码块与行内代码，仅将命中该边界的配对 ** 转为 <strong>，其余交由 marked 原生解析。
function normalizeCJKBoldMarkdown(source: string): string {
  if (!source || !source.includes('**')) return source
  const lines = source.split('\n')
  const parts: string[] = []
  let plain: string[] = []
  let fenceChar = ''
  let fenceLen = 0

  const flushPlain = () => {
    if (!plain.length) return
    const text = plain.join('\n')
    parts.push(text.split(/(\r?\n[ \t]*\r?\n)/).map((chunk, index) => (index % 2 === 1 ? chunk : normalizeCJKBoldInParagraph(chunk))).join(''))
    plain = []
  }

  for (const line of lines) {
    const fence = /^\s*(`{3,}|~{3,})/.exec(line)?.[1]
    if (!fenceChar && fence) {
      flushPlain()
      fenceChar = fence[0]!
      fenceLen = fence.length
      parts.push(line)
      continue
    }
    if (fenceChar) {
      parts.push(line)
      const close = /^\s*(`{3,}|~{3,})\s*$/.exec(line)?.[1]
      if (close && close[0] === fenceChar && close.length >= fenceLen) {
        fenceChar = ''
        fenceLen = 0
      }
      continue
    }
    plain.push(line)
  }
  flushPlain()
  return parts.join('\n')
}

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

function decorateOptionLabels(paragraph: HTMLElement): void {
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

function wrapTextMatches(scope: HTMLElement, pattern: RegExp, classFor: (match: string) => string): void {
  const walker = document.createTreeWalker(scope, NodeFilter.SHOW_TEXT)
  const nodes: Text[] = []
  while (walker.nextNode()) {
    const node = walker.currentNode as Text
    const parent = node.parentElement
    if (!parent || parent.closest('pre, code, a')) continue
    nodes.push(node)
  }
  for (const node of nodes) {
    const text = node.nodeValue || ''
    const matches = Array.from(text.matchAll(pattern))
    if (!matches.length) continue
    const fragment = document.createDocumentFragment()
    let cursor = 0
    for (const match of matches) {
      const index = match.index ?? 0
      if (index > cursor) fragment.append(document.createTextNode(text.slice(cursor, index)))
      const span = document.createElement('span')
      span.className = classFor(match[0])
      span.textContent = match[0]
      fragment.append(span)
      cursor = index + match[0].length
    }
    if (cursor < text.length) fragment.append(document.createTextNode(text.slice(cursor)))
    node.replaceWith(fragment)
  }
}

function decorateVerdicts(block: HTMLElement): void {
  const match = VERDICT_ROW_RE.exec((block.textContent || '').trimStart())
  if (!match) return
  const verdict = match[1] === '错误' ? 'incorrect' : 'correct'
  block.dataset.verdict = verdict
  const item = block.closest('li')
  if (item) item.dataset.verdict = verdict
  wrapTextMatches(block, VERDICT_WORD_RE, word => word === '错误' ? 'ai-verdict-wrong' : 'ai-verdict-correct')
}

export function renderAIAnswer(source: string): string {
  const template = document.createElement('template')
  template.innerHTML = renderMarkdown(normalizeCJKBoldMarkdown(formatAIMathMarkdown(source)))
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
    decorateVerdicts(paragraph)
  })
  template.content.querySelectorAll<HTMLLIElement>('li').forEach(item => {
    if (item.querySelector(':scope > p, :scope > ul, :scope > ol')) return
    decorateOptionLabels(item)
    decorateVerdicts(item)
  })
  template.content.querySelectorAll<HTMLElement>('h1, h2, h3, h4, p.ai-lead-heading, strong.ai-lead-heading-inline').forEach(element => {
    wrapTextMatches(element, ANSWER_LABEL_RE, label => label === '错误答案' ? 'ai-verdict-wrong' : 'ai-verdict-correct')
  })
  return template.innerHTML
}
