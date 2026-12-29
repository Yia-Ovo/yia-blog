import { act, cleanup, render } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import App from '../src/App'

vi.mock('../src/hooks/useDailyAppearance', () => ({ useDailyAppearance: () => null }))
vi.mock('../src/lib/consoleEasterEgg', () => ({ logConsoleEasterEgg: vi.fn() }))

beforeEach(() => {
  localStorage.clear()
  vi.stubGlobal('matchMedia', vi.fn((query: string) => ({
    matches: false, media: query, addEventListener: vi.fn(), removeEventListener: vi.fn(),
  })))
  vi.stubGlobal('scrollTo', vi.fn())
})
afterEach(() => {
  cleanup()
  Reflect.deleteProperty(document, 'startViewTransition')
  delete document.documentElement.dataset.theme
  delete document.documentElement.dataset.themeSwitching
  localStorage.clear()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function openApp() {
  const router = createMemoryRouter([{ element: <App />, children: [{ path: '/', element: <p>主题测试正文</p> }] }], { initialEntries: ['/'] })
  render(<RouterProvider router={router} />)
}

it('keeps local transitions off until the full-page theme snapshot settles', async () => {
  let finish!: () => void
  const finished = new Promise<void>(resolve => { finish = resolve })
  const skipTransition = vi.fn()
  const start = vi.fn((update: () => void) => {
    update()
    return { ready: Promise.resolve(), finished, skipTransition } as unknown as ViewTransition
  })
  Object.defineProperty(document, 'startViewTransition', { configurable: true, value: start })
  openApp()
  expect(document.documentElement.dataset.theme).toBe('dark')
  const toggle = document.querySelector<HTMLButtonElement>('.theme-toggle')!
  await act(async () => toggle.click())
  expect(start).toHaveBeenCalledOnce()
  expect(document.documentElement.dataset.theme).toBe('light')
  expect(document.documentElement.dataset.themeSwitching).toBe('true')
  await act(async () => { finish(); await finished })
  expect(document.documentElement.dataset.themeSwitching).toBeUndefined()
  expect(document.documentElement.dataset.theme).toBe('light')
})

it('holds local transitions through the next paint when View Transitions are unavailable', async () => {
  openApp()
  const frames: FrameRequestCallback[] = []
  vi.spyOn(window, 'requestAnimationFrame').mockImplementation(callback => {
    frames.push(callback)
    return frames.length
  })
  await act(async () => document.querySelector<HTMLButtonElement>('.theme-toggle')!.click())
  expect(document.documentElement.dataset.theme).toBe('light')
  expect(document.documentElement.dataset.themeSwitching).toBe('true')
  await act(async () => { frames.splice(0).forEach(callback => callback(0)) })
  expect(document.documentElement.dataset.themeSwitching).toBe('true')
  await act(async () => { frames.splice(0).forEach(callback => callback(0)) })
  expect(document.documentElement.dataset.themeSwitching).toBeUndefined()
})
