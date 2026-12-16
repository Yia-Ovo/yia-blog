import { act, lazy, type ComponentType } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import App from '../src/App'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

let container: HTMLDivElement, root: Root
let router: ReturnType<typeof createMemoryRouter> | undefined
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: null }))))
  clearSession('admin'); clearSession('user'); localStorage.clear(); setLocale('zh-CN')
  saveSession('admin', { token: 'lazy-layout-fixture', expire: '', data: { id: 1, admin_name: '预览', role: 0, status: 1, avatar: '', permissions: ['article.read', 'article.write'], article_scope: 'all', is_owner: true } })
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => {
  await act(async () => root.unmount()); router?.dispose(); router = undefined; container.remove()
  clearSession('admin'); clearSession('user'); localStorage.clear(); setLocale('zh-CN')
  vi.restoreAllMocks(); vi.unstubAllGlobals()
})

it.each(['/admin/ai', '/admin/ai/', '/news'])('keeps the page layout and footer through a delayed lazy load: %s', async path => {
  const aiRoute = path !== '/news'
  let finish!: (value: { default: ComponentType }) => void
  const module = new Promise<{ default: ComponentType }>(resolve => { finish = resolve })
  const Page = lazy(() => module)
  router = createMemoryRouter([{ path: '/', element: <App />, children: [
    { path: aiRoute ? 'admin/ai' : 'news', element: <Page />, handle: { title: aiRoute ? 'AI 助手' : '技术资讯' } },
  ] }], { initialEntries: [path] })
  await act(async () => root.render(<RouterProvider router={router!} />))
  const main = container.querySelector('main')!
  const transition = main.querySelector('.page-transition')!
  const loading = main.querySelector('[role="status"][aria-busy="true"]')!
  const frame = loading.parentElement!
  const footer = container.querySelector('.site-footer')!
  expect(container.querySelector('.studio-shell')?.getAttribute('data-workspace')).toBe(aiRoute ? 'ai' : null)
  if (aiRoute) expect(container.querySelector('a[href="/admin/articles"]')?.classList.contains('active')).toBe(false)
  expect(loading).not.toBeNull()
  expect(loading.closest('.page-transition')).toBe(transition)
  expect(frame.classList.contains('container')).toBe(true)
  expect(frame.classList.contains('ai-page')).toBe(aiRoute)
  expect(main.querySelectorAll('.page-transition')).toHaveLength(1)
  expect(footer).not.toBeNull()
  await act(async () => { finish({ default: () => <section data-testid="loaded-page">页面已加载</section> }); await module })
  expect(main.querySelector('[aria-busy="true"]')).toBeNull()
  expect(main.querySelector('.page-transition')).toBe(transition)
  expect(main.querySelector('[data-testid="loaded-page"]')?.parentElement).toBe(transition)
  expect(frame.isConnected).toBe(false)
  expect(container.querySelector('.site-footer')).toBe(footer)
})
