import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import './global-tooltip.css'

interface ActiveTooltip { owner: Element; text: string }
interface Placement { left: number; top: number; maxWidth: number; maxHeight: number }

function ownerOf(target: EventTarget | null): Element | null {
  const owner = target instanceof Element ? target.closest('[data-tooltip]') : null
  return owner?.matches('details.ai-workspace-tools[open] > summary') ? null : owner
}

/** 全站提示共用主题与可见视口；不包裹控件，不改变菜单事件和原生禁用语义。 */
export default function GlobalTooltip({ scope = '' }: { scope?: string }) {
  const id = useId()
  const [active, setActive] = useState<ActiveTooltip | null>(null)
  const [placement, setPlacement] = useState<Placement | null>(null)
  const [popoverFailed, setPopoverFailed] = useState(false)
  const current = useRef<ActiveTooltip | null>(null)
  const bubble = useRef<HTMLDivElement>(null)
  const dismissed = useRef<Element | null>(null)
  const suppressFocus = useRef(false)
  const hideTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const portal = active?.owner.closest('dialog[open]') || document.body
  const nativePopover = !popoverFailed && typeof HTMLElement.prototype.showPopover === 'function'

  useLayoutEffect(() => {
    current.current = null; dismissed.current = null; suppressFocus.current = false
    setActive(null); setPlacement(null); setPopoverFailed(false)
    return () => { if (hideTimer.current !== null) clearTimeout(hideTimer.current) }
  }, [scope])

  useEffect(() => {
    function cancelHide() {
      if (hideTimer.current !== null) clearTimeout(hideTimer.current)
      hideTimer.current = null
    }
    function hide() { cancelHide(); current.current = null; setActive(null); setPlacement(null) }
    function show(owner: Element | null) {
      cancelHide()
      const text = owner?.getAttribute('data-tooltip')
      if (!owner || !owner.isConnected || !text?.trim() || dismissed.current === owner) { hide(); return }
      if (current.current?.owner === owner && current.current.text === text) return
      const next = { owner, text }; current.current = next; setPlacement(null); setActive(next)
    }
    function over(event: PointerEvent) {
      if (event.pointerType === 'touch') return
      if (event.target instanceof Element && event.target.closest('[data-global-tooltip]')) { cancelHide(); return }
      const owner = ownerOf(event.target)
      suppressFocus.current = false
      if (owner && owner !== dismissed.current) dismissed.current = null
      show(owner)
    }
    function out(event: PointerEvent) {
      const owner = current.current?.owner || dismissed.current
      const next = event.relatedTarget
      if (next instanceof Node && (owner?.contains(next) || bubble.current?.contains(next))) return
      dismissed.current = null
      if (owner?.contains(document.activeElement)) return
      cancelHide(); hideTimer.current = setTimeout(hide, 120)
    }
    function focus(event: FocusEvent) {
      if (!suppressFocus.current) show(ownerOf(event.target))
    }
    function blur(event: FocusEvent) {
      const owner = current.current?.owner
      if (event.relatedTarget instanceof Node && owner?.contains(event.relatedTarget)) return
      dismissed.current = null; hide()
    }
    function down(event: PointerEvent) {
      if (event.target instanceof Node && bubble.current?.contains(event.target)) return
      suppressFocus.current = true; hide()
    }
    function scroll(event: Event) {
      if (event.target instanceof Node && bubble.current?.contains(event.target)) return
      hide()
    }
    function key(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        dismissed.current = current.current?.owner || ownerOf(document.activeElement)
        suppressFocus.current = true; hide()
      } else { suppressFocus.current = false; dismissed.current = null }
    }
    document.addEventListener('pointerover', over, true)
    document.addEventListener('pointerout', out, true)
    document.addEventListener('pointerdown', down, true)
    document.addEventListener('focusin', focus, true)
    document.addEventListener('focusout', blur, true)
    document.addEventListener('keydown', key, true)
    window.addEventListener('scroll', scroll, true)
    window.addEventListener('resize', hide)
    const viewport = window.visualViewport
    viewport?.addEventListener('resize', hide)
    viewport?.addEventListener('scroll', hide)
    return () => {
      cancelHide()
      document.removeEventListener('pointerover', over, true)
      document.removeEventListener('pointerout', out, true)
      document.removeEventListener('pointerdown', down, true)
      document.removeEventListener('focusin', focus, true)
      document.removeEventListener('focusout', blur, true)
      document.removeEventListener('keydown', key, true)
      window.removeEventListener('scroll', scroll, true)
      window.removeEventListener('resize', hide)
      viewport?.removeEventListener('resize', hide)
      viewport?.removeEventListener('scroll', hide)
    }
  }, [scope])

  useLayoutEffect(() => {
    if (!active) return
    const { owner } = active
    const original = owner.getAttribute('aria-describedby')
    const tokens = new Set((original || '').split(/\s+/).filter(Boolean)); tokens.add(id)
    owner.setAttribute('aria-describedby', [...tokens].join(' '))
    // 保留后续 React/其他组件新增的描述，只移除自己的关联。
    return () => {
      const remaining = (owner.getAttribute('aria-describedby') || '').split(/\s+/).filter(token => token && token !== id)
      if (remaining.length || original === '') owner.setAttribute('aria-describedby', remaining.join(' '))
      else owner.removeAttribute('aria-describedby')
    }
  }, [active, id])

  useEffect(() => {
    if (!active) return
    const observer = new MutationObserver(() => {
      if (current.current?.owner !== active.owner) return
      const owner = active.owner
      const text = owner.getAttribute('data-tooltip')
      const dialog = owner.closest('dialog')
      if (!owner.isConnected || !text?.trim() || owner.matches('details.ai-workspace-tools[open] > summary') || (dialog && !dialog.open)) {
        current.current = null; setActive(null); setPlacement(null)
        return
      } else if (text !== current.current?.text) {
        const next = { owner, text }; current.current = next; setActive(next)
      }
      if (bubble.current) bubble.current.style.cursor = getComputedStyle(owner).cursor
      const descriptions = (owner.getAttribute('aria-describedby') || '').split(/\s+/).filter(Boolean)
      if (!descriptions.includes(id)) owner.setAttribute('aria-describedby', [...descriptions, id].join(' '))
    })
    observer.observe(active.owner, { attributes: true, attributeFilter: ['data-tooltip', 'aria-describedby', 'disabled', 'aria-disabled', 'class', 'style'] })
    // 仅有提示显示时监听卸载和模态关闭，避免为每个控件安装观察器。
    observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ['open'] })
    return () => observer.disconnect()
  }, [active, id])

  useLayoutEffect(() => {
    if (!active || current.current?.owner !== active.owner || !bubble.current) return
    const tooltip = bubble.current
    // Portal 不继承触发控件样式，光标跟随控件而不一律显示手形。
    tooltip.style.cursor = getComputedStyle(active.owner).cursor
    if (nativePopover) {
      try { tooltip.showPopover() } catch { setPopoverFailed(true); return }
    }
    const viewport = window.visualViewport
    const frame = !nativePopover && portal instanceof HTMLDialogElement ? portal.getBoundingClientRect() : null
    const leftEdge = Math.max((viewport?.offsetLeft || 0) + 8, frame ? frame.left + 8 : -Infinity)
    const topEdge = Math.max((viewport?.offsetTop || 0) + 8, frame ? frame.top + 8 : -Infinity)
    const rightEdge = Math.min((viewport?.offsetLeft || 0) + (viewport?.width || window.innerWidth) - 8, frame ? frame.right - 8 : Infinity)
    const bottomEdge = Math.min((viewport?.offsetTop || 0) + (viewport?.height || window.innerHeight) - 8, frame ? frame.bottom - 8 : Infinity)
    const width = Math.max(0, rightEdge - leftEdge), height = Math.max(0, bottomEdge - topEdge)
    tooltip.style.maxWidth = `${Math.min(320, width)}px`
    tooltip.style.maxHeight = `${height}px`
    const target = active.owner.getBoundingClientRect()
    const box = tooltip.getBoundingClientRect()
    const aboveSpace = Math.max(0, target.top - topEdge), belowSpace = Math.max(0, bottomEdge - target.bottom)
    const above = aboveSpace >= box.height + 8 || (belowSpace < box.height + 8 && aboveSpace >= belowSpace)
    const maxHeight = Math.min(height, Math.max(0, (above ? aboveSpace : belowSpace) - 8))
    const measuredWidth = Math.min(box.width, width), measuredHeight = Math.min(box.height, maxHeight)
    // 视口没有可读空间时不覆盖控件；完整说明仍留在 data-tooltip 和可访问名称。
    if (maxHeight < 24 || width < 40) {
      if (nativePopover) { try { tooltip.hidePopover() } catch { /* 已关闭时无需重复处理。 */ } }
      current.current = null; setActive(null); setPlacement(null); return
    }
    tooltip.style.maxHeight = `${maxHeight}px`
    const offsetLeft = frame ? frame.left + portal.clientLeft - portal.scrollLeft : 0
    const offsetTop = frame ? frame.top + portal.clientTop - portal.scrollTop : 0
    setPlacement({
      left: Math.min(Math.max(target.left + target.width / 2 - measuredWidth / 2, leftEdge), rightEdge - measuredWidth) - offsetLeft,
      top: Math.min(Math.max(above ? target.top - measuredHeight - 8 : target.bottom + 8, topEdge), bottomEdge - measuredHeight) - offsetTop,
      maxWidth: Math.min(320, width), maxHeight,
    })
    return () => {
      if (nativePopover) { try { tooltip.hidePopover() } catch { /* 元素可能已随路由卸载。 */ } }
    }
  }, [active, nativePopover, portal])

  return active && createPortal(<div ref={bubble} id={id} role="tooltip" data-global-tooltip className="global-tooltip" popover={nativePopover ? 'manual' : undefined} style={{ position: !nativePopover && portal instanceof HTMLDialogElement ? 'absolute' : 'fixed', left: placement?.left || 0, top: placement?.top || 0, maxWidth: placement?.maxWidth || 320, maxHeight: placement?.maxHeight, visibility: placement ? 'visible' : 'hidden' }}>{active.text}</div>, portal)
}
