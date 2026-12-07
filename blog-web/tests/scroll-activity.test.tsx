import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import useScrollActivity from '../src/hooks/useScrollActivity'

let container: HTMLDivElement
let root: Root
let pane: HTMLDivElement
let unmounted: boolean
function Probe({ show = true, identity = 'initial' }: { show?: boolean; identity?: string }) {
  const ref = useScrollActivity<HTMLDivElement>()
  return show ? <div key={identity} ref={ref} tabIndex={0} /> : null
}
beforeEach(async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.useFakeTimers(); unmounted = false
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
  await act(async () => root.render(<Probe />))
  pane = container.firstElementChild as HTMLDivElement
})
afterEach(async () => {
  if (!unmounted) await act(async () => root.unmount())
  container.remove(); vi.useRealTimers(); vi.unstubAllGlobals(); vi.restoreAllMocks()
})
it('stays hidden while hovering, focusing or pressing without scrolling', () => {
  pane.dispatchEvent(new Event('mouseenter')); pane.focus()
  pane.dispatchEvent(new Event('pointerdown', { bubbles: true })); vi.advanceTimersByTime(2000)
  expect(pane.dataset.scrollActive).toBeUndefined()
})
it('shows during scrolling then hides 1200ms after stopping without changing position', () => {
  pane.scrollTop = 37; pane.dispatchEvent(new Event('scroll'))
  expect(pane.dataset.scrollActive).toBe('true')
  vi.advanceTimersByTime(1199); expect(pane.dataset.scrollActive).toBe('true')
  vi.advanceTimersByTime(1); expect(pane.dataset.scrollActive).toBeUndefined()
  expect(pane.scrollTop).toBe(37)
})
it('extends visibility until 1200ms after the last scroll event', () => {
  pane.dispatchEvent(new Event('scroll')); vi.advanceTimersByTime(800)
  pane.dispatchEvent(new Event('scroll')); vi.advanceTimersByTime(1199)
  expect(pane.dataset.scrollActive).toBe('true')
  vi.advanceTimersByTime(1); expect(pane.dataset.scrollActive).toBeUndefined()
})
it.each(['pointerup', 'pointercancel', 'blur'])('keeps a held scrollbar visible until release: %s', release => {
  pane.dispatchEvent(new Event('pointerdown')); pane.dispatchEvent(new Event('scroll'))
  vi.advanceTimersByTime(3000); expect(pane.dataset.scrollActive).toBe('true')
  window.dispatchEvent(new Event(release)); vi.advanceTimersByTime(1199)
  expect(pane.dataset.scrollActive).toBe('true')
  vi.advanceTimersByTime(1); expect(pane.dataset.scrollActive).toBeUndefined()
})
it('removes pending timers, activity and listeners on unmount', async () => {
  pane.dispatchEvent(new Event('scroll')); expect(vi.getTimerCount()).toBe(1)
  await act(async () => root.unmount()); unmounted = true
  expect(pane.dataset.scrollActive).toBeUndefined(); expect(vi.getTimerCount()).toBe(0)
  pane.dispatchEvent(new Event('scroll')); window.dispatchEvent(new Event('pointerup'))
  expect(pane.dataset.scrollActive).toBeUndefined(); expect(vi.getTimerCount()).toBe(0)
})

it('binds a node that appears after the hook initially mounted without one', async () => {
  await act(async () => root.render(<Probe key="initially-hidden" show={false} />))
  expect(container.firstElementChild).toBeNull()
  await act(async () => root.render(<Probe key="initially-hidden" />))
  const current = container.firstElementChild as HTMLDivElement
  current.dispatchEvent(new Event('scroll'))
  expect(current.dataset.scrollActive).toBe('true')
  vi.advanceTimersByTime(1200)
  expect(current.dataset.scrollActive).toBeUndefined()
})

it('cleans the old timer and listeners when the same hook receives a replacement node', async () => {
  pane.dispatchEvent(new Event('pointerdown')); pane.dispatchEvent(new Event('scroll'))
  vi.advanceTimersByTime(400)
  expect(vi.getTimerCount()).toBe(1)
  await act(async () => root.render(<Probe identity="replacement" />))
  const current = container.firstElementChild as HTMLDivElement
  expect(current).not.toBe(pane)
  expect(pane.dataset.scrollActive).toBeUndefined()
  expect(vi.getTimerCount()).toBe(0)
  pane.dispatchEvent(new Event('scroll')); window.dispatchEvent(new Event('pointerup'))
  expect(pane.dataset.scrollActive).toBeUndefined()
  expect(vi.getTimerCount()).toBe(0)
  current.scrollTop = 21; current.dispatchEvent(new Event('scroll'))
  expect(current.dataset.scrollActive).toBe('true')
  vi.advanceTimersByTime(1200)
  expect(current.dataset.scrollActive).toBeUndefined()
  expect(current.scrollTop).toBe(21)
})

it('releases a removed node and binds its later remount without leaving old timers', async () => {
  pane.dispatchEvent(new Event('scroll'))
  expect(vi.getTimerCount()).toBe(1)
  await act(async () => root.render(<Probe show={false} />))
  expect(container.firstElementChild).toBeNull()
  expect(pane.dataset.scrollActive).toBeUndefined()
  expect(vi.getTimerCount()).toBe(0)
  pane.dispatchEvent(new Event('scroll'))
  expect(pane.dataset.scrollActive).toBeUndefined()
  await act(async () => root.render(<Probe />))
  const current = container.firstElementChild as HTMLDivElement
  current.dispatchEvent(new Event('scroll'))
  expect(current.dataset.scrollActive).toBe('true')
  vi.advanceTimersByTime(1200)
  expect(current.dataset.scrollActive).toBeUndefined()
})

function pointer(type: string, id = 7, values: Partial<PointerEvent> = {}) {
  return Object.assign(new Event(type, { bubbles: true }), { pointerId: id, isPrimary: true, button: 0, ...values })
}

it.each([{ isPrimary: false }, { button: 2 }])('does not hold the scrollbar for a non-primary press: %j', values => {
  pane.dispatchEvent(pointer('pointerdown', 7, values))
  pane.dispatchEvent(new Event('scroll')); vi.advanceTimersByTime(1200)
  expect(pane.dataset.scrollActive).toBeUndefined()
})

it('ignores another pointer release until the held pointer is released', () => {
  pane.dispatchEvent(pointer('pointerdown'))
  pane.dispatchEvent(new Event('scroll')); vi.advanceTimersByTime(1200)
  window.dispatchEvent(pointer('pointerup', 8)); vi.advanceTimersByTime(1200)
  expect(pane.dataset.scrollActive).toBe('true')
  window.dispatchEvent(pointer('pointerup')); vi.advanceTimersByTime(1200)
  expect(pane.dataset.scrollActive).toBeUndefined()
})

it('releases lost pointer capture and does not lose a stopped child release event', () => {
  pane.dispatchEvent(pointer('pointerdown')); pane.dispatchEvent(new Event('scroll'))
  pane.dispatchEvent(pointer('lostpointercapture')); vi.advanceTimersByTime(1200)
  expect(pane.dataset.scrollActive).toBeUndefined()
  const child = document.createElement('button'); pane.append(child)
  child.addEventListener('pointerup', event => event.stopPropagation())
  child.dispatchEvent(pointer('pointerdown')); pane.dispatchEvent(new Event('scroll'))
  child.dispatchEvent(pointer('pointerup')); vi.advanceTimersByTime(1200)
  expect(pane.dataset.scrollActive).toBeUndefined()
})
