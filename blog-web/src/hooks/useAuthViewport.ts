import { useLayoutEffect } from 'react'

// 登录外壳跟随实际可见高度，缩小窗口或软键盘出现时由正文内部承载滚动。
export default function useAuthViewport(enabled: boolean) {
  useLayoutEffect(() => {
    if (!enabled) return
    const style = document.documentElement.style
    const property = '--auth-viewport-height'
    const previous = style.getPropertyValue(property)
    const priority = style.getPropertyPriority(property)
    const viewport = window.visualViewport
    let frame: number | undefined
    const update = () => {
      frame = undefined
      style.setProperty(property, `${viewport?.height ?? window.innerHeight}px`)
    }
    const schedule = () => { if (frame === undefined) frame = requestAnimationFrame(update) }
    update()
    window.addEventListener('resize', schedule)
    viewport?.addEventListener('resize', schedule)
    return () => {
      if (frame !== undefined) cancelAnimationFrame(frame)
      window.removeEventListener('resize', schedule)
      viewport?.removeEventListener('resize', schedule)
      if (previous) style.setProperty(property, previous, priority)
      else style.removeProperty(property)
    }
  }, [enabled])
}
