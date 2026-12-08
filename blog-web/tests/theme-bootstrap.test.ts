import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import { describe, expect, it, vi } from 'vitest'

const html = readFileSync('index.html', 'utf8')
const bootstrap = html.match(/<script>\s*([\s\S]*?)<\/script>/)?.[1]
if (!bootstrap) throw new Error('Missing theme bootstrap')

describe('theme before React starts', () => {
  it.each([
    ['light', 'light'], ['dark', 'dark'], ['auto', 'dark'], ['', 'dark'], [null, 'dark'],
  ])('normalizes saved %s to %s without writing storage', (saved, expected) => {
    const root = { dataset: {} as Record<string, string> }
    const storage = { getItem: vi.fn(() => saved), setItem: vi.fn() }
    runInNewContext(bootstrap, { document: { documentElement: root }, localStorage: storage })
    expect(root.dataset.theme).toBe(expected)
    expect(storage.getItem).toHaveBeenCalledWith('yia.theme')
    expect(storage.setItem).not.toHaveBeenCalled()
  })

  it('uses the same dark fallback when storage is unavailable', () => {
    const root = { dataset: {} as Record<string, string> }
    runInNewContext(bootstrap, {
      document: { documentElement: root },
      get localStorage() { throw new DOMException('Storage disabled', 'SecurityError') },
    })
    expect(root.dataset.theme).toBe('dark')
  })
})
