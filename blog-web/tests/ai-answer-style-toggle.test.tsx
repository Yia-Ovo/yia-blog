import '../src/i18n/ai'
import { readFileSync } from 'node:fs'
import { act, cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIAnswerStyleToggle from '../src/components/AIAnswerStyleToggle'
import { setLocale } from '../src/i18n'

const originalAnimate = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'animate')
let reduced = false
let motions: { cancel: ReturnType<typeof vi.fn> }[]
beforeEach(() => {
  setLocale('zh-CN'); window.localStorage.removeItem('yia-ai-answer-style'); reduced = false; motions = []
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: query.includes('prefers-reduced-motion') && reduced }))
  Object.defineProperty(HTMLElement.prototype, 'animate', { configurable: true, value: vi.fn(() => {
    const motion = { cancel: vi.fn() }; motions.push(motion); return motion
  }) })
})
afterEach(() => {
  cleanup(); window.localStorage.removeItem('yia-ai-answer-style'); vi.unstubAllGlobals()
  if (originalAnimate) Object.defineProperty(HTMLElement.prototype, 'animate', originalAnimate)
  else Reflect.deleteProperty(HTMLElement.prototype, 'animate')
})

function Chat({ project = false }: { project?: boolean }) {
  return <div className={`ai-chat${project ? ' ai-project-link-chat' : ''}`}>
    <div className="ai-messages"><div className="ai-message-content"><p>完整原文 <strong>原来的重点</strong></p></div></div>
    <textarea defaultValue="未发送草稿" /><AIAnswerStyleToggle />
  </div>
}

it('restores white preference and switches both web and project displays without changing original text or draft', () => {
  window.localStorage.setItem('yia-ai-answer-style', 'clean')
  const { container } = render(<><Chat /><Chat project /></>)
  const chats = container.querySelectorAll<HTMLElement>('.ai-chat')
  expect(Array.from(chats, chat => chat.dataset.answerStyle)).toEqual(['clean', 'clean'])
  const text = container.querySelector('.ai-message-content')!, draft = container.querySelector('textarea')!
  const pane = container.querySelector<HTMLElement>('.ai-messages')!; pane.scrollTop = 420
  fireEvent.click(container.querySelector<HTMLButtonElement>('.ai-style-toggle')!)
  expect(Array.from(chats, chat => chat.dataset.answerStyle)).toEqual(['vivid', 'vivid'])
  expect(window.localStorage.getItem('yia-ai-answer-style')).toBe('vivid')
  expect(container.querySelector('.ai-message-content')).toBe(text)
  expect(text.textContent).toBe('完整原文 原来的重点'); expect(draft.value).toBe('未发送草稿'); expect(pane.scrollTop).toBe(420)
  expect(motions).toHaveLength(0)
})

it('switches in both directions without moving, fading or rotating the content', () => {
  const { container, unmount } = render(<Chat />)
  const button = container.querySelector<HTMLButtonElement>('.ai-style-toggle')!
  fireEvent.click(button)
  expect(container.querySelector<HTMLElement>('.ai-chat')!.dataset.answerStyle).toBe('clean')
  const originalContent = container.querySelector('.ai-message-content')
  fireEvent.click(button)
  expect(container.querySelector<HTMLElement>('.ai-chat')!.dataset.answerStyle).toBe('vivid')
  expect(container.querySelector('.ai-message-content')).toBe(originalContent)
  expect(motions).toHaveLength(0)
  unmount()
})

it('respects reduced motion while keeping the white style switch available', () => {
  reduced = true
  const { container } = render(<Chat />)
  fireEvent.click(container.querySelector<HTMLButtonElement>('.ai-style-toggle')!)
  expect(container.querySelector<HTMLElement>('.ai-chat')!.dataset.answerStyle).toBe('clean')
  expect(motions).toHaveLength(0)
})

it('synchronizes browser storage events and exposes the current white switch state', () => {
  const { container } = render(<Chat project />)
  act(() => window.dispatchEvent(new StorageEvent('storage', { key: 'yia-ai-answer-style', newValue: 'clean' })))
  expect(container.querySelector<HTMLElement>('.ai-chat')!.dataset.answerStyle).toBe('clean')
  expect(container.querySelector('.ai-style-toggle')!.getAttribute('aria-pressed')).toBe('true')
  expect(container.querySelector('.ai-style-toggle')!.getAttribute('aria-label')).toBe('切换为冰青微光排版')
})

it('keeps the style dot breathing while switching between the two answer styles', () => {
  const styleCss = readFileSync('src/components/ai-answer-style.css', 'utf8')
  const baseCss = readFileSync('src/views/ai.css', 'utf8')
  expect(styleCss).not.toMatch(/\.ai-style-dot\s*\{[^}]*\banimation:\s*none/)
  expect(baseCss).toContain('animation: ai-dot-breathe-teal 3.6s ease-in-out infinite')
  expect(baseCss).toContain('animation-name: ai-dot-breathe-white')
  expect(baseCss).toContain('.ai-style-toggle[aria-pressed="true"] .ai-style-dot { animation: none; transition: none; }')
})
