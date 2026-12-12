import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import useAIViewport from '../src/hooks/useAIViewport'

const property = '--ai-viewport-height'
const topProperty = '--ai-viewport-top'
let container: HTMLDivElement
let root: Root
let viewport: EventTarget
let visibleHeight: number
let visibleTop: number
let visibleScale: number
let nextFrame: number
let frames: Map<number, FrameRequestCallback>
let unmounted: boolean
let originalValue: string
let originalPriority: string
let originalTop: string
let originalTopPriority: string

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
  originalTop = document.documentElement.style.getPropertyValue(topProperty)
  originalTopPriority = document.documentElement.style.getPropertyPriority(topProperty)
  document.documentElement.style.removeProperty(property)
  document.documentElement.style.removeProperty(topProperty)
  visibleHeight = 720; visibleTop = 0; visibleScale = 1; nextFrame = 0; frames = new Map(); unmounted = false
  viewport = new EventTarget()
  Object.defineProperty(viewport, 'height', { get: () => visibleHeight })
  Object.defineProperty(viewport, 'offsetTop', { get: () => visibleTop })
  Object.defineProperty(viewport, 'scale', { get: () => visibleScale })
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
  if (originalTop) document.documentElement.style.setProperty(topProperty, originalTop, originalTopPriority)
  else document.documentElement.style.removeProperty(topProperty)
  vi.unstubAllGlobals(); vi.restoreAllMocks()
})

it('sets the visible viewport height immediately and batches keyboard and window resizing', async () => {
  await open()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('720px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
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
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
  vi.stubGlobal('innerHeight', 640)
  window.dispatchEvent(new Event('resize')); await flushFrame()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('640px')
})

it('follows keyboard panning even when only visual viewport scroll changes', async () => {
  visibleHeight = 360; visibleTop = 80
  vi.stubGlobal('scrollY', 120)
  await open()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('360px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('80px')
  visibleTop = 300
  viewport.dispatchEvent(new Event('scroll'))
  window.dispatchEvent(new Event('scroll'))
  viewport.dispatchEvent(new Event('resize'))
  expect(requestAnimationFrame).toHaveBeenCalledOnce()
  await flushFrame()
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('300px')
  expect(document.documentElement.style.getPropertyValue(property)).toBe('360px')
  // 关闭键盘后同一窗口恢复高度和原点，不保留旧平移。
  visibleHeight = 720; visibleTop = 0
  viewport.dispatchEvent(new Event('resize')); await flushFrame()
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
  expect(document.documentElement.style.getPropertyValue(property)).toBe('720px')
})

it('leaves pinch zoom panning to the browser and resumes tracking after zoom reset', async () => {
  visibleHeight = 300; visibleTop = 160; visibleScale = 2
  await open()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('900px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
  visibleTop = 240; viewport.dispatchEvent(new Event('scroll')); await flushFrame()
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
  visibleScale = 1; viewport.dispatchEvent(new Event('resize')); await flushFrame()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('300px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('240px')
})

it('falls back from invalid height and clamps transient negative viewport offsets', async () => {
  visibleHeight = 0; visibleTop = -12
  await open()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('900px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
  visibleHeight = Number.NaN; visibleTop = Number.NaN
  viewport.dispatchEvent(new Event('resize')); await flushFrame()
  expect(document.documentElement.style.getPropertyValue(property)).toBe('900px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
})

it.each(['', '612px'])('restores the prior value and priority and releases pending resize work: %s', async previous => {
  if (previous) document.documentElement.style.setProperty(property, previous, 'important')
  // jsdom 不保存自定义变量的 !important；核对读取与恢复时的接口参数。
  const originalPriorityFor = document.documentElement.style.getPropertyPriority.bind(document.documentElement.style)
  if (previous) vi.spyOn(document.documentElement.style, 'getPropertyPriority').mockImplementation(name => name === property ? 'important' : originalPriorityFor(name))
  const setProperty = vi.spyOn(document.documentElement.style, 'setProperty')
  const otherStyles = () => Array.from(document.documentElement.style).filter(name => name !== property && name !== topProperty).map(name => [name, document.documentElement.style.getPropertyValue(name), document.documentElement.style.getPropertyPriority(name)])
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
  expect(viewportRemove).toHaveBeenCalledWith('scroll', expect.any(Function))
  expect(windowRemove).toHaveBeenCalledWith('scroll', expect.any(Function))
  expect(document.documentElement.style.getPropertyValue(property)).toBe(previous)
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('')
  if (previous) expect(setProperty).toHaveBeenLastCalledWith(property, previous, 'important')
  expect(otherStyles()).toEqual(stylesBefore)
  expect([...document.documentElement.attributes].filter(attribute => attribute.name !== 'style').map(attribute => [attribute.name, attribute.value])).toEqual(attributesBefore)
  const count = vi.mocked(requestAnimationFrame).mock.calls.length
  viewport.dispatchEvent(new Event('resize')); window.dispatchEvent(new Event('resize'))
  viewport.dispatchEvent(new Event('scroll')); window.dispatchEvent(new Event('scroll'))
  expect(requestAnimationFrame).toHaveBeenCalledTimes(count)
})

it('restores a pre-existing viewport offset when leaving the AI page', async () => {
  document.documentElement.style.setProperty(topProperty, '21px')
  visibleTop = 180
  await open()
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('180px')
  await act(async () => root.unmount()); unmounted = true
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('21px')
})
