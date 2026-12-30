import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AITransientNotice from '../src/components/AITransientNotice'
import AIComposerHintSlot from '../src/components/AIComposerHintSlot'
import { setLocale } from '../src/i18n'

const box = (x: number, y: number, width: number, height: number) => ({ x, y, width, height, left: x, top: y, right: x+width, bottom: y+height, toJSON() {} })
function View() { return <div className="ai-chat"><details className="ai-workspace-tools"><summary>会话控制</summary></details><input aria-label="草稿" defaultValue="完整草稿" /><output>底层失败仍保留</output><AITransientNotice message="请求超时，请检查服务状态后重试。" /></div> }
function SlotView({ notice, noticeKey = 'notice-1' }: { notice?: string; noticeKey?: string }) {
  return <div className="ai-chat">
    <details className="ai-workspace-tools"><summary>会话控制</summary></details>
    <input aria-label="草稿" defaultValue="完整草稿" />
    <AIComposerHintSlot hint="回车发送，Shift + 回车换行。" shortcut notice={notice} noticeKey={noticeKey} />
  </div>
}
beforeEach(() => { vi.useFakeTimers(); setLocale('zh-CN'); vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))) })
afterEach(() => { cleanup(); document.querySelectorAll('.ai-drawer-ghost').forEach(node => node.remove()); delete (HTMLElement.prototype as Partial<HTMLElement>).animate; vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('automatically hides only the short notice after five seconds without changing the draft or focused input', () => {
  render(<View />)
  const input = screen.getByLabelText('草稿') as HTMLInputElement; input.focus()
  act(() => vi.advanceTimersByTime(5000))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(input.value).toBe('完整草稿'); expect(document.activeElement).toBe(input)
  expect(screen.getByText('底层失败仍保留')).toBeTruthy()
})

it('shrinks proportionally into the icon, keeps the flight visible, then gives the icon receiving feedback', () => {
  const animation = { cancel: vi.fn(), onfinish: null as (() => void) | null, oncancel: null as (() => void) | null }
  const pulse = { cancel: vi.fn(), onfinish: null as (() => void) | null, oncancel: null as (() => void) | null }
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function(this: HTMLElement) { return this.tagName === 'SUMMARY' ? box(700,50,44,44) : box(100,400,700,60) })
  const animate = vi.fn(function(this: HTMLElement, _frames: Keyframe[], _options: KeyframeAnimationOptions) { return this.classList.contains('ai-drawer-ghost') ? animation : pulse })
  Object.defineProperty(HTMLElement.prototype, 'animate', { configurable: true, value: animate })
  render(<View />)
  const close = screen.getByRole('button', { name: '关闭提示' }); close.focus(); fireEvent.click(close)
  expect(screen.queryByRole('alert')).toBeNull()
  const ghost = document.querySelector<HTMLElement>('.ai-drawer-ghost')!
  expect(ghost.getAttribute('aria-hidden')).toBe('true'); expect(ghost.inert).toBe(true)
  expect(document.activeElement?.tagName).toBe('SUMMARY')
  const [frames, options] = animate.mock.calls[0]!
  expect(options.duration).toBe(860)
  expect(frames.every(frame => !/scale\([^)]*,/.test(String(frame.transform)))).toBe(true)
  expect(frames[2]!.opacity).toBe(1)
  const landing = frames.at(-2)!
  expect(landing.transform).toContain('translate(272px, -358px)')
  expect(landing.offset).toBe(.76)
  const scale = Number(String(landing.transform).match(/scale\(([^)]+)\)/)![1])
  expect(700 * scale).toBeLessThan(44); expect(60 * scale).toBeLessThan(44)
  expect(Number(String(frames.at(-1)!.transform).match(/scale\(([^)]+)\)/)![1])).toBeGreaterThan(scale * .3)
  expect(animate).toHaveBeenCalledOnce()
  act(() => animation.onfinish!())
  expect(document.querySelector('.ai-drawer-ghost')).toBeNull()
  expect(animate).toHaveBeenCalledTimes(2)
  expect(animate.mock.contexts[1]?.tagName).toBe('SUMMARY')
  const [pulseFrames, pulseOptions] = animate.mock.calls[1]!
  expect(pulseOptions.duration).toBe(420)
  expect(pulseFrames[1]!.transform).toBe('scale(1.2)')
  act(() => pulse.onfinish!())
})

it('cleans a flight on unmount and ignores a delayed finish event instead of pulsing a surviving toolbar', () => {
  const animation = { cancel: vi.fn(), onfinish: null as (() => void) | null, oncancel: null as (() => void) | null }
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function(this: HTMLElement) { return this.tagName === 'SUMMARY' ? box(700,50,44,44) : box(100,400,700,60) })
  const animate = vi.fn(() => animation)
  Object.defineProperty(HTMLElement.prototype, 'animate', { configurable: true, value: animate })
  function Notice({ show }: { show: boolean }) { return <div className="ai-chat"><details className="ai-workspace-tools"><summary>会话控制</summary></details>{show && <AITransientNotice message="请求超时" />}</div> }
  const view = render(<Notice show />)
  fireEvent.click(screen.getByRole('button', { name: '关闭提示' }))
  expect(document.querySelector('.ai-drawer-ghost')).toBeTruthy()
  view.rerender(<Notice show={false} />)
  expect(animation.cancel).toHaveBeenCalledOnce()
  expect(document.querySelector('.ai-drawer-ghost')).toBeNull()
  act(() => animation.onfinish!())
  expect(animate).toHaveBeenCalledOnce()
})

it('still dismisses a notice when the browser cannot create the visual animation', () => {
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function(this: HTMLElement) { return this.tagName === 'SUMMARY' ? box(700,50,44,44) : box(100,400,700,60) })
  Object.defineProperty(HTMLElement.prototype, 'animate', { configurable: true, value: vi.fn(() => { throw new Error('animation unavailable') }) })
  render(<View />)
  fireEvent.click(screen.getByRole('button', { name: '关闭提示' }))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(document.querySelector('.ai-drawer-ghost')).toBeNull()
  expect((screen.getByLabelText('草稿') as HTMLInputElement).value).toBe('完整草稿')
})

it('skips motion when reduced motion is requested', () => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  render(<View />); fireEvent.click(screen.getByRole('button', { name: '关闭提示' }))
  expect(screen.queryByRole('alert')).toBeNull(); expect(document.querySelector('.ai-drawer-ghost')).toBeNull()
})

it('replaces the shortcut inside one fixed slot and restores it only after the dismiss flight ends', () => {
  const animation = { cancel: vi.fn(), onfinish: null as (() => void) | null, oncancel: null as (() => void) | null }
  const pulse = { cancel: vi.fn(), onfinish: null as (() => void) | null, oncancel: null as (() => void) | null }
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function(this: HTMLElement) { return this.tagName === 'SUMMARY' ? box(700,50,44,44) : box(100,400,700,16) })
  const animate = vi.fn(function(this: HTMLElement, _frames: Keyframe[], _options: KeyframeAnimationOptions) { return this.classList.contains('ai-drawer-ghost') ? animation : pulse })
  Object.defineProperty(HTMLElement.prototype, 'animate', { configurable: true, value: animate })
  const view = render(<SlotView notice="请求超时，请检查服务状态后重试。" />)
  const slot = view.container.querySelector('.ai-composer-hint-slot')!
  const shortcut = slot.querySelector('.ai-composer-shortcut')!
  expect(shortcut.hasAttribute('hidden')).toBe(true)
  expect(shortcut.textContent).toBe('回车发送，Shift + 回车换行。')
  expect(slot.querySelectorAll('.ai-composer-hint')).toHaveLength(1)
  expect(screen.getByRole('alert').textContent).toContain('请求超时')
  expect(screen.getByLabelText('草稿')).toBeTruthy()

  act(() => vi.advanceTimersByTime(5000))
  expect(screen.queryByRole('alert')).toBeNull()
  expect(shortcut.hasAttribute('hidden')).toBe(true)
  expect(document.querySelector('.ai-drawer-ghost')).toBeTruthy()
  act(() => animation.onfinish!())
  expect(shortcut.hasAttribute('hidden')).toBe(false)
  expect(document.querySelector('.ai-drawer-ghost')).toBeNull()
  expect(animate).toHaveBeenCalledTimes(2)

  view.rerender(<SlotView notice="新的错误提示" noticeKey="notice-2" />)
  expect(shortcut.hasAttribute('hidden')).toBe(true)
  expect(screen.getByRole('alert').textContent).toContain('新的错误提示')
})

it('restores the shortcut immediately without motion and clears it when the parent error disappears', () => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  const view = render(<SlotView notice="请求超时" />)
  const shortcut = view.container.querySelector('.ai-composer-shortcut')!
  fireEvent.click(screen.getByRole('button', { name: '关闭提示' }))
  expect(shortcut.hasAttribute('hidden')).toBe(false)
  expect(screen.queryByRole('alert')).toBeNull()
  expect(document.querySelector('.ai-drawer-ghost')).toBeNull()

  view.rerender(<SlotView notice="请求超时" noticeKey="notice-2" />)
  expect(shortcut.hasAttribute('hidden')).toBe(true)
  view.rerender(<SlotView />)
  expect(shortcut.hasAttribute('hidden')).toBe(false)
})
