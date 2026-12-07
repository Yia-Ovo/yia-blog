import { useEffect, useId, useRef, useState, type MouseEvent, type PointerEvent, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useI18n } from '../i18n'
import UiIcon from './UiIcon'
import './ai-mobile-menu.css'

type Pull = { id: number; target: HTMLButtonElement; x: number; y: number; opening: boolean; shown: boolean; moved: boolean; progress: number; distance: number }

export default function AIMobileMenu({ navigation, controls, pathname }: { navigation: ReactNode; controls: ReactNode; pathname: string }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const dialog = useRef<HTMLDialogElement>(null)
  const shade = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const pull = useRef<Pull | null>(null)
  const modalMode = useRef(false)
  const focusFrame = useRef(0)
  const revealFrame = useRef(0)
  const reveal = useRef(0)
  const closeTimer = useRef(0)
  const suppressClickUntil = useRef(0)
  const id = useId()

  function paint(progress: number) {
    reveal.current = progress
    dialog.current?.style.setProperty('--ai-control-reveal', String(progress))
    shade.current?.style.setProperty('--ai-control-reveal', String(progress))
  }
  function stopFrames() {
    cancelAnimationFrame(focusFrame.current)
    cancelAnimationFrame(revealFrame.current)
    focusFrame.current = revealFrame.current = 0
    window.clearTimeout(closeTimer.current)
    closeTimer.current = 0
  }
  function releasePull() {
    const current = pull.current
    // 先清状态，避免释放捕获产生的 lostpointercapture 取消刚落定的面板。
    pull.current = null
    if (current?.target.hasPointerCapture?.(current.id)) current.target.releasePointerCapture(current.id)
    return current
  }
  function close(restore = true) {
    stopFrames()
    releasePull()
    dialog.current?.removeAttribute('data-dragging')
    shade.current?.removeAttribute('data-dragging')
    dialog.current?.close()
    modalMode.current = false
    paint(0)
    setOpen(false)
    if (restore) trigger.current?.focus({ preventScroll: true })
  }
  function finish(shown: boolean) {
    cancelAnimationFrame(revealFrame.current)
    revealFrame.current = 0
    dialog.current?.removeAttribute('data-dragging')
    shade.current?.removeAttribute('data-dragging')
    if (shown) {
      // 跟手阶段用非模态窗口保留外部握柄捕获；松手后再进入原生模态。
      if (dialog.current?.open && !modalMode.current) dialog.current.close()
      if (!dialog.current?.open) dialog.current?.showModal()
      modalMode.current = true
      paint(1)
      setOpen(true)
    } else {
      paint(0)
      const delay = window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 240
      closeTimer.current = window.setTimeout(() => close(), delay)
    }
  }
  function begin(event: PointerEvent<HTMLButtonElement>, opening: boolean) {
    if (event.isPrimary === false || event.button !== 0 || pull.current || closeTimer.current) return
    const height = window.visualViewport?.height ?? window.innerHeight
    pull.current = { id: event.pointerId, target: event.currentTarget, x: event.clientX, y: event.clientY, opening, shown: !opening, moved: false, progress: opening ? 0 : 1, distance: Math.min(220, Math.max(72, height * .38)) }
    event.currentTarget.setPointerCapture?.(event.pointerId)
    if (!opening) {
      dialog.current?.setAttribute('data-dragging', 'true')
      shade.current?.setAttribute('data-dragging', 'true')
    }
  }
  function move(event: PointerEvent<HTMLButtonElement>) {
    const current = pull.current
    if (!current || current.id !== event.pointerId) return
    const dx = event.clientX - current.x, dy = event.clientY - current.y
    if (Math.hypot(dx, dy) > 8) current.moved = true
    if (current.opening && !current.shown) {
      if (dy <= 6 || dx > Math.max(18, dy)) return
      dialog.current?.setAttribute('data-dragging', 'true')
      shade.current?.setAttribute('data-dragging', 'true')
      paint(0)
      dialog.current?.show()
      modalMode.current = false
      current.shown = true
      setOpen(true)
    }
    if (!current.shown) return
    const travel = current.opening ? dy + Math.max(0, -dx) * .4 : dy
    current.progress = Math.max(0, Math.min(1, (current.opening ? 0 : 1) + travel / current.distance))
    reveal.current = current.progress
    if (!revealFrame.current) revealFrame.current = requestAnimationFrame(() => {
      revealFrame.current = 0
      paint(reveal.current)
    })
  }
  function end(event?: PointerEvent<HTMLButtonElement>, cancelled = false) {
    if (event && pull.current?.id !== event.pointerId) return
    const current = releasePull()
    if (!current) return
    if (current.moved) suppressClickUntil.current = performance.now() + 500
    if (!current.shown) return
    finish(cancelled ? !current.opening : current.opening ? current.progress >= .38 : current.progress > .7)
  }
  function click(event: MouseEvent<HTMLButtonElement>, opening: boolean) {
    if (event.detail > 0 && performance.now() < suppressClickUntil.current) { event.preventDefault(); return }
    if (opening) {
      stopFrames()
      if (dialog.current?.open && !modalMode.current) dialog.current.close()
      if (!dialog.current?.open) dialog.current?.showModal()
      modalMode.current = true
      paint(1)
      setOpen(true)
    } else close()
  }
  useEffect(() => {
    const modal = dialog.current
    if (modal?.open) modal.close()
    modalMode.current = false
    setOpen(false)
    const blur = () => end(undefined, true)
    window.addEventListener('blur', blur)
    return () => {
      stopFrames()
      releasePull()
      window.removeEventListener('blur', blur)
      if (modal?.open) modal.close()
    }
  }, [pathname])
  return <>
    <header className="ai-mobile-dock">
      <Link className="ai-mobile-brand" to="/" aria-label={t('Yia 博客首页')}>Yia<span>.</span></Link>
      <span className="ai-mobile-dock-title">JOURNAL</span>
      <button ref={trigger} type="button" className="ai-mobile-menu-trigger" aria-label={t('打开控制面板')} aria-describedby={`${id}-hint`} aria-haspopup="dialog" aria-expanded={open} aria-controls={id}
        onPointerDown={event => begin(event, true)} onPointerMove={move} onPointerUp={event => end(event)} onPointerCancel={event => end(event, true)} onLostPointerCapture={event => end(event, true)} onClick={event => click(event, true)}><span className="ai-control-grip" aria-hidden="true" /></button>
      <span id={`${id}-hint`} className="visually-hidden">{t('从右上角向左下滑动，打开控制面板。')}</span>
    </header>
    <div ref={shade} className="ai-control-shade" hidden={!open} aria-hidden="true" />
    <dialog ref={dialog} id={id} className="ai-mobile-menu-dialog" aria-label={t('控制面板')} onClose={() => { if (!dialog.current?.open) setOpen(false) }} onCancel={event => { event.preventDefault(); close() }} onFocusCapture={event => {
      const target = event.target
      cancelAnimationFrame(focusFrame.current)
      focusFrame.current = requestAnimationFrame(() => {
        focusFrame.current = 0
        const modal = dialog.current
        if (pull.current || !modal?.open || !modal.contains(target) || document.activeElement !== target) return
        const box = modal.getBoundingClientRect(), focused = target.getBoundingClientRect()
        if (focused.bottom > box.bottom - 12) modal.scrollTop += focused.bottom - box.bottom + 12
        else if (focused.top < box.top + 12) modal.scrollTop += focused.top - box.top - 12
      })
    }} onClick={event => {
      if (event.target !== dialog.current) return
      const box = event.currentTarget.getBoundingClientRect()
      if (event.clientX < box.left || event.clientX > box.right || event.clientY < box.top || event.clientY > box.bottom) close()
    }}>
      <button type="button" className="ai-control-drag-handle" aria-label={t('关闭控制面板')}
        onPointerDown={event => begin(event, false)} onPointerMove={move} onPointerUp={event => end(event)} onPointerCancel={event => end(event, true)} onLostPointerCapture={event => end(event, true)} onClick={event => click(event, false)}><span className="ai-control-grip" aria-hidden="true" /></button>
      <div className="ai-mobile-menu-heading"><strong>{t('控制面板')}</strong><button type="button" className="icon-button" aria-label={t('关闭控制面板')} onClick={() => close()}><UiIcon name="close" size={18} /></button></div>
      <div className="ai-mobile-menu-content" onClickCapture={event => { if (event.target instanceof Element && event.target.closest('a')) close(false) }}>
        <div className="header-actions">{controls}</div>
        {navigation}
      </div>
    </dialog>
  </>
}
