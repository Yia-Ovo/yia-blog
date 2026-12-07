import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import useAIViewport from '../src/hooks/useAIViewport'

const property = '--ai-viewport-height'
let container: HTMLDivElement
let root: Root
let viewport: EventTarget
let visibleHeight: number
let nextFrame: number
let frames: Map<number, FrameRequestCallback>
let unmounted: boolean
let originalValue: string
let originalPriority: string

function Probe() { useAIViewport(); return null }
async function open() { await act(async () => root.render(<Probe />)) }
async function flushFrame() {
  await act(async () => {
    const callbacks = [...frames.values()]; frames.clear()
    for (const callback of callbacks) callback(0)
  })
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  originalValue = document.documentElement.style.getPropertyValue(property)
  originalPriority = document.documentElement.style.getPropertyPriority(property)
  document.documentElement.style.removeProperty(property)
  visibleHeight = 720; nextFrame = 0; frames = new Map(); unmounted = false
  viewport = new EventTarget()
  Object.defineProperty(viewport, 'height', { get: () => visibleHeight })
  vi.stubGlobal('visualViewport', viewport)
  vi.stubGlobal('innerHeight', 900)
  vi.stubGlobal('requestAnimationFrame', vi.fn((callback: FrameRequestCallback) => { frames.set(++nextFrame, callback); return nextFrame }))
  vi.stubGlobal('cancelAnimationFrame', vi.fn((id: number) => { frames.delete(id) }))
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})

afterEach(async () => {
  if (!unmounted) await act(async () => root.unmount())
  container.remove()
  if (originalValue) document.documentElement.style.setProperty(property, originalValue, originalPriority)
  else document.documentElement.style.removeProperty(property)
  vi.unstubAllGlobals(); vi.restoreAllMocks()
})

it('sets the visible viewport height immediately and batches keyboard and window resizing', async () => {
  await open()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('720px')
  expect(requestAnimationFrame).not.toHaveBeenCalled()
  visibleHeight = 450; viewport.dispatchEvent(new Event('resize'))
  visibleHeight = 350.5; viewport.dispatchEvent(new Event('resize'))
  window.dispatchEvent(new Event('resize'))
  expect(requestAnimationFrame).toHaveBeenCalledOnce()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('720px')
  await flushFrame()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('350.5px')
})

it('uses window height when VisualViewport is unavailable and responds to resizing', async () => {
  vi.stubGlobal('visualViewport', null)
  await open()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('900px')
  vi.stubGlobal('innerHeight', 640)
  window.dispatchEvent(new Event('resize')); await flushFrame()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('640px')
})

it.each(['', '612px'])('restores the prior value and priority and releases pending resize work: %s', async previous => {
  if (previous) document.documentElement.style.setProperty(property, previous, 'important')
  // jsdom 不保存自定义变量的 !important；核对读取与恢复时的接口参数。
  const originalPriorityFor = document.documentElement.style.getPropertyPriority.bind(document.documentElement.style)
  if (previous) vi.spyOn(document.documentElement.style, 'getPropertyPriority').mockImplementation(name => name === property ? 'important' : originalPriorityFor(name))
  const setProperty = vi.spyOn(document.documentElement.style, 'setProperty')
  const otherStyles = () => Array.from(document.documentElement.style).filter(name => name !== property).map(name => [name, document.documentElement.style.getPropertyValue(name), document.documentElement.style.getPropertyPriority(name)])
  const stylesBefore = otherStyles()
  const attributesBefore = [...document.documentElement.attributes].filter(attribute => attribute.name !== 'style').map(attribute => [attribute.name, attribute.value])
  const windowRemove = vi.spyOn(window, 'removeEventListener')
  const viewportRemove = vi.spyOn(viewport, 'removeEventListener')
  await open()
  visibleHeight = 300; viewport.dispatchEvent(new Event('resize'))
  const pending = nextFrame
  await act(async () => root.unmount()); unmounted = true
  expect(cancelAnimationFrame).toHaveBeenCalledWith(pending)
  expect(frames.size).toBe(0)
  expect(windowRemove).toHaveBeenCalledWith('resize', expect.any(Function))
  expect(viewportRemove).toHaveBeenCalledWith('resize', expect.any(Function))
  expect(document.documentElement.style.getPropertyValue(property)).toBe(previous)
  if (previous) expect(setProperty).toHaveBeenLastCalledWith(property, previous, 'important')
  expect(otherStyles()).toEqual(stylesBefore)
  expect([...document.documentElement.attributes].filter(attribute => attribute.name !== 'style').map(attribute => [attribute.name, attribute.value])).toEqual(attributesBefore)
  const count = vi.mocked(requestAnimationFrame).mock.calls.length
  viewport.dispatchEvent(new Event('resize')); window.dispatchEvent(new Event('resize'))
  expect(requestAnimationFrame).toHaveBeenCalledTimes(count)
})
