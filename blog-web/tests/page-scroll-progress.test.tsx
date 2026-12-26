import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { Link, MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import PageScrollProgress from '../src/components/PageScrollProgress'
import { setLocale } from '../src/i18n'

let container: HTMLDivElement
let root: Root
let height: number
let viewport: number
let top: number
let nextFrame: number
let frames: Map<number, FrameRequestCallback>
let reducedMotion: boolean
let unmounted: boolean
let originalMetrics: Record<string, PropertyDescriptor | undefined>
const observers: { callback: ResizeObserverCallback; observe: ReturnType<typeof vi.fn>; disconnect: ReturnType<typeof vi.fn> }[] = []

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  setLocale('zh-CN')
  height = 1800; viewport = 800; top = 0; nextFrame = 0; reducedMotion = false; unmounted = false
  frames = new Map(); observers.length = 0
  originalMetrics = Object.fromEntries(['scrollHeight', 'clientHeight', 'scrollTop'].map(key => [key, Object.getOwnPropertyDescriptor(document.documentElement, key)]))
  Object.defineProperties(document.documentElement, {
    scrollHeight: { configurable: true, get: () => height },
    clientHeight: { configurable: true, get: () => viewport },
    scrollTop: { configurable: true, get: () => top },
  })
  vi.stubGlobal('requestAnimationFrame', vi.fn((callback: FrameRequestCallback) => { frames.set(++nextFrame, callback); return nextFrame }))
  vi.stubGlobal('cancelAnimationFrame', vi.fn((id: number) => { frames.delete(id) }))
  vi.stubGlobal('ResizeObserver', class {
    observe = vi.fn()
    disconnect = vi.fn()
    constructor(public callback: ResizeObserverCallback) { observers.push(this) }
  })
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: reducedMotion })))
  vi.stubGlobal('scrollTo', vi.fn())
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})

afterEach(async () => {
  if (!unmounted) await act(async () => root.unmount())
  container.remove()
  for (const [key, descriptor] of Object.entries(originalMetrics)) {
    if (descriptor) Object.defineProperty(document.documentElement, key, descriptor)
    else Reflect.deleteProperty(document.documentElement, key)
  }
  vi.unstubAllGlobals(); vi.restoreAllMocks()
})

async function open() {
  await act(async () => root.render(<MemoryRouter><main id="main" tabIndex={-1} /><Link to="/next">下一页</Link><PageScrollProgress /></MemoryRouter>))
}
async function flushFrame() {
  await act(async () => {
    const pending = [...frames.values()]; frames.clear()
    for (const callback of pending) callback(0)
  })
}
const progress = () => container.querySelector<HTMLDivElement>('.page-scroll-progress')!

it('hides progress and the return button when there is no page to scroll', async () => {
  height = viewport; top = 400
  await open(); await flushFrame()
  expect(progress().hidden).toBe(true)
  expect(container.querySelector('.page-back-top')).toBeNull()
})

it('tracks reading position and clamps browser overscroll at both ends', async () => {
  await open()
  for (const [offset, ratio] of [[500, 0.5], [-100, 0], [1300, 1]]) {
    top = offset!
    window.dispatchEvent(new Event('scroll')); await flushFrame()
    expect(progress().hidden).toBe(false)
    expect(progress().style.transform).toBe(`scaleX(${ratio})`)
    expect(Boolean(container.querySelector('.page-back-top'))).toBe(offset! > 300)
  }
})

it('coalesces scroll events while using the latest position for the next frame', async () => {
  await open(); await flushFrame()
  const count = vi.mocked(requestAnimationFrame).mock.calls.length
  top = 100; window.dispatchEvent(new Event('scroll'))
  top = 200; window.dispatchEvent(new Event('scroll'))
  top = 750; window.dispatchEvent(new Event('scroll'))
  expect(requestAnimationFrame).toHaveBeenCalledTimes(count + 1)
  expect(progress().style.transform).toBe('scaleX(0)')
  await flushFrame()
  expect(progress().style.transform).toBe('scaleX(0.75)')
})

it('recalculates after async content changes and viewport resizing', async () => {
  top = 500
  await open(); await flushFrame()
  expect(observers[0]!.observe).toHaveBeenCalledWith(document.body)
  height = 2800
  observers[0]!.callback([], {} as ResizeObserver); await flushFrame()
  expect(progress().style.transform).toBe('scaleX(0.25)')
  viewport = 1800
  window.dispatchEvent(new Event('resize')); await flushFrame()
  expect(progress().style.transform).toBe('scaleX(0.5)')
})

it('reads the restored route position and discards listeners from the previous route', async () => {
  top = 600
  await open(); await flushFrame()
  expect(container.querySelector('.page-back-top')).not.toBeNull()
  top = 0
  await act(async () => container.querySelector<HTMLAnchorElement>('a')!.click())
  await flushFrame()
  expect(observers[0]!.disconnect).toHaveBeenCalledOnce()
  expect(observers).toHaveLength(2)
  expect(progress().style.transform).toBe('scaleX(0)')
  expect(container.querySelector('.page-back-top')).toBeNull()
})

it('cancels a pending frame and disconnects scrolling and sizing when unmounted', async () => {
  await open()
  const pending = nextFrame
  await act(async () => root.unmount()); unmounted = true
  expect(cancelAnimationFrame).toHaveBeenCalledWith(pending)
  expect(observers[0]!.disconnect).toHaveBeenCalledOnce()
  const count = vi.mocked(requestAnimationFrame).mock.calls.length
  window.dispatchEvent(new Event('scroll')); window.dispatchEvent(new Event('resize'))
  expect(requestAnimationFrame).toHaveBeenCalledTimes(count)
  expect(frames.size).toBe(0)
})

it.each([false, true])('returns focus to content and respects reduced motion: %s', async reduce => {
  reducedMotion = reduce; top = 700
  await open(); await flushFrame()
  const button = container.querySelector<HTMLButtonElement>('.page-back-top')!
  button.focus()
  await act(async () => button.click())
  expect(document.activeElement).toBe(container.querySelector('main'))
  expect(matchMedia).toHaveBeenCalledWith('(prefers-reduced-motion: reduce)')
  expect(scrollTo).toHaveBeenCalledWith({ top: 0, behavior: reduce ? 'instant' : 'smooth' })
})

it('tracks the fixed login content instead of the document and returns that content to top', async () => {
  await act(async () => root.render(<MemoryRouter><div className="studio-shell" data-workspace="auth"><main id="main" tabIndex={-1}><div className="page-transition" /></main></div><PageScrollProgress /></MemoryRouter>))
  const main = container.querySelector('main')!
  Object.defineProperties(main, {
    scrollHeight: { configurable: true, get: () => height },
    clientHeight: { configurable: true, get: () => viewport },
    scrollTop: { configurable: true, get: () => top },
  })
  const innerScroll = vi.fn()
  main.scrollTo = innerScroll
  top = 500
  main.dispatchEvent(new Event('scroll')); await flushFrame()
  expect(progress().style.transform).toBe('scaleX(0.5)')
  expect(observers[0]!.observe).toHaveBeenCalledWith(main.querySelector('.page-transition'))
  await act(async () => container.querySelector<HTMLButtonElement>('.page-back-top')!.click())
  expect(innerScroll).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' })
  expect(scrollTo).not.toHaveBeenCalled()
  height = viewport
  observers[0]!.callback([], {} as ResizeObserver); await flushFrame()
  expect(progress().hidden).toBe(true)
})

it('tracks the dashboard body, updates after async content and returns focus to that body', async () => {
  await act(async () => root.render(<MemoryRouter><div className="studio-shell" data-workspace="dashboard"><main id="main" tabIndex={-1}><header>标题</header><div className="dashboard-content" tabIndex={0}><article>详情正文</article></div></main><footer>页脚</footer></div><PageScrollProgress /></MemoryRouter>))
  const body = container.querySelector<HTMLElement>('.dashboard-content')!
  let bodyHeight = 1400, bodyTop = 500
  Object.defineProperties(body, { scrollHeight: { configurable: true, get: () => bodyHeight }, clientHeight: { configurable: true, value: 400 }, scrollTop: { configurable: true, get: () => bodyTop } })
  const scroll = vi.fn(() => { bodyTop = 0; body.dispatchEvent(new Event('scroll')) })
  body.scrollTo = scroll
  await flushFrame()
  expect(progress().style.transform).toBe('scaleX(0.5)')
  expect(observers[0]!.observe).toHaveBeenCalledWith(body.firstElementChild)
  bodyHeight = 2000
  await act(async () => { body.firstElementChild!.append(document.createElement('p')); await Promise.resolve() })
  await flushFrame()
  expect(progress().style.transform).toBe('scaleX(0.3125)')
  await act(async () => container.querySelector<HTMLButtonElement>('.page-back-top')!.click())
  await flushFrame()
  expect(scroll).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' })
  expect(document.activeElement).toBe(body); expect(scrollTo).not.toHaveBeenCalled()
  expect(progress().style.transform).toBe('scaleX(0)')
})

it.each(['/dashboard/traffic', '/dashboard/traffic/'])('omits detail scroll controls and restores them on the dashboard: %s', async route => {
  await act(async () => root.render(<MemoryRouter initialEntries={[route]}><div className="studio-shell" data-workspace="dashboard"><main id="main"><div className="dashboard-content" tabIndex={0}><article>监测正文</article></div></main></div><Link to="/dashboard">返回看板</Link><PageScrollProgress /></MemoryRouter>))
  const body = container.querySelector<HTMLElement>('.dashboard-content')!
  Object.defineProperties(body, { scrollHeight: { configurable: true, value: 1400 }, clientHeight: { configurable: true, value: 400 }, scrollTop: { configurable: true, get: () => top } })
  body.scrollTo = vi.fn()
  top = 500
  body.dispatchEvent(new Event('scroll')); await flushFrame()
  expect(container.querySelector('.page-scroll-progress')).toBeNull()
  expect(container.querySelector('.page-back-top')).toBeNull()
  expect(observers).toHaveLength(0)
  expect(body.scrollTo).not.toHaveBeenCalled()
  expect(scrollTo).not.toHaveBeenCalled()
  await act(async () => container.querySelector<HTMLAnchorElement>('a')!.click())
  await flushFrame()
  expect(progress().style.transform).toBe('scaleX(0.5)')
  expect(container.querySelector('.page-back-top')).not.toBeNull()
})
