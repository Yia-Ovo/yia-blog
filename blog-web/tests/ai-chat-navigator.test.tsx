import { createRef, StrictMode } from 'react'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIChatNavigator from '../src/components/AIChatNavigator'
import { buildOutlineScrollIndex, extractChatOutline, locateOutlineScrollState } from '../src/lib/aiOutline'
import { setLocale } from '../src/i18n'

let mobile = false
beforeEach(() => {
  vi.useFakeTimers(); mobile = false; setLocale('zh-CN')
  vi.stubGlobal('matchMedia', vi.fn((query: string) => ({ matches: query.includes('max-width') && mobile, media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  vi.stubGlobal('requestAnimationFrame', (callback: FrameRequestCallback) => window.setTimeout(() => callback(performance.now()), 0))
  vi.stubGlobal('cancelAnimationFrame', (id: number) => window.clearTimeout(id))
  vi.spyOn(HTMLElement.prototype, 'getClientRects').mockReturnValue([{ width: 20, height: 20 }] as unknown as DOMRectList)
})
afterEach(() => { cleanup(); document.body.replaceChildren(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })
function fixture(count: number) {
  const chat = document.createElement('div'), toolbar = document.createElement('div'), pane = document.createElement('div'), content = document.createElement('div')
  chat.className = 'ai-chat'; pane.className = 'ai-messages'
  pane.append(content); chat.append(toolbar, pane); document.body.append(chat)
  Object.defineProperties(pane, { clientHeight: { configurable: true, value: 400 }, scrollHeight: { configurable: true, value: count * 200 + 600 } })
  const paneRect = vi.spyOn(pane, 'getBoundingClientRect').mockReturnValue({ top: 0, height: 400 } as DOMRect)
  const articleRects = Array.from({ length: count }, (_, index) => {
    const user = document.createElement('article'), paragraph = document.createElement('p')
    user.className = 'ai-message ai-message-user'; paragraph.textContent = '提问 ' + (index + 1); user.append(paragraph); content.append(user)
    return vi.spyOn(user, 'getBoundingClientRect').mockImplementation(() => ({ top: index * 200 - pane.scrollTop, height: 40 } as DOMRect))
  })
  const scroll = vi.fn((options: ScrollToOptions) => { pane.scrollTop = options.top || 0; pane.dispatchEvent(new Event('scroll')) })
  Object.defineProperty(pane, 'scrollTo', { configurable: true, value: scroll })
  const paneRef = createRef<HTMLDivElement>(), contentRef = createRef<HTMLDivElement>(), toolbarRef = createRef<HTMLDivElement>()
  paneRef.current = pane; contentRef.current = content; toolbarRef.current = toolbar
  return { chat, toolbar, pane, content, paneRef, contentRef, toolbarRef, paneRect, articleRects, scroll }
}
async function flush() { await act(async () => { vi.runOnlyPendingTimers() }); await act(async () => { vi.runOnlyPendingTimers() }) }
it('aggregates eighty desktop turns and opens the complete last group on click', async () => {
  const f = fixture(80), manual = vi.fn()
  const { container } = render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="eighty" showLatest={false} onJumpLatest={vi.fn()} onManualScroll={manual} />)
  await flush()
  const ticks = container.querySelectorAll<HTMLButtonElement>('.ai-outline-tick'), last = ticks[ticks.length - 1]!
  expect(ticks).toHaveLength(32); expect(last.getAttribute('aria-label')).toContain('80')
  expect(container.querySelector('.ai-outline-mobile-trigger')).toBeNull()
  expect(container.querySelector('.ai-outline-panel')).toBeNull()
  fireEvent.click(last); await flush()
  expect(container.querySelectorAll('.ai-outline-item')).toHaveLength(80)
  fireEvent.click(container.querySelector<HTMLButtonElement>('[data-outline-target="ai-outline-t-80"]')!); await flush()
  expect(manual).toHaveBeenCalledOnce(); expect(f.scroll).toHaveBeenCalledWith({ top: 15788, behavior: 'smooth' })
  expect(container.querySelector('.ai-outline-panel')).toBeNull(); expect(document.activeElement).toBe(last)
})
it('reuses geometry under StrictMode and detects same-length original text changes', async () => {
  const f = fixture(3)
  const { container } = render(<StrictMode><AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="three" showLatest={false} onJumpLatest={vi.fn()} /></StrictMode>)
  await flush(); f.paneRect.mockClear(); f.articleRects.forEach(mock => mock.mockClear())
  for (const top of [50, 100, 150]) { f.pane.scrollTop = top; fireEvent.scroll(f.pane); await flush() }
  expect(f.paneRect).not.toHaveBeenCalled(); expect(f.articleRects.every(mock => !mock.mock.calls.length)).toBe(true)
  fireEvent.click(container.querySelectorAll<HTMLButtonElement>('.ai-outline-tick')[1]!); await flush()
  expect(f.scroll).toHaveBeenCalledWith({ top: 188, behavior: 'smooth' }); expect(container.querySelector('.ai-outline-panel')).toBeNull()
  fireEvent(window, new Event('resize')); await flush(); expect(f.articleRects.some(mock => mock.mock.calls.length)).toBe(true)
  await act(async () => { f.content.querySelector('p')!.textContent = '改题 1'; await Promise.resolve() }); await flush()
  expect(container.querySelector('.ai-outline-tick')?.getAttribute('aria-label')).toContain('改题 1')
})
it('previews one desktop question and reply on hover without moving focus or opening a scrolling directory', async () => {
  const f = fixture(80)
  const originalQuestion = '第一轮完整提问：需要核验的原文细节与后续决定。'.repeat(3)
  f.content.querySelector('p')!.textContent = originalQuestion
  const answer = document.createElement('article'); answer.className = 'ai-message ai-message-assistant'
  answer.innerHTML = '<div class="ai-answer"><p>第一轮回复的完整开头，不是生成摘要。</p></div>'
  f.content.firstElementChild!.after(answer)
  const { container } = render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="hover" showLatest={false} onJumpLatest={vi.fn()} />)
  await flush()
  const shell = container.querySelector('.ai-outline-shell')!
  const input = document.createElement('input'); document.body.append(input); input.focus()
  fireEvent.mouseEnter(shell); await flush()
  fireEvent.mouseEnter(container.querySelector('.ai-outline-tick')!); await flush()
  expect(container.querySelector('.ai-outline-preview')?.textContent).toContain(originalQuestion)
  expect(container.querySelector('.ai-outline-preview')?.textContent).toContain('第一轮回复的完整开头')
  expect(container.querySelector('.ai-outline-panel')).toBeNull()
  expect(document.activeElement).toBe(input)
  fireEvent.mouseLeave(shell)
  await act(async () => vi.advanceTimersByTime(150))
  expect(container.querySelector('.ai-outline-preview')).not.toBeNull()
  fireEvent.mouseEnter(shell)
  await act(async () => vi.advanceTimersByTime(300))
  expect(container.querySelector('.ai-outline-preview')).not.toBeNull()
  fireEvent.mouseLeave(shell); await flush()
  expect(container.querySelector('.ai-outline-preview')).toBeNull()
  expect(container.querySelectorAll('.ai-outline-tick')).toHaveLength(32)
})
it('keeps a pinned desktop directory open and returns keyboard focus without reopening it', async () => {
  const f = fixture(3)
  const { container } = render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="keyboard" showLatest={false} onJumpLatest={vi.fn()} />)
  await flush()
  const shell = container.querySelector('.ai-outline-shell')!, tick = container.querySelector<HTMLButtonElement>('.ai-outline-tick')!
  await act(async () => tick.focus()); await flush()
  expect(container.querySelector('.ai-outline-preview')).not.toBeNull()
  expect(tick.getAttribute('aria-describedby')).toBe(container.querySelector('.ai-outline-preview')!.id)
  fireEvent.keyDown(tick, { key: 'ArrowRight' }); await flush()
  expect(container.querySelector('.ai-outline-panel')).not.toBeNull()
  expect(container.querySelector('.ai-outline-panel')!.contains(document.activeElement)).toBe(true)
  fireEvent.click(container.querySelector<HTMLButtonElement>('.ai-outline-pin')!)
  fireEvent.mouseLeave(shell); await flush()
  expect(container.querySelector('.ai-outline-panel')).not.toBeNull()
  fireEvent.click(container.querySelector<HTMLButtonElement>('.ai-outline-close')!); await flush()
  expect(container.querySelector('.ai-outline-panel')).toBeNull()
  expect(container.querySelector('.ai-outline-preview')).toBeNull()
  expect(document.activeElement).toBe(tick)
})
it('docks the mobile directory and restores focus without opening an input', async () => {
  mobile = true
  const f = fixture(80), { container } = render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} mobileToolbarRef={f.toolbarRef} contentKey="phone" showLatest onJumpLatest={vi.fn()} />)
  await flush()
  expect(container.querySelector('.ai-outline-rail')).toBeNull()
  const trigger = f.toolbar.querySelector<HTMLButtonElement>('.ai-outline-mobile-trigger')!
  expect(trigger.textContent).toBe('目录'); expect(trigger.dataset.docked).toBe('true')
  fireEvent.click(trigger); await flush()
  expect(screen.getByRole('dialog', { name: '对话目录' })).toBeTruthy(); expect(f.chat.inert).toBe(true)
  fireEvent.click(screen.getByRole('button', { name: '关闭对话目录' })); await flush()
  expect(screen.queryByRole('dialog', { name: '对话目录' })).toBeNull(); expect(f.chat.inert).toBe(false); expect(document.activeElement).toBe(trigger)
})
it('locates position from cached anchors without further DOM measurement', () => {
  const f = fixture(80), turns = extractChatOutline(f.content, '提问'), anchors = buildOutlineScrollIndex(f.pane, turns)
  f.paneRect.mockClear(); f.articleRects.forEach(mock => mock.mockClear())
  expect(locateOutlineScrollState(anchors, 0, turns[0]!.id).activeTurnId).toBe('ai-outline-t-1')
  expect(locateOutlineScrollState(anchors, 10000, turns[0]!.id).activeTurnId).toBe('ai-outline-t-51')
  expect(locateOutlineScrollState(anchors, 20000, turns[0]!.id).activeTurnId).toBe('ai-outline-t-80')
  expect(f.paneRect).not.toHaveBeenCalled(); expect(f.articleRects.every(mock => !mock.mock.calls.length)).toBe(true)
})
