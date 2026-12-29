import { useLayoutEffect, useRef, type DependencyList } from 'react'
import useAILatestButton from './useAILatestButton'

/**
 * 项目互通回答区滚动：回答增长时跟随底部，真实手动上滚暂停，回到 32px 内恢复。
 * 跟随依赖由调用方显式传入，跟随正文、工具和连接状态等页面信号更新。
 */
export default function useAIProjectScrollFollow(scope: string, followDeps: DependencyList) {
  const paneRef = useRef<HTMLDivElement>(null)
  const contentRef = useRef<HTMLDivElement>(null)
  const progressRef = useRef<HTMLDivElement>(null)
  const scrollIntent = useRef<'bottom' | 'manual'>('bottom')
  const lastProgrammaticTop = useRef<number | null>(null)
  const { showLatest, resetLatest, updateLatest, markUserScroll, markScrollKey, markScrollbarScroll } = useAILatestButton(paneRef, scope)

  const setPaneScrollTop = (pane: HTMLDivElement, nextTop: number) => {
    pane.scrollTop = nextTop
    lastProgrammaticTop.current = Math.round(pane.scrollTop)
  }

  const updateScroll = (fromUserScroll = false) => {
    const pane = paneRef.current
    if (!pane) return
    const maximum = Math.max(0, pane.scrollHeight - pane.clientHeight)
    if (progressRef.current) {
      progressRef.current.hidden = maximum === 0
      progressRef.current.style.transform = `scaleX(${maximum ? Math.max(0, Math.min(1, pane.scrollTop / maximum)) : 0})`
    }
    const distanceFromBottom = pane.scrollHeight - pane.clientHeight - pane.scrollTop
    const programmatic = fromUserScroll && lastProgrammaticTop.current !== null && Math.abs(pane.scrollTop - lastProgrammaticTop.current) <= 2
    const manual = updateLatest(fromUserScroll && !programmatic)
    if (fromUserScroll) {
      if (programmatic) {
        lastProgrammaticTop.current = null
        return
      }
      lastProgrammaticTop.current = null
      if (manual) scrollIntent.current = distanceFromBottom <= 32 ? 'bottom' : 'manual'
    }
  }

  const followContent = useRef<() => void>(() => {})
  followContent.current = () => {
    const pane = paneRef.current
    if (!pane) return
    if (scrollIntent.current === 'bottom') setPaneScrollTop(pane, pane.scrollHeight)
    updateScroll(false)
  }

  const jumpToLatest = () => {
    resetLatest()
    scrollIntent.current = 'bottom'
    const pane = paneRef.current
    if (!pane) return
    if (pane.scrollTo) pane.scrollTo({ top: pane.scrollHeight, behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
    else pane.scrollTop = pane.scrollHeight
  }

  const startFollowing = () => { resetLatest(); scrollIntent.current = 'bottom' }
  const pauseFollow = () => { resetLatest(); scrollIntent.current = 'manual' }

  useLayoutEffect(() => {
    scrollIntent.current = 'bottom'
    lastProgrammaticTop.current = null
  }, [scope])

  useLayoutEffect(() => { followContent.current() }, followDeps)

  // 工具展开、审批与异步正文排版也会改变高度，不以文字长度判断是否跟随。
  useLayoutEffect(() => {
    const pane = paneRef.current, contentNode = contentRef.current
    if (!pane || !contentNode || typeof ResizeObserver === 'undefined') return
    let active = true, frame: number | null = null
    const observer = new ResizeObserver(() => {
      if (!active || frame !== null) return
      frame = window.requestAnimationFrame(() => {
        frame = null
        if (active) followContent.current()
      })
    })
    observer.observe(contentNode); observer.observe(pane)
    return () => {
      active = false; observer.disconnect()
      if (frame !== null) window.cancelAnimationFrame(frame)
    }
  }, [scope])

  return { paneRef, contentRef, progressRef, programmaticTopRef: lastProgrammaticTop, showLatest, updateScroll, jumpToLatest, startFollowing, pauseFollow, markUserScroll, markScrollKey, markScrollbarScroll }
}
