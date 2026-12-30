import type { Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

type Core = typeof import('../src/i18n')
type Locale = Core['locales'][number]
type ModuleID = Parameters<Core['registerMessages']>[0]
type Translations = { en: string; ja: string; vi: string }
type DataRouter = ReturnType<typeof import('react-router-dom')['createMemoryRouter']>

let core: Core
let react: typeof import('react')
let createRoot: typeof import('react-dom/client')['createRoot']
let container: HTMLDivElement
let root: Root | undefined
let router: DataRouter | undefined
let unsubscribe: (() => void) | undefined

const translated = (label: string): Translations => ({ en: `${label} English`, ja: `${label} 日本語`, vi: `${label} Tiếng Việt` })

beforeEach(() => {
  // 每轮仅重新加载核心，避免其他测试的页面注册掩盖首页缺词。
  vi.resetModules()
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  localStorage.clear(); sessionStorage.clear()
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: null }))))
  vi.stubGlobal('matchMedia', vi.fn((query: string) => ({
    matches: query === '(max-width: 760px)', media: query,
    addEventListener: vi.fn(), removeEventListener: vi.fn(),
  })))
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
  container = document.createElement('div')
  document.body.append(container)
})

afterEach(async () => {
  if (root) await react.act(async () => root!.unmount())
  router?.dispose()
  unsubscribe?.()
  container.remove()
  root = undefined; router = undefined; unsubscribe = undefined
  localStorage.clear(); sessionStorage.clear()
  vi.restoreAllMocks(); vi.unstubAllGlobals()
})

async function loadCore(locale: Locale = 'en') {
  localStorage.setItem('yia.locale', locale)
  // React 与核心必须来自同一轮模块缓存，避免重置模块后的 Hook 身份不一致。
  const loaded = await Promise.all([import('react'), import('react-dom/client'), import('../src/i18n')])
  react = loaded[0]; createRoot = loaded[1].createRoot; core = loaded[2]
}

const moduleOnlyMessages = [
  '帮我分析博客首次访问慢的原因，给出修改方案。',
  '近 30 天活跃项目按累计 Star 排序；新项目收录近 90 天创建的 AI 仓库。',
  '回到内容工作台',
  '请先恢复或放弃已有的本机暂存。',
  '监控接入后开放。',
  '阅读记录仅保存在当前浏览器，记录上次打开的章节。',
]

it.each(['en', 'ja', 'vi'] as const)('translates the initial shell and AI grip in %s without loading page dictionaries', async locale => {
  await loadCore(locale)
  expect(core.getLocale()).toBe(locale)
  expect(document.documentElement.lang).toBe(locale)
  const shellMessages = ['文章', '小说', '技术资讯', '我的创作', '管理', 'AI 助手', '数据看板', '主导航',
    '打开控制面板', '关闭控制面板', '控制面板', '从右上角向左下滑动，打开控制面板。', '全部', '正在处理…']
  for (const source of shellMessages) {
    expect(Object.hasOwn(core.messages, source), source).toBe(true)
    expect(core.t(source), source).toBe(core.messages[source]![locale])
    expect(core.t(source).trim(), source).not.toBe('')
  }
  for (const source of moduleOnlyMessages) {
    expect(Object.hasOwn(core.messages, source), source).toBe(false)
    expect(core.t(source)).toBe(source)
  }

  // 实际路由入口也只创建懒组件，不能意外同步导入页面词典。
  const { router: initialRouter } = await import('../src/router')
  initialRouter.dispose()
  for (const source of moduleOnlyMessages) expect(Object.hasOwn(core.messages, source), source).toBe(false)

  // 只挂公共外壳与普通元素组成的路由，不导入 AI、资讯或账号页面。
  const [{ default: App }, { createMemoryRouter, RouterProvider }, { saveSession }] = await Promise.all([
    import('../src/App'), import('react-router-dom'), import('../src/stores/session'),
  ])
  saveSession('admin', { token: 'registration-test-admin', expire: '', data: { id: 1, admin_name: 'Fixture', role: 0, status: 1, avatar: '' } })
  const h = react.createElement
  router = createMemoryRouter([{ path: '/', element: h(App), children: [
    { index: true, element: h('section', null, 'Home fixture'), handle: { title: '文章' } },
    { path: 'admin/ai', element: h('section', null, 'AI fixture'), handle: { title: 'AI 助手' } },
  ] }])
  root = createRoot(container)
  await react.act(async () => root!.render(h(RouterProvider, { router: router! })))
  expect(container.querySelector('a[href="/news"]')?.textContent).toContain(core.t('技术资讯'))
  expect(container.querySelector('a[href="/admin/ai"]')?.textContent).toContain(core.t('AI 助手'))
  await react.act(async () => { await router!.navigate('/admin/ai/'); await import('../src/components/AIMobileMenu') })
  expect(container.querySelector('.ai-mobile-menu-trigger')?.getAttribute('aria-label')).toBe(core.t('打开控制面板'))
  expect(container.querySelector('.site-footer')).not.toBeNull()
  for (const source of moduleOnlyMessages) expect(Object.hasOwn(core.messages, source), source).toBe(false)
})

const pageEntries = [
  { name: '小说', load: () => import('../src/views/NovelView'), source: '阅读记录仅保存在当前浏览器，记录上次打开的章节。' },
  { name: '资讯', load: () => import('../src/views/NewsView'), source: '近 30 天活跃项目按累计 Star 排序；新项目收录近 90 天创建的 AI 仓库。' },
  { name: 'AI', load: () => import('../src/views/AIView'), source: '帮我分析博客首次访问慢的原因，给出修改方案。' },
  { name: '登录', load: () => import('../src/views/AuthView'), source: '创建账号，开始阅读、交流与写作。' },
  { name: '文章管理', load: () => import('../src/views/ArticlesView'), source: '在这里继续草稿，或管理已经发布的记录。' },
  { name: '个人资料', load: () => import('../src/views/ProfileView'), source: '给你的记录，添上熟悉的面孔。' },
  { name: '评论审核', load: () => import('../src/views/ModerationView'), source: '仔细读过每一条留言，再决定是否公开。' },
  { name: '分类管理', load: () => import('../src/views/CategoriesView'), source: '分类已更新。' },
  { name: '编辑器', load: () => import('../src/views/EditorView'), source: '请先恢复或放弃已有的本机暂存。' },
  { name: '看板公告', load: () => import('../src/components/HomeUpdates'), source: '监控接入后开放。' },
]

it.each(pageEntries)('registers $name messages before the lazy module becomes renderable', async ({ load, source }) => {
  await loadCore()
  expect(Object.hasOwn(core.messages, source)).toBe(false)
  const page = await load()
  expect(typeof page.default).toBe('function')
  expect(Object.hasOwn(core.messages, source)).toBe(true)
  for (const locale of ['en', 'ja', 'vi'] as const) {
    core.setLocale(locale)
    expect(core.t(source)).toBe(core.messages[source]![locale])
    expect(core.t(source)).not.toBe(source)
  }
})

it('updates mounted translations at the same locale without replacing input, focus or component state', async () => {
  await loadCore()
  let mounts = 0, cleanups = 0, renders = 0
  const source = '注册完成后才出现的说明'
  function Probe() {
    const { t, locale } = core.useI18n()
    const [value, setValue] = react.useState('未保存的正文')
    renders++
    react.useEffect(() => { mounts++; return () => { cleanups++ } }, [])
    return react.createElement('div', null,
      react.createElement('output', { className: 'translation', 'data-locale': locale }, t(source)),
      react.createElement('input', { value, onChange: (event: import('react').ChangeEvent<HTMLInputElement>) => setValue(event.currentTarget.value) }))
  }
  root = createRoot(container)
  await react.act(async () => root!.render(react.createElement(Probe)))
  const input = container.querySelector('input')!
  await react.act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, '继续输入的草稿')
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
  input.focus()
  expect(container.querySelector('output')?.textContent).toBe(source)
  const change = vi.fn()
  unsubscribe = core.subscribeLocale(change)
  const entries = { [source]: translated('Registered') }
  await react.act(async () => core.registerMessages('ai', entries))
  expect(container.querySelector('output')?.textContent).toBe('Registered English')
  expect(container.querySelector('output')?.getAttribute('data-locale')).toBe('en')
  expect(container.querySelector('input')).toBe(input)
  expect(input.value).toBe('继续输入的草稿')
  expect(document.activeElement).toBe(input)
  expect(mounts).toBe(1); expect(cleanups).toBe(0)
  expect(change).toHaveBeenCalledOnce()
  const rendered = renders
  await react.act(async () => core.registerMessages('ai', { [source]: { ...entries[source] } }))
  expect(change).toHaveBeenCalledOnce()
  expect(renders).toBe(rendered)
})

it.each([
  { order: ['news', 'ai', 'homeUpdates', 'account', 'editor'] as ModuleID[] },
  { order: ['editor', 'account', 'homeUpdates', 'ai', 'news'] as ModuleID[] },
])('keeps shared and module precedence independent of load order: $order', async ({ order }) => {
  await loadCore()
  const sharedLabel = core.t('写文章')
  for (const moduleID of order) {
    core.registerMessages(moduleID, {
      '模块之间共用的标签': translated(moduleID),
      '写文章': translated(`Incorrect ${moduleID}`),
    })
    expect(core.t('写文章')).toBe(sharedLabel)
  }
  expect(core.t('模块之间共用的标签')).toBe('editor English')
})

it('replaces a namespace during hot updates and removes stale keys without losing other modules', async () => {
  await loadCore()
  core.registerMessages('news', { '资讯模块仍在使用的说明': translated('News') })
  core.registerMessages('ai', { '已经移除的旧说明': translated('Old'), '保留但修改的说明': translated('Version 1') })
  expect(core.t('已经移除的旧说明')).toBe('Old English')
  core.registerMessages('ai', { '新加入的说明': translated('New'), '保留但修改的说明': translated('Version 2') })
  expect(Object.hasOwn(core.messages, '已经移除的旧说明')).toBe(false)
  expect(core.t('已经移除的旧说明')).toBe('已经移除的旧说明')
  expect(core.t('保留但修改的说明')).toBe('Version 2 English')
  expect(core.t('新加入的说明')).toBe('New English')
  expect(core.t('资讯模块仍在使用的说明')).toBe('News English')
})
