import { useId, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import UiIcon from './UiIcon'

interface Props {
  menuRef: RefObject<HTMLDetailsElement | null>
  label: string
  disabled: boolean
  onDisabled: () => void
  children: ReactNode
}
interface Placement { left: number; top: number; width: number; maxHeight: number; above: boolean }

/** AIAttachmentMenu 浮在输入区外，打开时保持聊天高度和阅读位置。 */
export default function AIAttachmentMenu({ menuRef, label, disabled, onDisabled, children }: Props) {
  const [open, setOpen] = useState(false)
  const [placement, setPlacement] = useState<Placement | null>(null)
  const panel = useRef<HTMLDivElement>(null)
  const keyboardStart = useRef<'first' | 'last' | null>(null)
  const id = useId()
  function close(restore = false) {
    if (menuRef.current) menuRef.current.open = false
    setOpen(false)
    if (restore) menuRef.current?.querySelector('summary')?.focus({ preventScroll: true })
  }
  useLayoutEffect(() => {
    if (disabled) close()
  }, [disabled])
  useLayoutEffect(() => {
    if (!open || !placement || !keyboardStart.current) return
    const choices = panel.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')
    const choice = keyboardStart.current === 'last' ? choices?.[choices.length - 1] : choices?.[0]
    keyboardStart.current = null
    choice?.focus({ preventScroll: true })
  }, [open, placement])
  useLayoutEffect(() => {
    if (!open) return
    function place() {
      const rect = menuRef.current?.querySelector('summary')?.getBoundingClientRect()
      if (!rect) return
      const viewport = window.visualViewport
      const left = (viewport?.offsetLeft || 0) + 8
      const top = (viewport?.offsetTop || 0) + 8
      const availableWidth = Math.max(0, (viewport?.width || window.innerWidth) - 16)
      const bottom = top + Math.max(0, (viewport?.height || window.innerHeight) - 16)
      const above = Math.max(0, rect.top - top - 8)
      const below = Math.max(0, bottom - rect.bottom - 8)
      const width = Math.min(230, availableWidth)
      const compact = Math.max(above, below) < 48
      const upwards = !compact && above >= below
      setPlacement({ left: Math.min(Math.max(rect.left, left), left + availableWidth - width), top: compact ? top : upwards ? Math.min(rect.top - 8, bottom) : Math.max(rect.bottom + 8, top), width, maxHeight: Math.min(240, bottom - top, compact ? bottom - top : upwards ? above : below), above: upwards })
    }
    place()
    let frame: number | undefined
    const update = () => { if (frame === undefined) frame = requestAnimationFrame(() => { frame = undefined; place() }) }
    const outside = (event: Event) => { if (event.target instanceof Node && !menuRef.current?.contains(event.target) && !panel.current?.contains(event.target)) close() }
    window.addEventListener('resize', update)
    window.addEventListener('scroll', update, true)
    window.visualViewport?.addEventListener('resize', update)
    window.visualViewport?.addEventListener('scroll', update)
    document.addEventListener('pointerdown', outside)
    document.addEventListener('focusin', outside)
    return () => {
      if (frame !== undefined) cancelAnimationFrame(frame)
      window.removeEventListener('resize', update)
      window.removeEventListener('scroll', update, true)
      window.visualViewport?.removeEventListener('resize', update)
      window.visualViewport?.removeEventListener('scroll', update)
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('focusin', outside)
    }
  }, [open])
  return <details ref={menuRef} className="ai-attach-menu" onToggle={event => setOpen(event.currentTarget.open)} onKeyDown={event => {
    if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); close(true) }
    if (!panel.current?.contains(event.target as Node)) return
    if (event.key === 'Tab') { close(true); return }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
    event.preventDefault()
    const choices = Array.from(panel.current.querySelectorAll<HTMLButtonElement>('button:not(:disabled)'))
    const index = choices.indexOf(document.activeElement as HTMLButtonElement)
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? choices.length - 1 : (index + (event.key === 'ArrowDown' ? 1 : -1) + choices.length) % choices.length
    choices[next]?.focus({ preventScroll: true })
  }}>
    <summary aria-label={label} aria-disabled={disabled} aria-expanded={open} aria-controls={open ? id : undefined} onKeyDown={event => {
      if (disabled || !['ArrowDown', 'ArrowUp'].includes(event.key)) return
      event.preventDefault()
      keyboardStart.current = event.key === 'ArrowUp' ? 'last' : 'first'
      if (menuRef.current) menuRef.current.open = true
      setOpen(true)
    }} onClick={event => { if (disabled) { event.preventDefault(); onDisabled() } else { keyboardStart.current = !menuRef.current?.open && event.detail === 0 ? 'first' : null; setOpen(!menuRef.current?.open) } }}><UiIcon name="plus" size={19} /></summary>
    {open && placement && createPortal(<div ref={panel} id={id} role="group" aria-label={label} className="ai-attach-options ai-attach-options-floating" data-above={placement.above} style={{ left: placement.left, top: placement.top, width: placement.width, maxHeight: placement.maxHeight }}>{children}</div>, document.body)}
  </details>
}
