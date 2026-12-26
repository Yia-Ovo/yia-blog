import { useLayoutEffect } from 'react'

/** 看板外壳跟随可见视口，只维护自己的变量，离开后恢复原样。 */
export default function useDashboardViewport(enabled: boolean) {
  useLayoutEffect(() => {
    if (!enabled) return
    const style = document.documentElement.style
    const properties = ['--dashboard-viewport-height', '--dashboard-viewport-top']
    const previous = properties.map(property => ({ property, value: style.getPropertyValue(property), priority: style.getPropertyPriority(property) }))
    const viewport = window.visualViewport
    let frame: number | undefined
    const update = () => {
      frame = undefined
      const follows = viewport && Math.abs((viewport.scale ?? 1) - 1) < .01
      const height = follows && Number.isFinite(viewport.height) && viewport.height > 0 ? viewport.height : window.innerHeight
      const top = follows && Number.isFinite(viewport.offsetTop) ? Math.max(0, viewport.offsetTop) : 0
      style.setProperty(properties[0]!, `${height}px`)
      style.setProperty(properties[1]!, `${top}px`)
    }
    const schedule = () => { if (frame === undefined) frame = requestAnimationFrame(update) }
    update()
    window.addEventListener('resize', schedule)
    window.addEventListener('scroll', schedule)
    viewport?.addEventListener('resize', schedule)
    viewport?.addEventListener('scroll', schedule)
    return () => {
      if (frame !== undefined) cancelAnimationFrame(frame)
      window.removeEventListener('resize', schedule)
      window.removeEventListener('scroll', schedule)
      viewport?.removeEventListener('resize', schedule)
      viewport?.removeEventListener('scroll', schedule)
      for (const { property, value, priority } of previous) {
        if (value) style.setProperty(property, value, priority)
        else style.removeProperty(property)
      }
    }
  }, [enabled])
}
