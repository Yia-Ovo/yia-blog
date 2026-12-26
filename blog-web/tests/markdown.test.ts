import { describe, expect, it } from 'vitest'
import { renderMarkdown, safeImageURL } from '../src/lib/markdown'

describe('untrusted Markdown', () => {
  it('keeps full link descriptions in the shared tooltip without native title or executable markup', () => {
    const html = renderMarkdown('[原文](https://example.com "完整来源说明")\n\n<span title="&lt;img onerror=alert(1)&gt;">资料</span>')
    const node = document.createElement('div'); node.innerHTML = html
    expect(node.querySelector('[title]')).toBeNull()
    expect(node.querySelector('a')?.getAttribute('data-tooltip')).toBe('完整来源说明')
    expect(node.querySelector('span')?.getAttribute('data-tooltip')).toBe('<img onerror=alert(1)>')
    expect(node.querySelector('img')).toBeNull()
  })
  it('removes executable HTML, event handlers and page-overlay styles', () => {
    const html = renderMarkdown('<script>alert(1)</script><img src="https://example.com/a.png" onerror="alert(1)"><p style="position:fixed;inset:0">hello</p><iframe src="https://example.com"></iframe>')
    expect(html).toContain('hello')
    expect(html).not.toMatch(/<script|onerror|<iframe|position:fixed/i)
  })

  it('blocks script links and protects external navigation', () => {
    const html = renderMarkdown('[bad](javascript:alert%281%29)\n\n[good](https://example.com)')
    const node = document.createElement('div'); node.innerHTML = html
    expect(node.querySelector('a[href^="javascript:"]')).toBeNull()
    expect(node.querySelector('a[href="https://example.com"]')?.getAttribute('rel')).toBe('noopener noreferrer')
  })

  it('preserves code blocks but refuses non-web image protocols', () => {
    expect(renderMarkdown('```go\nfmt.Println("hello")\n```')).toContain('language-go')
    expect(safeImageURL('javascript:alert(1)')).toBe('')
    expect(safeImageURL('data:image/svg+xml,<svg onload="alert(1)"/>')).toBe('')
    expect(renderMarkdown('![bad](data:image/svg+xml,x)')).not.toContain('<img')
  })
})
