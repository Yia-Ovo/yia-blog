import { useLayoutEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { useI18n } from '../i18n'
import UiIcon from './UiIcon'

function fixedScrollPanel() {
  return document.querySelector<HTMLElement>('.studio-shell[data-workspace="dashboard"] .dashboard-content, .studio-shell[data-workspace="auth"] #main')
}

// 服务详情不显示滚动控件；其他页面继续显示阅读进度和回顶。
export default function PageScrollProgress() {
  const { t } = useI18n()
  const location = useLocation()
  const isTrafficDetails = /^\/dashboard\/traffic\/?$/.test(location.pathname)
  const isAI = /^\/admin\/ai\/?$/.test(location.pathname)
  const progress = useRef<HTMLDivElement>(null)
  const [showTop, setShowTop] = useState(false)

  useLayoutEffect(() => {
    if (isTrafficDetails || isAI) { setShowTop(false); return }
    let frame = 0
    let disposed = false
    let observer: ResizeObserver | null = null
    let observedPanel: HTMLElement | null = null
    let observedContent: Element | null = null
    const update = () => {
      frame = 0
      if (disposed) return
      const panel = fixedScrollPanel()
      if (observer && panel && (panel !== observedPanel || panel.firstElementChild !== observedContent)) {
        if (observedPanel) observer.unobserve?.(observedPanel)
        if (observedContent) observer.unobserve?.(observedContent)
        observedPanel = panel; observedContent = panel.firstElementChild
        observer.observe(panel)
        if (observedContent) observer.observe(observedContent)
      }
      const page = panel || document.scrollingElement || document.documentElement
      const maximum = Math.max(0, page.scrollHeight - page.clientHeight)
      const offset = Math.max(0, page.scrollTop)
      if (progress.current) {
        progress.current.hidden = maximum === 0
        progress.current.style.transform = `scaleX(${maximum ? Math.min(1, offset / maximum) : 0})`
      }
      setShowTop(maximum > 0 && offset > 300)
    }
    const schedule = () => { if (!disposed && !frame) frame = requestAnimationFrame(update) }
    // 路由恢复位置、异步内容和切灯改变高度后重新读取。
    schedule()
    window.addEventListener('scroll', schedule, { passive: true, capture: true })
    window.addEventListener('resize', schedule)
    observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(schedule)
    observer?.observe(document.body)
    const main = document.getElementById('main')
    if (main) observer?.observe(main)
    const content = main?.querySelector('.page-transition')
    if (content) observer?.observe(content)
    const dashboardMain = document.querySelector('.studio-shell[data-workspace="dashboard"] #main')
    const mutations = dashboardMain ? new MutationObserver(schedule) : null
    if (dashboardMain) mutations?.observe(dashboardMain, { childList: true, subtree: true })
    return () => {
      disposed = true
      cancelAnimationFrame(frame)
      window.removeEventListener('scroll', schedule, true)
      window.removeEventListener('resize', schedule)
      observer?.disconnect()
      mutations?.disconnect()
    }
  }, [location.key, isTrafficDetails, isAI])

  function toTop() {
    // 按钮回顶后会消失，把键盘焦点交还正文。
    const panel = fixedScrollPanel()
    const focusTarget = panel || document.getElementById('main')
    focusTarget?.focus({ preventScroll: true })
    const options: ScrollToOptions = { top: 0, behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' }
    if (panel) panel.scrollTo(options)
    else window.scrollTo(options)
  }

  return isTrafficDetails || isAI ? null : <>
    <div ref={progress} className="page-scroll-progress" aria-hidden="true" hidden />
    {showTop && <button type="button" className="page-back-top" aria-label={t('回到顶部')} data-tooltip={t('回到顶部')} onClick={toTop}><UiIcon name="up" size={19} /></button>}
  </>
}
