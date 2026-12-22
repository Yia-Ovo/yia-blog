import { expect, it } from 'vitest'
import { formatAIMathMarkdown, prettifyLatex } from '../src/lib/aiMath'
import { renderMarkdown } from '../src/lib/markdown'

it('prettifies LaTeX fractions, wrappers, roots, scripts, and symbols without backslashes', () => {
  expect(prettifyLatex('\\text{F1} = \\frac{2 \\times P \\times R}{P + R}')).toBe('F1 = (2 × P × R) / (P + R)')
  expect(prettifyLatex('\\text{F1} = \\frac{2 \\times 0.80 \\times 0.20}{0.80 + 0.20} = \\frac{0.32}{1.00} = \\mathbf{0.32}')).toBe(
    'F1 = (2 × 0.80 × 0.20) / (0.80 + 0.20) = 0.32 / 1.00 = 0.32',
  )
  expect(prettifyLatex('(0.80 + 0.20) \\div 2 = 0.50')).toBe('(0.80 + 0.20) ÷ 2 = 0.50')
  expect(prettifyLatex('\\sqrt{a^2 + b^2} \\leq c')).toBe('√(a² + b²) ≤ c')
  expect(prettifyLatex('O(n \\log n)')).toBe('O(n log n)')
  expect(prettifyLatex('\\left(x \\in S\\right) \\land \\neg y + \\int_0^1 f(t) dt')).toBe('(x ∈ S) ∧ ¬ y + ∫_0^1 f(t) dt')
  expect(prettifyLatex('A = \\{1, 2, 3\\}')).toBe('A = {1, 2, 3}')
})

it('formats block and inline math while protecting code blocks, inline code, currency, subscripts, and HTML safety', () => {
  const src = [
    '公式：',
    '$$\\text{F1} = \\frac{2 \\times P \\times R}{P + R}$$',
    '算术平均数 $(0.80 + 0.20) \\div 2 = 0.50$，下标 $a_1 + b_2 = c_3$，价格从 $5 涨到 $10。',
    '行内代码 `$\\frac{1}{2}$` 保持原样。',
    '```go',
    'const s = "$$\\frac{1}{2}$$"',
    '```',
    '安全校验：$<img src=x onerror=alert(1)> + 1$',
  ].join('\n')

  const html = renderMarkdown(formatAIMathMarkdown(src))
  expect(html).toContain('<div class="ai-math-block">F1 = (2 × P × R) / (P + R)</div>')
  expect(html).toContain('<span class="ai-math">(0.80 + 0.20) ÷ 2 = 0.50</span>')
  expect(html).toContain('<span class="ai-math">a_1 + b_2 = c_3</span>')
  expect(html).not.toContain('<em>')
  expect(html).toContain('价格从 $5 涨到 $10')
  expect(html).toContain('<code>$\\frac{1}{2}$</code>')
  expect(html).toContain('const s = "$$\\frac{1}{2}$$"')
  expect(html).not.toContain('<img')
  expect(html).toContain('&lt;img src=x onerror=alert(1)&gt; + 1')
})
