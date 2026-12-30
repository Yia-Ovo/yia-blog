import { useI18n } from './i18n'
import { Suspense, lazy, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { flushSync } from 'react-dom'
import { Link, NavLink, Outlet, ScrollRestoration, useLocation, useMatches } from 'react-router-dom'
import { authApi } from './api'
import { ApiError, errorMessage } from './api/http'
import type { Identity } from './api/types'
import { useMutation } from './hooks/useMutation'
import { useSessions } from './hooks/useSessions'
import { useDailyAppearance } from './hooks/useDailyAppearance'
import useScrollActivity from './hooks/useScrollActivity'
import useMediaQuery from './hooks/useMediaQuery'
import useAuthViewport from './hooks/useAuthViewport'
import useDashboardViewport from './hooks/useDashboardViewport'
import './styles/dashboard-workspace.css'
import { logConsoleEasterEgg } from './lib/consoleEasterEgg'
import { clearSession } from './stores/session'
import { notify } from './stores/notice'
import { LeaveGuardContext } from './components/LeaveGuardContext'
import StatePanel from './components/StatePanel'
import NoticeToast from './components/NoticeToast'
import UiIcon from './components/UiIcon'
import Avatar from './components/Avatar'
import LanguageSwitcher from './components/LanguageSwitcher'
import PageScrollProgress from './components/PageScrollProgress'
import GlobalTooltip from './components/GlobalTooltip'
import { AIWorkspaceLayoutContext, type AIWorkspaceDraft } from './components/AIWorkspaceLayoutContext'
import './styles/ai-focus-workspace.css'
import { adminWorkspace, hasAdminPermission } from './lib/adminPermissions'


const AIMobileMenu = lazy(() => import('./components/AIMobileMenu'))

export default function App() {
  const { t } = useI18n()
  const location = useLocation()
  const matches = useMatches()
  const sessions = useSessions()
  const sidebarScroll = useScrollActivity<HTMLElement>()
  const { busy, run } = useMutation()
  const [theme, setTheme] = useState<'dark' | 'light'>(() => {
    try { return localStorage.getItem('yia.theme') === 'light' ? 'light' : 'dark' } catch { return 'dark' }
  })
  const [aiFocus, setAIFocus] = useState(false)
  const aiDraft = useRef<AIWorkspaceDraft | null>(null)
  const draftIdentity = useRef('')
  if (draftIdentity.current !== (sessions.admin?.token || '')) {
    draftIdentity.current = sessions.admin?.token || ''
    aiDraft.current = null
  }
  useLayoutEffect(() => {
    document.documentElement.dataset.theme = theme
    try { localStorage.setItem('yia.theme', theme) } catch { /* 禁用存储时仍可在当前页面切换外观。 */ }
  }, [theme])
  const appearance = useDailyAppearance(theme)
  useEffect(() => { logConsoleEasterEgg() }, [appearance, theme])
  const themeTransition = useRef<ViewTransition | null>(null)
  const layoutSwitch = useRef(0)
  const themeSwitch = useRef(0)

  function toggleTheme() {
    const root = document.documentElement
    const update = () => {
      // 两种排版高度不同，切灯时保留正在读的段落或文章卡片位置。
      const top = Math.max(0, document.querySelector('.site-header')?.getBoundingClientRect().bottom || 0)
      const visible = window.scrollY > 0 ? Array.from(document.querySelectorAll<HTMLElement>('.reading-page--editorial .prose > *, .home-page--editorial .article-card')).filter(element => {
        const box = element.getBoundingClientRect()
        return box.bottom > top + 12 && box.top < window.innerHeight
      }) : []
      const anchor = visible.find(element => element.getBoundingClientRect().top >= top + 12) || visible[0]
      const offset = anchor?.getBoundingClientRect().top
      const token = anchor ? ++layoutSwitch.current : layoutSwitch.current
      if (anchor) document.documentElement.dataset.layoutSwitch = String(token)
      flushSync(() => setTheme(current => current === 'dark' ? 'light' : 'dark'))
      if (anchor?.isConnected && offset !== undefined) {
        const delta = anchor.getBoundingClientRect().top - offset
        if (delta) window.scrollBy({ top: delta, behavior: 'instant' })
      }
      if (anchor) requestAnimationFrame(() => requestAnimationFrame(() => {
        // 布局稳定后恢复浏览器定位，连续切换只由最新一次释放。
        if (layoutSwitch.current === token) delete document.documentElement.dataset.layoutSwitch
      }))
    }
    if (!document.startViewTransition || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
      const token = ++themeSwitch.current
      root.dataset.themeSwitching = 'true'
      update()
      // 保持到本次绘制结束，确保样式重算时局部过渡仍被禁用。
      requestAnimationFrame(() => requestAnimationFrame(() => {
        if (themeSwitch.current === token) delete root.dataset.themeSwitching
      }))
      return
    }
    themeTransition.current?.skipTransition()
    const token = ++themeSwitch.current
    // 先提交新主题，再让整页快照淡入，避免各块颜色逐个跳变。
    const transition = document.startViewTransition(() => {
      root.dataset.themeSwitching = 'true'
      update()
    })
    themeTransition.current = transition
    const settled = () => {
      if (themeTransition.current !== transition) return
      themeTransition.current = null
      if (themeSwitch.current === token) delete root.dataset.themeSwitching
    }
    void transition.ready.catch(() => { /* 连续切换时，旧快照被主动跳过。 */ })
    void transition.finished.then(settled, settled)
  }
  const leaveGuard = useRef<(() => boolean) | null>(null)
  const registerLeaveGuard = useCallback((guard: () => boolean) => {
    leaveGuard.current = guard
    return () => { if (leaveGuard.current === guard) leaveGuard.current = null }
  }, [])
  const title = t((matches.at(-1)?.handle as { title?: string } | undefined)?.title || '博客')
  useLayoutEffect(() => { document.title = `${title} · Yia` }, [title, location.pathname])

  function logout(identity: Identity) {
    if (busy || (leaveGuard.current && !leaveGuard.current())) return
    const token = sessions[identity]?.token
    void run(() => authApi.logout(identity), () => {
      clearSession(identity, token)
      notify('已退出登录。', 'logout')
    }, (cause) => {
      if (!(cause instanceof ApiError && cause.authExpired)) notify(errorMessage(cause), 'error')
    })
  }

  const adminArea = location.pathname.startsWith('/admin')
  const activeIdentity: Identity | null = adminArea ? (sessions.admin ? 'admin' : null) : sessions.user ? 'user' : sessions.admin ? 'admin' : null
  const managementPath = sessions.admin ? adminWorkspace(sessions.admin.profile) : '/admin/articles'
  const canWrite = activeIdentity !== 'admin' || hasAdminPermission(sessions.admin?.profile, 'article.write')
  const aiRoute = location.pathname === '/admin/ai' || location.pathname === '/admin/ai/'
  const aiWorkspace = Boolean(sessions.admin && aiRoute)
  const authWorkspace = ['/login', '/register', '/admin/login', '/me/profile', '/admin/profile'].includes(location.pathname.replace(/\/+$/, ''))
  const dashboardWorkspace = ['/dashboard', '/dashboard/traffic'].includes(location.pathname.replace(/\/+$/, ''))
  useAuthViewport(authWorkspace)
  useDashboardViewport(dashboardWorkspace)
  const mobileViewport = useMediaQuery('(max-width: 760px)')
  const mobileAI = aiWorkspace && mobileViewport
  const navigationLinks = <>
    <NavLink to="/" end><UiIcon name="book" /><span>{t('文章')}<small>{t('阅读与发现')}</small></span></NavLink>
    <NavLink to="/novels"><UiIcon name="book" /><span>{t('小说')}<small>{t('走进另一个世界')}</small></span></NavLink>
    <NavLink to="/news"><UiIcon name="activity" /><span>{t('技术资讯')}<small>{t('开发、AI 与工程实践')}</small></span></NavLink>
    <NavLink to="/me/articles" className={location.pathname.startsWith('/write') || location.pathname.startsWith('/me') ? 'active' : undefined}><UiIcon name="edit" /><span>{t('我的创作')}<small>{t('从一个想法开始')}</small></span></NavLink>
    <NavLink to={managementPath} className={adminArea && !aiRoute ? 'active' : undefined}><UiIcon name="folder" /><span>{t('管理')}<small>{t('整理内容与交流')}</small></span></NavLink>
    {sessions.admin && <NavLink to="/admin/ai"><UiIcon name="comment" /><span>{t('AI 助手')}<small>{t('对话与项目工作')}</small></span></NavLink>}
    <NavLink to="/dashboard"><UiIcon name="dashboard" /><span>{t('数据看板')}<small>{t('公告与服务信息')}</small></span></NavLink>
  </>
  const mainNavigation = <nav ref={mobileAI ? undefined : sidebarScroll} className="main-nav scrollbar-on-scroll" tabIndex={mobileAI ? undefined : 0} aria-label={t('主导航')}>{navigationLinks}</nav>
  const headerControls = <>
    <LanguageSwitcher />
    <button className="icon-button theme-toggle" aria-label={theme === 'dark' ? t('切换到浅色外观') : t('切换到深色外观')} data-tooltip={theme === 'dark' ? t('切换到浅色外观') : t('切换到深色外观')} onClick={toggleTheme}><UiIcon name={theme === 'dark' ? 'sun' : 'moon'} size={18} /></button>
    {activeIdentity === 'admin' && sessions.admin ? <>
      <Link className="account-profile" to="/admin/profile" aria-label={t('管理员个人资料')}><Avatar url={sessions.admin.profile.avatar} name={sessions.admin.profile.admin_name} /><span className="account-name">{sessions.admin.profile.admin_name}</span></Link>
      <button className="icon-button" disabled={busy} aria-label={t('退出管理员登录')} onClick={() => logout('admin')}><UiIcon name="logout" /></button>
    </> : activeIdentity === 'user' && sessions.user ? <>
      <Link className="account-profile" to="/me/profile" aria-label={t('用户个人资料')}><Avatar url={sessions.user.profile.avatar} name={sessions.user.profile.nick_name} /><span className="account-name">{sessions.user.profile.nick_name}</span></Link>
      <button className="icon-button" disabled={busy} aria-label={t('退出用户登录')} onClick={() => logout('user')}><UiIcon name="logout" /></button>
    </> : <Link className="login-link" to={adminArea ? '/admin/login' : '/login'}>{t('登录')}</Link>}
    {canWrite && <Link className="button primary small write-link" to={activeIdentity === 'admin' ? '/admin/articles/new' : '/write/new'}><UiIcon name="edit" size={16} />{t('写文章')}</Link>}
  </>
  return <LeaveGuardContext.Provider value={registerLeaveGuard}><AIWorkspaceLayoutContext.Provider value={{ focusMode: aiFocus, setFocusMode: setAIFocus, navigation: <nav className="main-nav" aria-label={t('主导航')}>{navigationLinks}</nav>, controls: headerControls, draftRef: aiDraft }}>
    <a className="skip-link" href="#main">{t("跳到正文")}</a>
    <div className="studio-shell" data-workspace={aiWorkspace ? 'ai' : authWorkspace ? 'auth' : dashboardWorkspace ? 'dashboard' : undefined} data-ai-mobile={mobileAI ? 'true' : undefined} data-ai-focus={aiWorkspace && aiFocus ? 'true' : undefined}>
    {mobileAI && <Suspense fallback={null}><AIMobileMenu navigation={mainNavigation} controls={headerControls} pathname={location.pathname} /></Suspense>}
    {!mobileAI && <aside className="site-sidebar" aria-label={t('你的记录空间')}>
      <Link className="brand" to="/" aria-label={t("Yia 博客首页")}><span>Yia<span className="brand-dot">.</span></span><small>JOURNAL</small></Link>
      <p className="nav-label">{t("你的记录空间")}</p>
      {mainNavigation}
      <div className="sidebar-bottom">
        {canWrite && <div className="sidebar-writing-note"><UiIcon name="edit" size={19} /><p>{t("给想法一点时间，")}<br />{t("也给它一个落脚点。")}</p><Link className="text-link" to={activeIdentity === 'admin' ? '/admin/articles/new' : '/write/new'}>{t("写下一篇记录")}<UiIcon name="arrow" size={15} /></Link></div>}
        <span className="sidebar-signature">Keep curious. Keep creating.<br/ > Ya yi ya hoo ~</span>
        <span className="sidebar-theme"><span className="tiny-dot" />{appearance ? t('每日拾色 · {date}', { date: appearance.date.slice(5).replace('-', '.') }) : theme === 'dark' ? t("暖夜咖啡") : t("暖纸日光")}</span>
      </div>
    </aside>}
    <div className="studio-workspace">
    {!mobileAI && <header className="site-header">
      <div className="container header-inner">
        <div className="page-breadcrumb"><span>Yia Journal</span><span aria-hidden="true">/</span><strong>{title}</strong></div>
        <div className="header-actions">
          {headerControls}
        </div>
      </div>
    </header>}
    <main id="main" tabIndex={-1}>
      <div className="page-transition" key={location.pathname}>
        <Suspense fallback={<div className={aiWorkspace ? 'container workspace-page ai-page' : dashboardWorkspace ? 'container workspace-page dashboard-workspace-page' : 'container'} style={aiWorkspace || dashboardWorkspace ? { justifyContent: 'center' } : undefined}><StatePanel kind="loading" /></div>}>
          <Outlet />
        </Suspense>
      </div>
    </main>
    <footer className="site-footer container"><Link className="footer-brand" to="/">Yia.</Link><span>{t("保持好奇，持续记录。")}</span><span className="footer-end">{t("用文字留下思考") + " · "}{new Date().getFullYear()}</span></footer>
    </div>
    </div>
    <NoticeToast />
    <PageScrollProgress />
    <GlobalTooltip scope={location.key} />
    <ScrollRestoration />
  </AIWorkspaceLayoutContext.Provider></LeaveGuardContext.Provider>
}
