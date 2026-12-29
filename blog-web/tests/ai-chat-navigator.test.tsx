import { createRef, StrictMode, useLayoutEffect } from 'react'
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
function outlineViewport(count: number, scale = 1) {
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockImplementation(function (this: Element) { return this.classList.contains('ai-outline-list') ? 160 : 0 })
  vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockImplementation(function (this: Element) { return this.classList.contains('ai-outline-list') ? count * 32 : 0 })
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    if (this.classList.contains('ai-outline-list')) return { top: 100, bottom: 100 + 160 * scale, height: 160 * scale } as DOMRect
    if (this.classList.contains('ai-outline-item')) {
      const index = Number(this.dataset.outlineTarget!.split('-').at(-1)), list = this.closest('.ai-outline-list')!
      const top = 100 + ((index - 1) * 32 - list.scrollTop) * scale
      return { top, bottom: top + 32 * scale, height: 32 * scale } as DOMRect
    }
    return { top: 0, bottom: 0, height: 0 } as DOMRect
  })
}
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
it('expands the complete desktop directory on hover without taking focus and keeps it open inside', async () => {
  const f = fixture(80)
  const { container } = render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="hover" showLatest={false} onJumpLatest={vi.fn()} />)
  await flush()
  const shell = container.querySelector('.ai-outline-shell')!
  const input = document.createElement('input'); document.body.append(input); input.focus()
  fireEvent.mouseEnter(shell); await flush()
  expect(container.querySelectorAll('.ai-outline-item')).toHaveLength(80)
  expect(document.activeElement).toBe(input)
  fireEvent.mouseLeave(shell)
  await act(async () => vi.advanceTimersByTime(150))
  expect(container.querySelector('.ai-outline-panel')).not.toBeNull()
  fireEvent.mouseEnter(container.querySelector('.ai-outline-panel')!); await flush()
  expect(container.querySelector('.ai-outline-panel')).not.toBeNull()
  fireEvent.mouseLeave(shell); await flush()
  expect(container.querySelector('.ai-outline-panel')).toBeNull()
  expect(container.querySelectorAll('.ai-outline-tick')).toHaveLength(32)
})
it('moves focus when explicitly opening a directory that was already opened by hovering', async () => {
  const f = fixture(3)
  const { container } = render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="explicit-hover" showLatest={false} onJumpLatest={vi.fn()} />)
  await flush()
  fireEvent.mouseEnter(container.querySelector('.ai-outline-shell')!); await flush()
  fireEvent.keyDown(container.querySelector('.ai-outline-tick')!, { key: 'ArrowRight' }); await flush()
  expect(container.querySelector('.ai-outline-panel')!.contains(document.activeElement)).toBe(true)
})
it.each([1, 0.97])('reveals the active last turn inside the directory when hovering its grouped bottom tick at scale %s', async scale => {
  const f = fixture(38); f.pane.scrollTop = 7800; outlineViewport(38, scale)
  const { container } = render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="bottom-hover" showLatest={false} onJumpLatest={vi.fn()} />)
  await flush()
  const input = document.createElement('input'); document.body.append(input); input.focus()
  const ticks = container.querySelectorAll('.ai-outline-tick')
  fireEvent.mouseEnter(ticks[ticks.length - 1]!); await flush()
  const list = container.querySelector<HTMLOListElement>('.ai-outline-list')!, target = list.querySelector<HTMLElement>('[data-outline-target="ai-outline-t-38"]')!
  expect(list.scrollTop).toBeCloseTo(1056)
  expect(target.getBoundingClientRect().top).toBeGreaterThanOrEqual(list.getBoundingClientRect().top)
  expect(target.getBoundingClientRect().bottom).toBeLessThanOrEqual(list.getBoundingClientRect().bottom + 0.01)
  expect(document.activeElement).toBe(input)
  expect(f.pane.scrollTop).toBe(7800); expect(f.scroll).not.toHaveBeenCalled()
})
it('positions the nearest grouped turn on another hover and preserves an explicitly pinned directory position', async () => {
  const f = fixture(80); f.pane.scrollTop = 16000; outlineViewport(80)
  const { container } = render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="group-hover" showLatest={false} onJumpLatest={vi.fn()} />)
  await flush()
  const input = document.createElement('input'); document.body.append(input); input.focus()
  const ticks = container.querySelectorAll('.ai-outline-tick')
  fireEvent.mouseEnter(ticks[ticks.length - 1]!); await flush()
  const list = container.querySelector<HTMLOListElement>('.ai-outline-list')!
  expect(list.scrollTop).toBe(2400)
  fireEvent.mouseLeave(ticks[ticks.length - 1]!, { relatedTarget: ticks[0] })
  fireEvent.mouseEnter(ticks[0]!, { relatedTarget: ticks[ticks.length - 1] }); await flush()
  expect(list.scrollTop).toBe(32)
  fireEvent.mouseEnter(container.querySelector('.ai-outline-panel')!); await flush()
  expect(container.querySelector('.ai-outline-panel[data-state="open"]')).not.toBeNull()
  expect(document.activeElement).toBe(input); expect(f.pane.scrollTop).toBe(16000); expect(f.scroll).not.toHaveBeenCalled()
  fireEvent.click(container.querySelector('.ai-outline-pin')!); await flush()
  list.scrollTop = 77
  fireEvent.mouseEnter(ticks[ticks.length - 1]!); await flush()
  expect(list.scrollTop).toBe(77)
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

it('hides the previous scope before the parent restores the new reading position', async () => {
  const f=fixture(6)
  function Host({ scope, top }: { scope: string; top: number }) {
    useLayoutEffect(() => { f.pane.scrollTop=top }, [scope,top])
    return <AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} scopeKey={scope} contentKey={scope+':ok'} showLatest={false} onJumpLatest={vi.fn()} />
  }
  const {container,rerender}=render(<Host scope="old" top={400} />)
  await flush()
  expect(container.querySelector('.ai-outline-tick[data-active="true"]')?.getAttribute('aria-label')).toContain('#3')
  const input=document.createElement('input'); document.body.append(input); input.focus()
  Array.from(f.content.querySelectorAll('p')).forEach((p,index) => { p.textContent='新原文 '+(index+1) })
  rerender(<Host scope="new" top={1000} />)
  expect(container.querySelector('.ai-outline-shell')).toBeNull()
  expect(f.pane.scrollTop).toBe(1000)
  await flush()
  const tick=container.querySelector('.ai-outline-tick[data-active="true"]')!
  expect(tick.getAttribute('aria-label')).toContain('#6')
  expect(tick.getAttribute('aria-label')).toContain('新原文 6')
  expect(document.activeElement).toBe(input)
})
it('does not reveal old content or a queued scroll frame while the next scope is loading', async () => {
  const f=fixture(6)
  const view=(scope:string,ready:boolean) => <AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} scopeKey={scope} contentReady={ready} contentKey={scope+':'+ready} showLatest={false} onJumpLatest={vi.fn()} />
  const {container,rerender}=render(view('old',true))
  await flush(); fireEvent.scroll(f.pane)
  f.content.dataset.switching='true'
  rerender(view('new',false)); await flush()
  expect(container.querySelector('.ai-outline-shell')).toBeNull()
  expect(container.querySelector('.ai-outline-panel')).toBeNull()
  delete f.content.dataset.switching
  Array.from(f.content.querySelectorAll('p')).forEach((p,index) => { p.textContent='目标会话 '+(index+1) })
  f.pane.scrollTop=800
  rerender(view('new',true)); await flush()
  expect(container.querySelector('.ai-outline-tick[data-active="true"]')?.getAttribute('aria-label')).toContain('目标会话 5')
})
it('also isolates switching DOM content when no explicit readiness prop is supplied', async () => {
  const f=fixture(6)
  const view=(key:string) => <AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey={key} showLatest={false} onJumpLatest={vi.fn()} />
  const {container,rerender}=render(view('same:ok'))
  await flush(); expect(container.querySelector('.ai-outline-shell')).not.toBeNull()
  f.content.dataset.switching='true'; rerender(view('same:sw'))
  expect(container.querySelector('.ai-outline-shell')).toBeNull(); await flush()
  delete f.content.dataset.switching; f.pane.scrollTop=1000; rerender(view('same:ok-next')); await flush()
  expect(container.querySelector('.ai-outline-tick[data-active="true"]')?.getAttribute('aria-label')).toContain('#6')
})
it('reveals a new streaming scope on the first frame without the streaming throttle delay', async () => {
  const f=fixture(6); f.pane.scrollTop=1000
  const {container}=render(<AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} contentKey="new-stream:0" streaming showLatest={false} onJumpLatest={vi.fn()} />)
  expect(container.querySelector('.ai-outline-shell')).toBeNull()
  await act(async () => { vi.advanceTimersByTime(0) })
  expect(container.querySelector('.ai-outline-tick[data-active="true"]')?.getAttribute('aria-label')).toContain('#6')
})
it('closes the old mobile directory and releases its background when changing scope', async () => {
  mobile=true
  const f=fixture(6)
  const view=(scope:string,ready=true) => <AIChatNavigator paneRef={f.paneRef} contentRef={f.contentRef} mobileToolbarRef={f.toolbarRef} scopeKey={scope} contentReady={ready} contentKey={scope} showLatest={false} onJumpLatest={vi.fn()} />
  const {rerender}=render(view('old'))
  await flush(); fireEvent.click(f.toolbar.querySelector('.ai-outline-mobile-trigger')!); await flush()
  expect(screen.queryByRole('dialog',{name:'对话目录'})).not.toBeNull(); expect(f.chat.inert).toBe(true)
  rerender(view('new',false)); await flush()
  expect(screen.queryByRole('dialog',{name:'对话目录'})).toBeNull(); expect(f.chat.inert).toBe(false)
  expect(f.toolbar.querySelector('.ai-outline-mobile-trigger')).toBeNull()
})
