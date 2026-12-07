import { useLayoutEffect } from 'react'

// 使用实际可见高度，让聊天框随手机键盘和浏览器栏变化。
export default function useAIViewport() {
  useLayoutEffect(() => {
    const style = document.documentElement.style
    const property = '--ai-viewport-height'
    const previous = style.getPropertyValue(property)
    const priority = style.getPropertyPriority(property)
    const viewport = window.visualViewport
    let frame = 0

    const update = () => {
      frame = 0
      style.setProperty(property, `${viewport?.height ?? window.innerHeight}px`)
    }
    const schedule = () => { if (!frame) frame = requestAnimationFrame(update) }
    update()
    window.addEventListener('resize', schedule)
    viewport?.addEventListener('resize', schedule)
    return () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('resize', schedule)
      viewport?.removeEventListener('resize', schedule)
      if (previous) style.setProperty(property, previous, priority)
      else style.removeProperty(property)
    }
  }, [])
}
