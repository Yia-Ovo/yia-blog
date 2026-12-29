import { useCallback, useLayoutEffect, useRef, useState, type KeyboardEvent, type PointerEvent, type RefObject } from 'react'
import { shouldShowLatest } from '../lib/aiInteraction'

/** 只为真实滚动手势累计位移，程序定位与正文增长不点亮回底按钮。 */
export default function useAILatestButton(paneRef: RefObject<HTMLDivElement | null>, scope: string) {
  const [showLatest, setShowLatest] = useState(false)
  const motion = useRef({ top: 0, travelled: 0, until: 0 })
  const resetLatest = useCallback(() => {
    motion.current = { top: paneRef.current?.scrollTop || 0, travelled: 0, until: 0 }
    setShowLatest(false)
  }, [paneRef])
  useLayoutEffect(resetLatest, [scope, resetLatest])
  const markUserScroll = useCallback(() => { motion.current.until = Date.now() + 1000 }, [])
  const markScrollKey = useCallback((event: KeyboardEvent<HTMLDivElement>) => {
    if (event.defaultPrevented || event.key === ' ' && event.target !== event.currentTarget) return
    if (['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(event.key)) markUserScroll()
  }, [markUserScroll])
  const markScrollbarScroll = useCallback((event: PointerEvent<HTMLDivElement>) => {
    if (event.buttons === 1 && event.target === event.currentTarget && event.clientX >= event.currentTarget.getBoundingClientRect().right - 18) markUserScroll()
  }, [markUserScroll])
  const updateLatest = useCallback((fromUserScroll = false) => {
    const pane = paneRef.current
    if (!pane) return false
    const state = motion.current, top = pane.scrollTop, previous = state.top
    const manual = fromUserScroll && top !== previous && Date.now() < state.until
    if (manual) state.travelled += Math.abs(top - previous)
    state.top = top
    const distance = pane.scrollHeight - pane.clientHeight - top
    if (distance <= 32) {
      if (!manual || top >= previous) state.travelled = 0
      setShowLatest(false)
      return manual
    }
    setShowLatest(current => !!pane.querySelector('.ai-message') && shouldShowLatest(distance, pane.clientHeight, current) && (current || manual && state.travelled > 120))
    return manual
  }, [paneRef])
  return { showLatest, resetLatest, updateLatest, markUserScroll, markScrollKey, markScrollbarScroll }
}
