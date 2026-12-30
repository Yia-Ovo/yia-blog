import { useCallback, useEffect, useRef, type RefObject } from 'react'
import '../styles/ai-drawer-feedback.css'

interface Motion { animation: Animation; cleanup: () => void }

/** 通知保持比例缩小后飞入会话图标，真实任务和记录不参与动画。 */
export default function useAIDrawerDismiss(source: RefObject<HTMLElement | null>) {
  const running = useRef(new Set<Motion>())
  const alive = useRef(false)
  useEffect(() => {
    alive.current = true
    return () => { alive.current = false; for (const item of running.current) { item.animation.cancel(); item.cleanup() }; running.current.clear() }
  }, [])
  return useCallback((onSettled?: () => void) => {
    let settled = false
    const settle = () => { if (settled) return; settled = true; onSettled?.() }
    const node = source.current
    if (!node) { settle(); return }
    const chat = node.closest('.ai-chat')
    const anchor = chat?.querySelector<HTMLElement>('.ai-workspace-tools > summary, .ai-project-controls-toggle')
    if (!anchor) { settle(); return }
    if (node.contains(document.activeElement)) anchor.focus({ preventScroll: true })
    if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches || typeof node.animate !== 'function') { settle(); return }
    const box = node.getBoundingClientRect(), end = anchor.getBoundingClientRect()
    if (!box.width || !box.height || !end.width || !end.height) { settle(); return }
    const ghost = node.cloneNode(true) as HTMLElement, style = getComputedStyle(node)
    ghost.classList.add('ai-drawer-ghost'); ghost.removeAttribute('id'); ghost.removeAttribute('role'); ghost.setAttribute('aria-hidden', 'true'); ghost.inert = true
    for (const child of ghost.querySelectorAll('[id]')) child.removeAttribute('id')
    Object.assign(ghost.style, { left: box.left+'px', top: box.top+'px', width: box.width+'px', height: box.height+'px', margin: '0', background: style.backgroundColor, color: style.color, border: style.border, padding: style.padding, font: style.font })
    document.body.append(ghost)
    const x = end.left + end.width / 2 - box.left - box.width / 2, y = end.top + end.height / 2 - box.top - box.height / 2
    // 路径先上提再转向图标；全程等比缩放，落入图标后延长淡出让到达更从容。
    const progress = .52, curveX = x * .2, curveY = Math.min(-48, y * .7)
    const middleX = 2 * (1 - progress) * progress * curveX + progress * progress * x
    const middleY = 2 * (1 - progress) * progress * curveY + progress * progress * y
    const iconScale = Math.min(.22, end.width * .92 / box.width, end.height * .92 / box.height)
    let animation: Animation
    try { animation = ghost.animate([
      { transform: 'translate(0, 0) scale(1)', opacity: 1, easing: 'ease-out' },
      { transform: 'translate(0, -6px) scale(.8)', opacity: 1, offset: .16, easing: 'cubic-bezier(.45, 0, .65, .35)' },
      { transform: `translate(${middleX}px, ${middleY}px) scale(.48)`, opacity: 1, offset: .48, easing: 'cubic-bezier(.18, .65, .3, 1)' },
      { transform: `translate(${x}px, ${y}px) scale(${iconScale})`, opacity: 1, offset: .76, easing: 'ease-out' },
      { transform: `translate(${x}px, ${y}px) scale(${iconScale * .38})`, opacity: 0 },
    ], { duration: 860, fill: 'forwards' }) }
    catch { ghost.remove(); settle(); return }
    const item: Motion = { animation, cleanup: () => { ghost.remove(); running.current.delete(item) } }
    running.current.add(item)
    animation.oncancel = () => { item.cleanup(); if (alive.current) settle() }
    animation.onfinish = () => {
      item.cleanup()
      if (!alive.current) return
      settle()
      if (!anchor.isConnected || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
      let pulse: Animation
      try { pulse = anchor.animate([
        { transform: 'scale(1)', boxShadow: '0 0 0 0 transparent' },
        { transform: 'scale(1.2)', boxShadow: '0 0 0 6px color-mix(in srgb, var(--accent) 22%, transparent)', offset: .4 },
        { transform: 'scale(1)', boxShadow: '0 0 0 0 transparent' },
      ], { duration: 420, easing: 'ease-out' }) } catch { return }
      const received: Motion = { animation: pulse, cleanup: () => { running.current.delete(received) } }
      running.current.add(received)
      pulse.onfinish = received.cleanup; pulse.oncancel = received.cleanup
    }
  }, [source])
}
