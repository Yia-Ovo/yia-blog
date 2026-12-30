import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import App from '../src/App'
import AIView from '../src/views/AIView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

let container: HTMLDivElement, root: Root, router: ReturnType<typeof createMemoryRouter>
let mobile: boolean, changes: EventTarget
let unmounted: boolean
let captures: Map<HTMLButtonElement, Set<number>>
const reply = (data: unknown) => new Response(JSON.stringify({ code: 200, data }))
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  mobile = true; changes = new EventTarget(); unmounted = false; captures = new Map()
  vi.stubGlobal('matchMedia', vi.fn((query: string) => ({
    get matches() { return query.includes('max-width') && mobile },
    media: query, addEventListener: changes.addEventListener.bind(changes), removeEventListener: changes.removeEventListener.bind(changes),
  })))
  Object.defineProperties(HTMLDialogElement.prototype, {
    show: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  Object.defineProperties(HTMLButtonElement.prototype, {
    setPointerCapture: { configurable: true, value: function (this: HTMLButtonElement, id: number) { captures.set(this, new Set([id])) } },
    hasPointerCapture: { configurable: true, value: function (this: HTMLButtonElement, id: number) { return captures.get(this)?.has(id) ?? false } },
    releasePointerCapture: { configurable: true, value: function (this: HTMLButtonElement, id: number) {
      captures.get(this)?.delete(id)
      const event = new Event('lostpointercapture', { bubbles: true })
      Object.defineProperty(event, 'pointerId', { value: id })
      this.dispatchEvent(event)
    } },
  })
  localStorage.clear(); setLocale('zh-CN'); clearSession('admin'); clearSession('user')
  saveSession('admin', { token: 'layout-test', expire: '', data: { id: 1, admin_name: '预览', role: 0, status: 1, avatar: '' } })
  vi.stubGlobal('fetch', vi.fn(async (url: string) => url.includes('/overview') ? reply({ model: 'fixture', private_knowledge_enabled: false, conversations: [], memory: '', daily_limit: 50, used: 0, knowledge_documents: 0 }) : reply(null)))
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
  router = createMemoryRouter([{ path: '/', element: <App />, children: [
    { path: 'admin/ai', element: <AIView />, handle: { title: 'AI 助手' } },
    { path: 'dashboard', element: <p>看板</p> },
  ] }], { initialEntries: ['/admin/ai'] })
})
afterEach(async () => {
  if (!unmounted) await act(async () => root.unmount())
  router.dispose(); container.remove()
  clearSession('admin'); clearSession('user'); localStorage.clear(); setLocale('zh-CN')
  vi.useRealTimers(); vi.restoreAllMocks(); vi.unstubAllGlobals()
  delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).show
  delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).showModal
  delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).close
  delete (HTMLButtonElement.prototype as Partial<HTMLButtonElement>).setPointerCapture
  delete (HTMLButtonElement.prototype as Partial<HTMLButtonElement>).hasPointerCapture
  delete (HTMLButtonElement.prototype as Partial<HTMLButtonElement>).releasePointerCapture
})
const open = async () => { await act(async () => { root.render(<RouterProvider router={router} />); await import('../src/components/AIMobileMenu') }) }
const menu = () => container.querySelector<HTMLDialogElement>('.ai-mobile-menu-dialog')!
const trigger = () => container.querySelector<HTMLButtonElement>('.ai-mobile-menu-trigger')!
const handle = () => container.querySelector<HTMLButtonElement>('.ai-control-drag-handle')!
async function pointer(target: HTMLButtonElement, type: string, x: number, y: number, id = 1, primary = true) {
  const event = new MouseEvent(type, { bubbles: true, clientX: x, clientY: y, button: 0 })
  Object.defineProperties(event, { pointerId: { value: id }, isPrimary: { value: primary }, pointerType: { value: 'touch' } })
  await act(async () => target.dispatchEvent(event))
}
async function pointerClick(target: HTMLButtonElement) {
  await act(async () => target.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 })))
}
function animationFrames() {
  let index = 0
  const frames = new Map<number, FrameRequestCallback>()
  vi.spyOn(window, 'requestAnimationFrame').mockImplementation(callback => { frames.set(++index, callback); return index })
  const cancel = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(id => { frames.delete(id) })
  const flush = async () => { await act(async () => {
    const pending = [...frames.values()]; frames.clear()
    for (const callback of pending) callback(0)
  }) }
  return { frames, cancel, flush }
}
it('follows a diagonal pull then enters native modal mode on release without losing the draft', async () => {
  const animation = animationFrames()
  await open(); await draft('下拉后保留的草稿'); await animation.flush()
  const show = vi.spyOn(menu(), 'show')
  const modal = vi.spyOn(menu(), 'showModal')
  const release = vi.spyOn(trigger(), 'releasePointerCapture')
  await pointer(trigger(), 'pointerdown', 370, 12)
  expect(trigger().hasPointerCapture(1)).toBe(true)
  await pointer(trigger(), 'pointermove', 350, 42)
  expect(show).toHaveBeenCalledTimes(1)
  expect(modal).not.toHaveBeenCalled()
  expect(menu().open).toBe(true)
  expect(menu().dataset.dragging).toBe('true')
  await animation.flush()
  const partial = Number(menu().style.getPropertyValue('--ai-control-reveal'))
  expect(partial).toBeGreaterThan(0); expect(partial).toBeLessThan(1)
  expect(container.querySelector<HTMLElement>('.ai-control-shade')!.style.getPropertyValue('--ai-control-reveal')).toBe(String(partial))
  await pointer(trigger(), 'pointermove', 290, 152)
  await pointer(trigger(), 'pointerup', 290, 152)
  expect(release).toHaveBeenCalledWith(1)
  expect(trigger().hasPointerCapture(1)).toBe(false)
  expect(modal).toHaveBeenCalledTimes(1)
  expect(menu().open).toBe(true)
  expect(menu().dataset.dragging).toBeUndefined()
  expect(menu().style.getPropertyValue('--ai-control-reveal')).toBe('1')
  await animation.flush()
  expect(menu().style.getPropertyValue('--ai-control-reveal')).toBe('1')
  expect(trigger().getAttribute('aria-expanded')).toBe('true')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('下拉后保留的草稿')
})

it('rebounds an insufficient pull and ignores its synthetic click while keeping keyboard access', async () => {
  vi.useFakeTimers()
  const animation = animationFrames()
  await open(); await draft('回弹保留'); await animation.flush()
  const modal = vi.spyOn(menu(), 'showModal')
  await pointer(trigger(), 'pointerdown', 370, 12)
  await pointer(trigger(), 'pointermove', 360, 32)
  await animation.flush()
  await pointer(trigger(), 'pointerup', 360, 32)
  expect(menu().style.getPropertyValue('--ai-control-reveal')).toBe('0')
  await pointerClick(trigger())
  expect(modal).not.toHaveBeenCalled()
  await act(async () => vi.advanceTimersByTime(240))
  expect(menu().open).toBe(false)
  expect(document.activeElement).toBe(trigger())
  await act(async () => trigger().click())
  expect(modal).toHaveBeenCalledTimes(1)
  expect(menu().open).toBe(true)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('回弹保留')
})

it('ignores a secondary pointer and reverse direction without opening the panel', async () => {
  await open()
  const show = vi.spyOn(menu(), 'show')
  await pointer(trigger(), 'pointerdown', 370, 12, 2, false)
  await pointer(trigger(), 'pointermove', 290, 152, 2, false)
  await pointer(trigger(), 'pointerup', 290, 152, 2, false)
  expect(trigger().hasPointerCapture(2)).toBe(false)
  await pointer(trigger(), 'pointerdown', 370, 112)
  await pointer(trigger(), 'pointermove', 390, 12)
  await pointer(trigger(), 'pointerup', 390, 12)
  await pointerClick(trigger())
  expect(show).not.toHaveBeenCalled()
  expect(menu().open).toBe(false)
})

it.each(['pointercancel', 'lostpointercapture', 'blur'])('rebounds a partial opening when interrupted by %s', async reason => {
  vi.useFakeTimers()
  const animation = animationFrames()
  await open(); await animation.flush()
  const modal = vi.spyOn(menu(), 'showModal')
  await pointer(trigger(), 'pointerdown', 370, 12)
  await pointer(trigger(), 'pointermove', 340, 72)
  await animation.flush()
  await pointer(trigger(), 'pointermove', 220, 212, 9, false)
  await pointer(trigger(), 'pointerup', 220, 212, 9, false)
  expect(trigger().hasPointerCapture(1)).toBe(true)
  if (reason === 'blur') await act(async () => window.dispatchEvent(new Event('blur')))
  else await pointer(trigger(), reason, 340, 72)
  await animation.flush()
  await act(async () => vi.advanceTimersByTime(240))
  expect(menu().open).toBe(false)
  expect(trigger().hasPointerCapture(1)).toBe(false)
  expect(modal).not.toHaveBeenCalled()
  expect(container.querySelector<HTMLElement>('.ai-control-shade')!.hidden).toBe(true)
})
async function draft(text: string) {
  const field = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(field, text)
    field.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

it('keeps an opened panel after a cancelled upward pull and closes it after a completed pull', async () => {
  vi.useFakeTimers()
  const animation = animationFrames()
  await open(); await draft('上滑保留'); await animation.flush()
  await act(async () => trigger().click())
  await pointer(handle(), 'pointerdown', 200, 40)
  await pointer(handle(), 'pointermove', 200, -70)
  await animation.flush()
  expect(Number(menu().style.getPropertyValue('--ai-control-reveal'))).toBeLessThan(1)
  await pointer(handle(), 'pointercancel', 200, -70)
  expect(menu().open).toBe(true)
  expect(menu().style.getPropertyValue('--ai-control-reveal')).toBe('1')
  await pointer(handle(), 'pointerdown', 200, 40, 2)
  await pointer(handle(), 'pointermove', 200, -150, 2)
  await pointer(handle(), 'pointerup', 200, -150, 2)
  await pointerClick(handle())
  await act(async () => vi.advanceTimersByTime(240))
  expect(menu().open).toBe(false)
  expect(document.activeElement).toBe(trigger())
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('上滑保留')
})

it.each([false, true])('cleans captured pointers and pending animation or rebound work when the mobile shell unmounts (released: %s)', async released => {
  vi.useFakeTimers()
  const originalTimeout = window.setTimeout
  const reboundCallback = vi.fn()
  const timeout = vi.spyOn(window, 'setTimeout').mockImplementation(((handler: TimerHandler, delay?: number, ...args: unknown[]) => {
    if (delay !== 240 || typeof handler !== 'function') return originalTimeout(handler, delay, ...args)
    return originalTimeout((...values: unknown[]) => { reboundCallback(); handler(...values) }, delay, ...args)
  }) as typeof window.setTimeout)
  const clearTimeoutSpy = vi.spyOn(window, 'clearTimeout')
  const animation = animationFrames()
  await open(); await animation.flush()
  const current = trigger(), panel = menu()
  await pointer(current, 'pointerdown', 370, 12)
  await pointer(current, 'pointermove', 360, 32)
  expect(animation.frames.size).toBeGreaterThan(0)
  if (released) await pointer(current, 'pointerup', 360, 32)
  const reboundIndex = timeout.mock.calls.findIndex(([, delay]) => delay === 240)
  if (released) expect(reboundIndex).toBeGreaterThanOrEqual(0)
  else expect(reboundIndex).toBe(-1)
  const reboundTimer = reboundIndex < 0 ? undefined : timeout.mock.results[reboundIndex]!.value
  await act(async () => root.unmount()); unmounted = true
  expect(current.hasPointerCapture(1)).toBe(false)
  expect(panel.open).toBe(false)
  expect(animation.frames.size).toBe(0)
  // App 写主题会让 jsdom 排队一个独立的 0ms storage 事件；这里只检查手势的回弹任务。
  if (released) expect(clearTimeoutSpy).toHaveBeenCalledWith(reboundTimer)
  expect(reboundCallback).not.toHaveBeenCalled()
  await animation.flush()
  await act(async () => vi.advanceTimersByTime(1000))
  expect(reboundCallback).not.toHaveBeenCalled()
  expect(panel.open).toBe(false)
})

it('keeps mobile AI navigation in a closed pull-down panel with an accessible grip and shared footer', async () => {
  await open()
  expect(container.querySelector('.studio-shell')?.getAttribute('data-ai-mobile')).toBe('true')
  expect(container.querySelector('.site-sidebar')).toBeNull()
  expect(container.querySelector('.site-header')).toBeNull()
  expect(menu().open).toBe(false)
  expect(container.querySelector('.site-footer')).not.toBeNull()
  expect(trigger().textContent).toBe('')
  expect(trigger().getAttribute('aria-label')).toBe('打开控制面板')
  expect(document.getElementById(trigger().getAttribute('aria-describedby')!)?.textContent).toContain('从右上角向左下滑动')
  await act(async () => trigger().click())
  expect(menu().open).toBe(true); expect(trigger().getAttribute('aria-expanded')).toBe('true')
  expect(menu().querySelector('[aria-label="主导航"]')).not.toBeNull()
  expect(menu().querySelector('[aria-label="界面语言"]')).not.toBeNull()
  expect(menu().querySelector('[aria-label="退出管理员登录"]')).not.toBeNull()
  expect(menu().getAttribute('aria-label')).toBe('控制面板')
})

it('keeps the draft through menu, theme and language changes and restores focus on Escape', async () => {
  await open(); await draft('保留这段输入')
  await act(async () => trigger().click())
  await act(async () => menu().querySelector<HTMLButtonElement>('.theme-toggle')!.click())
  await act(async () => setLocale('en'))
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('保留这段输入')
  expect(menu().open).toBe(true)
  await act(async () => menu().dispatchEvent(new Event('cancel', { cancelable: true })))
  expect(menu().open).toBe(false); expect(document.activeElement).toBe(trigger())
})

it('switches back to the desktop shell without remounting the chat or leaving a modal open', async () => {
  await open(); await draft('旋转后仍保留')
  await act(async () => trigger().click())
  await act(async () => { mobile = false; changes.dispatchEvent(new Event('change')) })
  expect(container.querySelector('.ai-mobile-menu-dialog')).toBeNull()
  expect(container.querySelector('.site-sidebar')).not.toBeNull()
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('旋转后仍保留')
})

it('closes navigation on a route change and restores the ordinary page shell', async () => {
  await open(); await act(async () => trigger().click())
  await act(async () => menu().querySelector<HTMLAnchorElement>('a[href="/dashboard"]')!.click())
  expect(router.state.location.pathname).toBe('/dashboard')
  expect(container.querySelector('.ai-mobile-dock')).toBeNull()
  expect(container.querySelector('.site-sidebar')).not.toBeNull()
  expect(container.querySelector('.site-header')).not.toBeNull()
})

it('scrolls a focused language option into a short dialog and cancels pending focus work on close without changing the draft', async () => {
  let nextFrame = 0
  const frames = new Map<number, FrameRequestCallback>()
  vi.spyOn(window, 'requestAnimationFrame').mockImplementation(callback => { frames.set(++nextFrame, callback); return nextFrame })
  const cancel = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(id => { frames.delete(id) })
  const flushFrames = async () => { await act(async () => {
    const pending = [...frames.values()]; frames.clear()
    for (const callback of pending) callback(0)
  }) }
  await open(); await draft('短屏菜单关闭后保留的草稿'); await flushFrames()
  await act(async () => trigger().click())
  const modal = menu()
  vi.spyOn(modal, 'getBoundingClientRect').mockImplementation(() => new DOMRect(16, 74, 358, 146))
  await act(async () => modal.querySelector<HTMLButtonElement>('[aria-haspopup="listbox"]')!.click())
  const list = modal.querySelector<HTMLDivElement>('[role="listbox"]')!
  const options = list.querySelectorAll<HTMLButtonElement>('[role="option"]')
  const last = options[options.length - 1]!
  vi.spyOn(last, 'getBoundingClientRect').mockImplementation(() => new DOMRect(28, 305 - modal.scrollTop, 120, 36))
  const previousFrame = [...frames.keys()][0]!
  await act(async () => list.dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true })))
  expect(document.activeElement).toBe(last)
  expect(cancel).toHaveBeenCalledWith(previousFrame)
  expect(frames.size).toBe(1)
  expect(modal.scrollTop).toBe(0)
  await flushFrames()
  expect(modal.scrollTop).toBeGreaterThan(0)
  expect(last.getBoundingClientRect().bottom).toBeLessThanOrEqual(modal.getBoundingClientRect().bottom)
  expect(last.getBoundingClientRect().top).toBeGreaterThanOrEqual(modal.getBoundingClientRect().top)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('短屏菜单关闭后保留的草稿')
  await act(async () => options[0]!.focus({ preventScroll: true }))
  const pendingFrame = [...frames.keys()][0]!
  const position = modal.scrollTop
  await act(async () => modal.querySelector<HTMLButtonElement>('.ai-mobile-menu-heading button')!.click())
  expect(cancel).toHaveBeenCalledWith(pendingFrame)
  expect(frames.size).toBe(0)
  await flushFrames()
  expect(modal.open).toBe(false)
  expect(modal.scrollTop).toBe(position)
  expect(document.activeElement).toBe(trigger())
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('短屏菜单关闭后保留的草稿')
})
