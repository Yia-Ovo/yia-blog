import { useCallback, useLayoutEffect, useState } from 'react'

const idleDelay = 1200

// 只在滚动时显示滑块，停留后由样式淡出；拖动期间保持可操作。
export default function useScrollActivity<T extends HTMLElement>() {
  const [pane, setPane] = useState<T | null>(null)
  // 响应侧栏的条件挂载和节点替换，清理旧节点后再绑定新节点。
  const paneRef = useCallback((element: T | null) => { setPane(element) }, [])
  useLayoutEffect(() => {
    if (!pane) return
    let timer = 0
    let heldPointer: number | null = null
    const idle = () => {
      window.clearTimeout(timer)
      timer = window.setTimeout(() => {
        timer = 0
        if (heldPointer === null) delete pane.dataset.scrollActive
      }, idleDelay)
    }
    const scrolling = () => { pane.dataset.scrollActive = 'true'; idle() }
    const hold = (event: PointerEvent) => {
      if (event.isPrimary === false || (event.button !== undefined && event.button !== 0)) return
      heldPointer = event.pointerId ?? 0
    }
    const release = (event: Event) => {
      if (heldPointer === null || ('pointerId' in event && event.pointerId !== heldPointer)) return
      heldPointer = null
      if (pane.dataset.scrollActive === 'true') idle()
    }
    pane.addEventListener('scroll', scrolling, { passive: true })
    pane.addEventListener('pointerdown', hold, { passive: true })
    pane.addEventListener('lostpointercapture', release, true)
    window.addEventListener('pointerup', release, true)
    window.addEventListener('pointercancel', release, true)
    window.addEventListener('blur', release)
    return () => {
      window.clearTimeout(timer)
      pane.removeEventListener('scroll', scrolling)
      pane.removeEventListener('pointerdown', hold)
      pane.removeEventListener('lostpointercapture', release, true)
      window.removeEventListener('pointerup', release, true)
      window.removeEventListener('pointercancel', release, true)
      window.removeEventListener('blur', release)
      delete pane.dataset.scrollActive
    }
  }, [pane])
  return paneRef
}
