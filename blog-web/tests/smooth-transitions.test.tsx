import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useResource } from '../src/hooks/useResource'
import NewsView from '../src/views/NewsView'
import HomeView from '../src/views/HomeView'
import AccountsView from '../src/views/AccountsView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

vi.mock('../src/components/WeatherCard', () => ({ default: () => null }))
vi.mock('../src/components/DailyQuoteCard', () => ({ default: () => null }))

let container: HTMLDivElement
let root: Root
let router: ReturnType<typeof createMemoryRouter> | undefined
const reply = (data: unknown, code = 200, msg = '') =>
  new Response(JSON.stringify({ code, data, msg }), { headers: { 'Content-Type': 'application/json' } })

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (cause: unknown) => void
  const promise = new Promise<T>((ok, fail) => { resolve = ok; reject = fail })
  return { promise, resolve, reject }
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false; this.dispatchEvent(new Event('close')) } },
  })
  clearSession('user')
  clearSession('admin')
  setLocale('zh-CN')
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount())
  router?.dispose()
  router = undefined
  container.remove()
  clearSession('admin')
  clearSession('user')
  setLocale('zh-CN')
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('useResource keepPreviousKey fail-closed boundary (B2 & B3)', () => {
  it('retains prior data under the same keepPreviousKey, clears immediately when scope changes, and clears on error', async () => {
    const first = deferred<string>()
    const second = deferred<string>()
    const third = deferred<string>()
    const fourth = deferred<string>()
    const load1 = () => first.promise
    const load2 = () => second.promise
    const load3 = () => third.promise
    const load4 = () => fourth.promise

    function Probe({ load, scope }: { load: (signal: AbortSignal) => Promise<string>; scope: string }) {
      const res = useResource(load, { keepPreviousKey: scope })
      return <div data-pending={String(res.pending)} data-updating={String(res.updating)} data-error={res.error}>{res.data || 'EMPTY'}</div>
    }

    await act(async () => root.render(<Probe load={load1} scope="admin-A" />))
    expect(container.querySelector('div')?.dataset.pending).toBe('true')
    await act(async () => first.resolve('data-page-1'))
    expect(container.textContent).toBe('data-page-1')

    // 同身份/同权限范围切页：平滑保留上一页数据且标记 updating=true，不塌陷成 pending。
    await act(async () => root.render(<Probe load={load2} scope="admin-A" />))
    expect(container.textContent).toBe('data-page-1')
    expect(container.querySelector('div')?.dataset.pending).toBe('false')
    expect(container.querySelector('div')?.dataset.updating).toBe('true')
    await act(async () => second.resolve('data-page-2'))
    expect(container.textContent).toBe('data-page-2')
    expect(container.querySelector('div')?.dataset.updating).toBe('false')

    // 身份或权限范围变化（keepPreviousKey 变化）：必须立即 Fail-Closed 清空旧数据！
    await act(async () => root.render(<Probe load={load3} scope="admin-B" />))
    expect(container.textContent).toBe('EMPTY')
    expect(container.querySelector('div')?.dataset.pending).toBe('true')
    await act(async () => third.resolve('data-admin-B'))
    expect(container.textContent).toBe('data-admin-B')

    // 同范围下新请求失败：不能继续冒充旧数据属于失败的筛选，必须清空并展示错误。
    await act(async () => root.render(<Probe load={load4} scope="admin-B" />))
    expect(container.textContent).toBe('data-admin-B')
    await act(async () => fourth.reject(new Error('network boom')))
    expect(container.textContent).toBe('EMPTY')
    expect(container.querySelector('div')?.dataset.error).toContain('network boom')
  })
})

describe('NewsView smooth filter switching & error boundary (B1)', () => {
  const makeNews = (title: string) => ({
    list: [{ id: title, source_id: 'go-blog', topic: 'go', title, summary: 'summary', url: 'https://go.dev/blog/a', published_at: '2026-12-20T00:00:00Z' }],
    sources: [{ id: 'go-blog', name: 'Go Blog', topic: 'go', url: 'https://go.dev/blog/', last_success: '2026-12-20T00:00:00Z', stale: false }],
    total: 1, page: 1, pages: 1, checked_at: '2026-12-20T00:00:00Z', refreshing: false,
  })

  it('keeps prior news cards dimmed while switching view without loading collapse, and shows error when new view fails', async () => {
    const second = deferred<Response>()
    const third = deferred<Response>()
    let calls = 0
    vi.stubGlobal('fetch', vi.fn(async () => {
      calls += 1
      if (calls === 1) return reply(makeNews('First Focus Item'))
      if (calls === 2) return second.promise
      return third.promise
    }))

    router = createMemoryRouter([{ path: '/news', element: <NewsView /> }], { initialEntries: ['/news'] })
    await act(async () => root.render(<RouterProvider router={router!} />))
    expect(container.textContent).toContain('First Focus Item')

    // 切到「全部动态」：加载期间不出现 StatePanel loading，保留原列表并标 data-updating="true"。
    const allBtn = Array.from(container.querySelectorAll('button')).find(b => b.textContent === '全部动态')!
    await act(async () => allBtn.click())
    expect(container.querySelector('.state-panel')).toBeNull()
    expect(container.querySelector('.news-list-stage')?.getAttribute('data-updating')).toBe('true')
    expect(container.textContent).toContain('First Focus Item')

    await act(async () => { second.resolve(reply(makeNews('All Dynamic Item'))); await Promise.resolve() })
    expect(container.textContent).toContain('All Dynamic Item')
    expect(container.querySelector('.news-list-stage')?.getAttribute('data-updating')).toBeNull()

    // 切到「GitHub 发现」且该请求失败：清除旧 Tab 数据并展示错误态，绝不张冠李戴。
    const ghBtn = Array.from(container.querySelectorAll('button')).find(b => b.textContent === 'GitHub 发现')!
    await act(async () => ghBtn.click())
    await act(async () => { third.resolve(reply(null, 500, '资讯上游异常')); await Promise.resolve() })
    expect(container.textContent).not.toContain('All Dynamic Item')
    expect(container.querySelector('.state-panel')?.textContent).toContain('服务暂时不可用')
  })
})

describe('HomeView & AccountsView smooth transitions (B2 & B4)', () => {
  it('B2: keeps article cards and pagination mounted while switching category on HomeView', async () => {
    const secondPage = deferred<Response>()
    let articleCalls = 0
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/category/listCategory')) {
        return reply({ list: [{ id: 1, name: 'GoLang', sort: 0, status: 1 }], total: 1, pages: 1, pageNum: 1, pageSize: 50 })
      }
      articleCalls += 1
      if (articleCalls === 1) {
        return reply({ list: [{ id: 10, title: '全部里的文章', category_id: 1, cover: '', summary: '', is_top: 0, publish_at: null, author: null }], total: 12, pages: 2, pageNum: 1, pageSize: 6 })
      }
      return secondPage.promise
    }))

    router = createMemoryRouter([{ path: '/', element: <HomeView /> }], { initialEntries: ['/'] })
    await act(async () => root.render(<RouterProvider router={router!} />))
    expect(container.textContent).toContain('全部里的文章')

    const goBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('.filter-row button')).find(b => b.textContent === 'GoLang')!
    await act(async () => goBtn.click())
    expect(container.querySelector('.article-list')?.getAttribute('data-updating')).toBe('true')
    expect(container.textContent).toContain('全部里的文章')
    expect(container.querySelector('.pagination')).not.toBeNull()

    await act(async () => {
      secondPage.resolve(reply({ list: [{ id: 11, title: 'Go 专题文章', category_id: 1, cover: '', summary: '', is_top: 0, publish_at: null, author: null }], total: 1, pages: 1, pageNum: 1, pageSize: 6 }))
      await Promise.resolve()
    })
    expect(container.textContent).toContain('Go 专题文章')
    expect(container.querySelector('.article-list')?.getAttribute('data-updating')).toBeNull()
  })

  it('B4: retains page 1 rows dimmed while flipping to page 2 in AccountsView without collapsing table', async () => {
    const ownerProfile = {
      id: 8, admin_name: 'super_owner', avatar: '', role: 0 as const, status: 1 as const,
      permissions: ['users.read', 'users.status'], article_scope: 'all', is_owner: true,
    }
    saveSession('admin', { token: 'owner-tok', expire: '', data: ownerProfile as never })
    const page2 = deferred<Response>()
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/admin/getInfo')) return reply(ownerProfile)
      if (url.includes('page=2')) return page2.promise
      return reply({
        list: [{ id: 101, nick_name: 'first_page_user', avatar: '', status: 1, create_at: '2026-12-20T00:00:00Z' }],
        total: 15, page: 1, page_size: 10,
      })
    }))

    router = createMemoryRouter([{ path: '/admin/users', element: <AccountsView kind="users" /> }], { initialEntries: ['/admin/users'] })
    await act(async () => root.render(<RouterProvider router={router!} />))
    expect(container.textContent).toContain('first_page_user')

    const nextBtn = Array.from(container.querySelectorAll<HTMLButtonElement>('.pagination button')).find(b => b.textContent?.includes('下一页') || b.textContent?.trim() === '2')!
    await act(async () => nextBtn.click())
    expect(container.querySelector('.account-table-wrap')?.getAttribute('data-updating')).toBe('true')
    expect(container.textContent).toContain('first_page_user')

    await act(async () => {
      page2.resolve(reply({
        list: [{ id: 202, nick_name: 'second_page_user', avatar: '', status: 1, create_at: '2026-12-20T00:00:00Z' }],
        total: 15, page: 2, page_size: 10,
      }))
      await Promise.resolve()
    })
    expect(container.textContent).toContain('second_page_user')
    expect(container.querySelector('.account-table-wrap')?.getAttribute('data-updating')).toBeNull()
  })
})
