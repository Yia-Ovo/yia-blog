// 将 AI 回答中的 LaTeX 公式（$$...$$、$...$、\[...\]、\(...\)）转为清晰可读的排版文本，
// 跳过代码块与行内代码，并做 HTML 转义后再交由 marked + DOMPurify 渲染。

const MATH_WORD_COMMANDS: Record<string, string> = {
  displaystyle: '',
  textstyle: '',
  scriptstyle: '',
  longrightarrow: '→',
  longleftarrow: '←',
  Longleftrightarrow: '⇔',
  leftrightarrow: '↔',
  Leftrightarrow: '⇔',
  Rightarrow: '⇒',
  Leftarrow: '⇐',
  rightarrow: '→',
  leftarrow: '←',
  implies: '⇒',
  iff: '⇔',
  subseteq: '⊆',
  supseteq: '⊇',
  subset: '⊂',
  supset: '⊃',
  emptyset: '∅',
  varnothing: '∅',
  notin: '∉',
  forall: '∀',
  exists: '∃',
  partial: '∂',
  nabla: '∇',
  infty: '∞',
  approx: '≈',
  equiv: '≡',
  propto: '∝',
  cdots: '…',
  ldots: '…',
  dots: '…',
  times: '×',
  cdot: '·',
  div: '÷',
  leq: '≤',
  geq: '≥',
  neq: '≠',
  le: '≤',
  ge: '≥',
  ne: '≠',
  pm: '±',
  mp: '∓',
  to: '→',
  in: '∈',
  cup: '∪',
  cap: '∩',
  land: '∧',
  lor: '∨',
  neg: '¬',
  sim: '~',
  langle: '⟨',
  rangle: '⟩',
  lfloor: '⌊',
  rfloor: '⌋',
  lceil: '⌈',
  rceil: '⌉',
  left: '',
  right: '',
  qquad: '  ',
  quad: ' ',
  alpha: 'α',
  beta: 'β',
  gamma: 'γ',
  delta: 'δ',
  epsilon: 'ε',
  varepsilon: 'ε',
  theta: 'θ',
  lambda: 'λ',
  mu: 'μ',
  pi: 'π',
  rho: 'ρ',
  sigma: 'σ',
  tau: 'τ',
  phi: 'φ',
  omega: 'ω',
  Gamma: 'Γ',
  Delta: 'Δ',
  Theta: 'Θ',
  Lambda: 'Λ',
  Pi: 'Π',
  Sigma: 'Σ',
  Phi: 'Φ',
  Psi: 'Ψ',
  Omega: 'Ω',
  sum: '∑',
  prod: '∏',
  int: '∫',
  log: 'log',
  ln: 'ln',
  exp: 'exp',
  lim: 'lim',
  max: 'max',
  min: 'min',
  arg: 'arg',
  sin: 'sin',
  cos: 'cos',
  tan: 'tan',
  mod: 'mod',
  Pr: 'Pr',
}

const MATH_SYMBOL_REPLACERS: readonly [string, string][] = [
  ['\\,', ' '],
  ['\\;', ' '],
  ['\\:', ' '],
  ['\\!', ''],
  ['\\ ', ' '],
  ['\\%', '%'],
  ['\\_', '_'],
  ['\\&', '&'],
  ['\\{', '\uE001'],
  ['\\}', '\uE002'],
]

const UNWRAP_COMMANDS = [
  '\\operatorname',
  '\\textbf',
  '\\textit',
  '\\textrm',
  '\\texttt',
  '\\mathbf',
  '\\mathrm',
  '\\mathit',
  '\\mathsf',
  '\\mathcal',
  '\\mathbb',
  '\\overline',
  '\\underline',
  '\\widehat',
  '\\widetilde',
  '\\boxed',
  '\\text',
  '\\hat',
  '\\bar',
  '\\vec',
  '\\tilde',
]

const FRAC_COMMANDS = ['\\dfrac', '\\tfrac', '\\frac']

function readBraceGroup(s: string, startPos: number): { content: string; next: number } | null {
  let pos = startPos
  while (pos < s.length && (s[pos] === ' ' || s[pos] === '\t')) pos++
  if (pos >= s.length || s[pos] !== '{') return null
  let depth = 0
  const bodyStart = pos + 1
  for (let i = pos; i < s.length; i++) {
    if (s[i] === '\\' && i + 1 < s.length) { i++; continue }
    if (s[i] === '{') depth++
    else if (s[i] === '}') {
      depth--
      if (depth === 0) return { content: s.slice(bodyStart, i), next: i + 1 }
    }
  }
  return null
}

function isCommandBoundary(s: string, end: number): boolean {
  if (end >= s.length) return true
  const ch = s[end]!
  return !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z'))
}

function needsParens(expr: string): boolean {
  const t = expr.trim()
  if (!t) return false
  if (t.startsWith('(') && t.endsWith(')')) {
    let depth = 0
    let balancedOuter = true
    for (let i = 0; i < t.length; i++) {
      if (t[i] === '(') depth++
      else if (t[i] === ')') {
        depth--
        if (depth === 0 && i < t.length - 1) { balancedOuter = false; break }
      }
    }
    if (balancedOuter) return false
  }
  let depth = 0
  for (const ch of t) {
    if (ch === '(' || ch === '[' || ch === '{') depth++
    else if (ch === ')' || ch === ']' || ch === '}') depth = Math.max(0, depth - 1)
    else if (depth === 0 && (ch === '+' || ch === '-' || ch === '×' || ch === '÷' || ch === '/' || ch === ' ')) return true
  }
  return false
}

const wrapPart = (expr: string) => {
  const t = expr.trim()
  return needsParens(t) ? `(${t})` : t
}

function unwrapFormatting(input: string): string {
  let s = input
  for (;;) {
    let changed = false
    for (const cmd of UNWRAP_COMMANDS) {
      let idx = 0
      while (idx < s.length) {
        const pos = s.indexOf(cmd, idx)
        if (pos < 0) break
        const end = pos + cmd.length
        if (!isCommandBoundary(s, end)) { idx = end; continue }
        const grp = readBraceGroup(s, end)
        if (!grp) { idx = end; continue }
        s = s.slice(0, pos) + grp.content + s.slice(grp.next)
        changed = true
        break
      }
      if (changed) break
    }
    if (!changed) return s
  }
}

function expandFractions(input: string): string {
  let s = input
  for (;;) {
    let changed = false
    for (const cmd of FRAC_COMMANDS) {
      let idx = 0
      while (idx < s.length) {
        const pos = s.indexOf(cmd, idx)
        if (pos < 0) break
        const end = pos + cmd.length
        if (!isCommandBoundary(s, end)) { idx = end; continue }
        const num = readBraceGroup(s, end)
        const den = num ? readBraceGroup(s, num.next) : null
        if (!num || !den) { idx = end; continue }
        const piece = `${wrapPart(prettifyLatex(num.content))} / ${wrapPart(prettifyLatex(den.content))}`
        s = s.slice(0, pos) + piece + s.slice(den.next)
        changed = true
        break
      }
      if (changed) break
    }
    if (!changed) return s
  }
}

function expandRoots(input: string): string {
  let s = input
  const cmd = '\\sqrt'
  let idx = 0
  while (idx < s.length) {
    const pos = s.indexOf(cmd, idx)
    if (pos < 0) return s
    const end = pos + cmd.length
    if (!isCommandBoundary(s, end)) {
      idx = end
      continue
    }
    let cursor = end
    let prefix = '√'
    if (s[cursor] === '[') {
      const close = s.indexOf(']', cursor)
      if (close > cursor) {
        const deg = s.slice(cursor + 1, close).trim()
        if (deg) prefix = `${deg}√`
        cursor = close + 1
      }
    }
    const grp = readBraceGroup(s, cursor)
    if (!grp) {
      s = s.slice(0, pos) + '√' + s.slice(end)
      idx = pos + 1
      continue
    }
    const body = prettifyLatex(grp.content)
    const replacement = prefix + (needsParens(body) ? `(${body})` : body)
    s = s.slice(0, pos) + replacement + s.slice(grp.next)
    idx = pos + replacement.length
  }
  return s
}

function formatScripts(s: string): string {
  let out = ''
  for (let i = 0; i < s.length; i++) {
    const ch = s[i]!
    if ((ch === '^' || ch === '_') && i + 1 < s.length) {
      if (s[i + 1] === '{') {
        const grp = readBraceGroup(s, i + 1)
        if (grp) {
          const clean = prettifyLatex(grp.content).trim()
          if (ch === '^' && clean === '2') out += '²'
          else if (ch === '^' && clean === '3') out += '³'
          else if (needsParens(clean)) out += `${ch}(${clean})`
          else out += `${ch}${clean}`
          i = grp.next - 1
          continue
        }
      } else if (ch === '^' && (s[i + 1] === '2' || s[i + 1] === '3') && (i + 2 >= s.length || s[i + 2]! < '0' || s[i + 2]! > '9')) {
        out += s[i + 1] === '2' ? '²' : '³'
        i++
        continue
      }
    }
    out += ch
  }
  return out
}

export function prettifyLatex(expr: string): string {
  let s = expr.trim()
  s = unwrapFormatting(s)
  s = expandFractions(s)
  s = expandRoots(s)
  s = formatScripts(s)
  for (const [from, to] of MATH_SYMBOL_REPLACERS) {
    if (s.includes(from)) s = s.split(from).join(to)
  }
  s = s.replace(/\\([a-zA-Z]+)(?![a-zA-Z])/g, (_full, name: string) => (
    Object.prototype.hasOwnProperty.call(MATH_WORD_COMMANDS, name) ? MATH_WORD_COMMANDS[name]! : name
  ))
  s = s.replace(/[{}]/g, '').replace(/\uE001/g, '{').replace(/\uE002/g, '}').replace(/[ \t]{2,}/g, ' ')
  return s.trim()
}

function escapeHTML(text: string): string {
  return text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
}

// 行内公式嵌入 <span> 后仍会经过 marked 行内解析，转义 Markdown 修饰符防止 a_1 + b_2 被拆成 <em>。
function escapeInlineMathHTML(text: string): string {
  return escapeHTML(text)
    .replace(/_/g, '&#95;')
    .replace(/\*/g, '&#42;')
    .replace(/~/g, '&#126;')
    .replace(/`/g, '&#96;')
    .replace(/\[/g, '&#91;')
    .replace(/\]/g, '&#93;')
}

function looksLikeInlineMath(expr: string): boolean {
  const t = expr.trim()
  if (!t || t !== expr) return false
  // 排除 "$5 and $10" 这类纯货币文字。
  if (/^\d[\d,.]*\s+[a-zA-Z\u4e00-\u9fff]/.test(t)) return false
  return /[\\^_=+\-×÷/<>()]/.test(t) || /^[a-zA-Z](?:[0-9]|_[a-zA-Z0-9]+)?$/.test(t)
}

function transformMathInTextSegment(segment: string): string {
  let out = segment
  // 1. 块级公式：$$...$$ 与 \[...\]（支持单行与多行）。
  out = out.replace(/\$\$([\s\S]+?)\$\$/g, (full, body: string) => {
    const lines = body.split(/\r?\n/).map(line => line.trim()).filter(Boolean)
    if (!lines.length) return full
    return `\n\n<div class="ai-math-block">${lines.map(line => escapeHTML(prettifyLatex(line))).join('<br />')}</div>\n\n`
  })
  out = out.replace(/\\\[([\s\S]+?)\\\]/g, (full, body: string) => {
    const lines = body.split(/\r?\n/).map(line => line.trim()).filter(Boolean)
    if (!lines.length) return full
    return `\n\n<div class="ai-math-block">${lines.map(line => escapeHTML(prettifyLatex(line))).join('<br />')}</div>\n\n`
  })
  // 2. 行内公式：\(...\) 与 $...$。
  out = out.replace(/\\\(([^\n]+?)\\\)/g, (_full, body: string) => `<span class="ai-math">${escapeInlineMathHTML(prettifyLatex(body))}</span>`)
  out = out.replace(/(^|[^\\$])\$([^$\n]+?)\$/g, (full, lead: string, body: string) => {
    if (!looksLikeInlineMath(body)) return full
    return `${lead}<span class="ai-math">${escapeInlineMathHTML(prettifyLatex(body))}</span>`
  })
  return out
}

// 仅处理代码块和行内代码之外的正文段落，避免改写源码示例里的 $ 与反斜杠。
export function formatAIMathMarkdown(source: string): string {
  if (!source || (!source.includes('$') && !source.includes('\\[') && !source.includes('\\('))) return source
  const lines = source.split('\n')
  const parts: string[] = []
  let plain: string[] = []
  let fenceChar = ''
  let fenceLen = 0

  const flushPlain = () => {
    if (!plain.length) return
    const text = plain.join('\n')
    // 跳过行内反引号代码片段。
    const rendered = text.replace(/(`+)([\s\S]*?)\1|([^`]+)/g, (chunk, ticks: string | undefined, _code: string | undefined, normal: string | undefined) => {
      if (ticks) return chunk
      return normal ? transformMathInTextSegment(normal) : chunk
    })
    parts.push(rendered)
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
