export interface ChatOutlineHeading {
  id: string
  label: string
  level: 2 | 3
}

export interface ChatOutlineTurn {
  id: string
  index: number
  label: string
  headings: ChatOutlineHeading[]
}

/** 悬停时只读当前一轮的前段文字，不改原文或存档，也不扫描全部回答。 */
export function readOutlineHoverPreview(root: HTMLElement | null, turn: ChatOutlineTurn): { title: string; reply: string } {
  const anchor = root?.querySelector<HTMLElement>(`[data-outline-id="${turn.id}"]`)
  const clip = (raw: string, limit: number) => {
    const chars = Array.from(raw.replace(/\s+/g, ' ').trim())
    return chars.length > limit ? chars.slice(0, limit).join('') + '…' : chars.join('')
  }
  const title = anchor?.classList.contains('ai-message-user') ? anchor.querySelector(':scope > p')?.textContent || turn.label : turn.label
  let answer: Element | null = anchor?.classList.contains('ai-message-assistant') ? anchor : anchor?.nextElementSibling || null
  while (answer && !answer.matches('.ai-message-user, .ai-message-assistant')) answer = answer.nextElementSibling
  const reply = answer?.matches('.ai-message-assistant') ? answer.querySelector('.ai-answer, .ai-waiting')?.textContent || '' : ''
  return { title: clip(title, 120), reply: clip(reply, 220) }
}

const MAX_LABEL_CHARS = 36
const MAX_HEADINGS_PER_TURN = 24

function trimLabel(raw: string, fallback: string): string {
  const firstLine = raw
    .split(/\r?\n/)
    .map(line => line.trim())
    .find(Boolean) || ''
  const cleaned = firstLine.replace(/\s+/g, ' ').replace(/^[#>*\-\s]+/, '').trim()
  if (!cleaned) return fallback
  const chars = Array.from(cleaned)
  return chars.length > MAX_LABEL_CHARS ? `${chars.slice(0, MAX_LABEL_CHARS).join('')}…` : cleaned
}

function isExcludedHeading(node: Element, answerRoot: Element): boolean {
  let parent = node.parentElement
  while (parent && parent !== answerRoot) {
    const tag = parent.tagName
    if (tag === 'DETAILS' || tag === 'PRE' || tag === 'BLOCKQUOTE' || tag === 'CODE') return true
    parent = parent.parentElement
  }
  return false
}

function extractAnswerHeadings(answerRoot: Element, turnIndex: number): ChatOutlineHeading[] {
  const headings: ChatOutlineHeading[] = []
  const candidates = answerRoot.querySelectorAll('h2, h3, p.ai-lead-heading, strong.ai-lead-heading-inline')
  const seen = new Set<Element>()
  for (const node of Array.from(candidates)) {
    if (headings.length >= MAX_HEADINGS_PER_TURN) break
    if (seen.has(node) || isExcludedHeading(node, answerRoot)) continue
    seen.add(node)
    const label = trimLabel(node.textContent || '', '')
    if (!label) continue
    const id = `ai-outline-h-${turnIndex}-${headings.length + 1}`
    node.setAttribute('data-outline-id', id)
    const level: 2 | 3 = node.tagName === 'H2' ? 2 : 3
    headings.push({ id, label, level })
  }
  return headings
}

/**
 * 从已渲染的消息 DOM 提取两级对话目录（用户提问为主格，回答内 H2/H3 与独立小标题为子项），
 * 同时把稳定锚点写入 data-outline-id，确保点击目录与 Scroll Spy 与真实元素严格一致。
 */
export function extractChatOutline(root: HTMLElement | null, fallbackPromptLabel: string): ChatOutlineTurn[] {
  if (!root) return []
  const turns: ChatOutlineTurn[] = []
  const messages = root.querySelectorAll<HTMLElement>('article.ai-message')
  for (const message of Array.from(messages)) {
    if (message.classList.contains('ai-message-user')) {
      const index = turns.length + 1
      const id = `ai-outline-t-${index}`
      message.setAttribute('data-outline-id', id)
      const paragraph = message.querySelector<HTMLElement>(':scope > p')
      const attachmentText = message.querySelector<HTMLElement>('.ai-message-attachments figcaption, .ai-text-attachment summary')?.textContent || ''
      const label = trimLabel(paragraph?.textContent || attachmentText, `${fallbackPromptLabel} #${index}`)
      turns.push({ id, index, label, headings: [] })
      continue
    }
    if (message.classList.contains('ai-message-assistant')) {
      const answerRoot = message.querySelector('.ai-answer')
      if (!answerRoot) continue
      if (!turns.length) {
        const index = 1
        const id = `ai-outline-t-${index}`
        message.setAttribute('data-outline-id', id)
        const headings = extractAnswerHeadings(answerRoot, index)
        if (headings.length) {
          turns.push({ id, index, label: headings[0]!.label, headings })
        }
        continue
      }
      const currentTurn = turns[turns.length - 1]!
      const headings = extractAnswerHeadings(answerRoot, currentTurn.index)
      if (headings.length) {
        const offset = currentTurn.headings.length
        for (let i = 0; i < headings.length; i += 1) {
          if (currentTurn.headings.length >= MAX_HEADINGS_PER_TURN) break
          const heading = headings[i]!
          if (offset > 0) {
            const nextId = `ai-outline-h-${currentTurn.index}-${currentTurn.headings.length + 1}`
            const el = answerRoot.querySelector(`[data-outline-id="${heading.id}"]`)
            el?.setAttribute('data-outline-id', nextId)
            currentTurn.headings.push({ ...heading, id: nextId })
          } else {
            currentTurn.headings.push(heading)
          }
        }
      }
    }
  }
  return turns
}

export function getElementTopInPane(pane: HTMLElement, target: HTMLElement, paneRect = pane.getBoundingClientRect()): number {
  const targetRect = target.getBoundingClientRect()
  if (targetRect.height > 0 || targetRect.top !== 0 || paneRect.top !== 0) {
    return pane.scrollTop + (targetRect.top - paneRect.top)
  }
  let top = 0
  let cursor: HTMLElement | null = target
  while (cursor && cursor !== pane) {
    top += cursor.offsetTop
    cursor = cursor.offsetParent as HTMLElement | null
  }
  return top
}

export function scrollElementInPane(pane: HTMLElement, target: HTMLElement, offset = 12, instant = false): void {
  const nextTop = Math.max(0, getElementTopInPane(pane, target) - offset)
  const reduceMotion = instant || Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)').matches)
  if (typeof pane.scrollTo === 'function') {
    pane.scrollTo({ top: nextTop, behavior: reduceMotion ? 'auto' : 'smooth' })
  } else {
    pane.scrollTop = nextTop
  }
}

export interface OutlineScrollState {
  activeTurnId: string
  activeHeadingId: string
}

export interface OutlineScrollAnchor extends OutlineScrollState { top: number }

/** 内容或布局变化时测量一次，滚动复用索引，避免逐轮同步布局。 */
export function buildOutlineScrollIndex(pane: HTMLElement, turns: ChatOutlineTurn[]): OutlineScrollAnchor[] {
  const nodes = new Map<string, HTMLElement>()
  pane.querySelectorAll<HTMLElement>('[data-outline-id]').forEach(node => {
    const id = node.dataset.outlineId
    if (id && !nodes.has(id)) nodes.set(id, node)
  })
  const paneRect = pane.getBoundingClientRect()
  const anchors: OutlineScrollAnchor[] = []
  for (const turn of turns) {
    const turnNode = nodes.get(turn.id)
    if (!turnNode) continue
    anchors.push({ top: getElementTopInPane(pane, turnNode, paneRect), activeTurnId: turn.id, activeHeadingId: '' })
    for (const heading of turn.headings) {
      const node = nodes.get(heading.id)
      if (node) anchors.push({ top: getElementTopInPane(pane, node, paneRect), activeTurnId: turn.id, activeHeadingId: heading.id })
    }
  }
  return anchors.sort((a, b) => a.top - b.top)
}

export function locateOutlineScrollState(anchors: OutlineScrollAnchor[], scrollTop: number, firstTurnId: string): OutlineScrollState {
  const threshold = scrollTop + 56
  let low = 0, high = anchors.length
  while (low < high) {
    const middle = Math.floor((low + high) / 2)
    if (anchors[middle]!.top <= threshold) low = middle + 1
    else high = middle
  }
  const anchor = anchors[low - 1]
  return anchor ? { activeTurnId: anchor.activeTurnId, activeHeadingId: anchor.activeHeadingId } : { activeTurnId: firstTurnId, activeHeadingId: '' }
}

/**
 * 计算当前阅读位置对应的一级轮次与二级标题（用于对话目录 Scroll Spy）。
 */
export function computeOutlineScrollState(pane: HTMLElement, turns: ChatOutlineTurn[]): OutlineScrollState {
  if (!turns.length) {
    return { activeTurnId: '', activeHeadingId: '' }
  }
  const threshold = pane.scrollTop + 56
  let activeTurnId = turns[0]!.id
  let activeHeadingId = ''

  for (const turn of turns) {
    const turnEl = pane.querySelector<HTMLElement>(`[data-outline-id="${turn.id}"]`)
    if (!turnEl) continue
    const turnTop = getElementTopInPane(pane, turnEl)
    if (turnTop <= threshold) {
      activeTurnId = turn.id
      activeHeadingId = ''
    }
    for (const heading of turn.headings) {
      const headingEl = pane.querySelector<HTMLElement>(`[data-outline-id="${heading.id}"]`)
      if (!headingEl) continue
      const headingTop = getElementTopInPane(pane, headingEl)
      if (headingTop <= threshold) {
        activeTurnId = turn.id
        activeHeadingId = heading.id
      }
    }
  }

  return { activeTurnId, activeHeadingId }
}
