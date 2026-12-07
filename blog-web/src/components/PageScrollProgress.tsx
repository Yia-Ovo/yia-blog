import { useLayoutEffect, useRef, useState } from 'react'
import { useLocation } from 'react-router-dom'
import { useI18n } from '../i18n'
import UiIcon from './UiIcon'

// 普通页面与缩小后的登录正文共用顶部阅读进度。
export default function PageScrollProgress() {
  const { t } = useI18n()
  const location = useLocation()
  const progress = useRef<HTMLDivElement>(null)
  const [showTop, setShowTop] = useState(false)

  useLayoutEffect(() => {
    let frame = 0
    const update = () => {
      frame = 0
      const page = document.querySelector<HTMLElement>('.studio-shell[data-workspace="auth"] #main') || document.scrollingElement || document.documentElement
      const maximum = Math.max(0, page.scrollHeight - page.clientHeight)
      const offset = Math.max(0, page.scrollTop)
      if (progress.current) {
        progress.current.hidden = maximum === 0
        progress.current.style.transform = `scaleX(${maximum ? Math.min(1, offset / maximum) : 0})`
      }
      setShowTop(maximum > 0 && offset > 300)
    }
    const schedule = () => { if (!frame) frame = requestAnimationFrame(update) }
    // 路由恢复位置、异步内容和切灯改变高度后重新读取。
    schedule()
    window.addEventListener('scroll', schedule, { passive: true, capture: true })
    window.addEventListener('resize', schedule)
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(schedule)
    observer?.observe(document.body)
    const main = document.getElementById('main')
    if (main) observer?.observe(main)
    const content = main?.querySelector('.page-transition')
    if (content) observer?.observe(content)
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('scroll', schedule, true)
      window.removeEventListener('resize', schedule)
      observer?.disconnect()
    }
  }, [location.key])

  function toTop() {
    // 按钮回顶后会消失，把键盘焦点交还正文。
    document.getElementById('main')?.focus({ preventScroll: true })
    const options: ScrollToOptions = { top: 0, behavior: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' }
    const panel = document.querySelector<HTMLElement>('.studio-shell[data-workspace="auth"] #main')
    if (panel) panel.scrollTo(options)
    else window.scrollTo(options)
  }

  return <>
    <div ref={progress} className="page-scroll-progress" aria-hidden="true" hidden />
    {showTop && <button type="button" className="page-back-top" aria-label={t('回到顶部')} title={t('回到顶部')} onClick={toTop}><UiIcon name="up" size={19} /></button>}
  </>
}
