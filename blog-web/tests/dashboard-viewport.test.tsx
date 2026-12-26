import { cleanup, render } from '@testing-library/react'
import { act } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import useDashboardViewport from '../src/hooks/useDashboardViewport'

const heightProperty = '--dashboard-viewport-height', topProperty = '--dashboard-viewport-top'
let viewport: EventTarget & { height: number; offsetTop: number; scale: number }
let frames: Map<number, FrameRequestCallback>, next: number
let originals: { property: string; value: string; priority: string }[]
function Probe({ enabled = true }: { enabled?: boolean }) { useDashboardViewport(enabled); return null }
async function flush() { await act(async () => { const callbacks = [...frames.values()]; frames.clear(); callbacks.forEach(fn => fn(0)) }) }

beforeEach(() => {
  originals = [heightProperty, topProperty].map(property => ({ property, value: document.documentElement.style.getPropertyValue(property), priority: document.documentElement.style.getPropertyPriority(property) }))
  originals.forEach(({ property }) => document.documentElement.style.removeProperty(property))
  viewport = Object.assign(new EventTarget(), { height: 720, offsetTop: 36, scale: 1 })
  frames = new Map(); next = 0
  vi.stubGlobal('visualViewport', viewport); vi.stubGlobal('innerHeight', 900)
  vi.stubGlobal('requestAnimationFrame', vi.fn((fn: FrameRequestCallback) => { const id = next++; frames.set(id, fn); return id }))
  vi.stubGlobal('cancelAnimationFrame', vi.fn((id: number) => frames.delete(id)))
})
afterEach(() => {
  cleanup()
  originals.forEach(({ property, value, priority }) => value ? document.documentElement.style.setProperty(property, value, priority) : document.documentElement.style.removeProperty(property))
  vi.restoreAllMocks(); vi.unstubAllGlobals()
})

it('tracks visible height and panning while batching updates including frame zero', async () => {
  render(<Probe />)
  expect(document.documentElement.style.getPropertyValue(heightProperty)).toBe('720px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('36px')
  viewport.height = 320.5; viewport.offsetTop = 120
  viewport.dispatchEvent(new Event('resize')); viewport.dispatchEvent(new Event('scroll')); window.dispatchEvent(new Event('resize'))
  expect(requestAnimationFrame).toHaveBeenCalledOnce()
  await flush()
  expect(document.documentElement.style.getPropertyValue(heightProperty)).toBe('320.5px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('120px')
})

it('uses window dimensions for zoom and invalid viewport values, then resumes tracking', async () => {
  viewport.scale = 2
  render(<Probe />)
  expect(document.documentElement.style.getPropertyValue(heightProperty)).toBe('900px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
  viewport.scale = 1; viewport.height = 0; viewport.offsetTop = -5
  viewport.dispatchEvent(new Event('resize')); await flush()
  expect(document.documentElement.style.getPropertyValue(heightProperty)).toBe('900px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
  viewport.height = 500; viewport.offsetTop = 20
  viewport.dispatchEvent(new Event('scroll')); await flush()
  expect(document.documentElement.style.getPropertyValue(heightProperty)).toBe('500px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('20px')
})

it('restores only owned properties and cancels pending work when the workspace ends', () => {
  document.documentElement.style.setProperty(heightProperty, '612px')
  document.documentElement.style.setProperty(topProperty, '17px')
  const aiBefore = document.documentElement.style.getPropertyValue('--ai-viewport-height')
  const priority = document.documentElement.style.getPropertyPriority.bind(document.documentElement.style)
  vi.spyOn(document.documentElement.style, 'getPropertyPriority').mockImplementation(name => name === heightProperty ? 'important' : priority(name))
  const set = vi.spyOn(document.documentElement.style, 'setProperty')
  const { rerender } = render(<Probe />)
  viewport.dispatchEvent(new Event('resize'))
  rerender(<Probe enabled={false} />)
  expect(cancelAnimationFrame).toHaveBeenCalledWith(0); expect(frames.size).toBe(0)
  expect(set).toHaveBeenCalledWith(heightProperty, '612px', 'important')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('17px')
  expect(document.documentElement.style.getPropertyValue('--ai-viewport-height')).toBe(aiBefore)
  const calls = vi.mocked(requestAnimationFrame).mock.calls.length
  viewport.dispatchEvent(new Event('resize')); window.dispatchEvent(new Event('scroll'))
  expect(requestAnimationFrame).toHaveBeenCalledTimes(calls)
})

it('does not activate outside the workspace and supports browsers without VisualViewport', () => {
  vi.stubGlobal('visualViewport', null)
  const { rerender, unmount } = render(<Probe enabled={false} />)
  expect(document.documentElement.style.getPropertyValue(heightProperty)).toBe('')
  rerender(<Probe />)
  expect(document.documentElement.style.getPropertyValue(heightProperty)).toBe('900px')
  expect(document.documentElement.style.getPropertyValue(topProperty)).toBe('0px')
  unmount()
  expect(document.documentElement.style.getPropertyValue(heightProperty)).toBe('')
})
