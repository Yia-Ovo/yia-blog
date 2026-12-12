import { useLayoutEffect } from 'react'

// 使用实际可见高度，让聊天框随手机键盘和浏览器栏变化。
export default function useAIViewport() {
  useLayoutEffect(() => {
    const style = document.documentElement.style
    const heightProperty = '--ai-viewport-height'
    const topProperty = '--ai-viewport-top'
    const previous = [heightProperty, topProperty].map(property => ({ property, value: style.getPropertyValue(property), priority: style.getPropertyPriority(property) }))
    const viewport = window.visualViewport
    let frame = 0

    const update = () => {
      frame = 0
      // 键盘会同时缩短并平移可见窗口；缩放时保留浏览器原生平移，不追着重排。
      const followsViewport = viewport && Math.abs((viewport.scale ?? 1) - 1) < 0.01
      const height = followsViewport && Number.isFinite(viewport.height) && viewport.height > 0 ? viewport.height : window.innerHeight
      const top = followsViewport && Number.isFinite(viewport.offsetTop) ? Math.max(0, viewport.offsetTop) : 0
      style.setProperty(heightProperty, `${height}px`)
      style.setProperty(topProperty, `${top}px`)
    }
    const schedule = () => { if (!frame) frame = requestAnimationFrame(update) }
    update()
    window.addEventListener('resize', schedule)
    window.addEventListener('scroll', schedule)
    viewport?.addEventListener('resize', schedule)
    viewport?.addEventListener('scroll', schedule)
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('resize', schedule)
      window.removeEventListener('scroll', schedule)
      viewport?.removeEventListener('resize', schedule)
      viewport?.removeEventListener('scroll', schedule)
      for (const { property, value, priority } of previous) {
        if (value) style.setProperty(property, value, priority)
        else style.removeProperty(property)
      }
    }
  }, [])
}
