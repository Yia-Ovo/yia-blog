import { useEffect, useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import type { AIModelKey, AIModelOption } from '../api/ai'
import { aiModelName } from '../lib/aiModels'
import UiIcon from './UiIcon'
import './ai-model-picker.css'

interface Props {
  value: AIModelKey | 'codex'
  options: AIModelOption[]
  label: string
  title: string
  unavailableLabel: string
  disabled: boolean
  onChange: (value: AIModelKey) => void
}
interface Placement { left: number; top: number; width: number; maxHeight: number; above: boolean }

const modelDisplayName = (option: AIModelOption) => option.model.trim() || aiModelName(option)

/** AIModelPicker 保留模型绑定，仅统一选择菜单外观和键盘操作。 */
export default function AIModelPicker({ value, options, label, title, unavailableLabel, disabled, onChange }: Props) {
  const [open, setOpen] = useState(false)
  const [placement, setPlacement] = useState<Placement | null>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const menuID = useId()
  const unavailable = disabled || !options.length
  const defaultOption = options.find(option => option.id === 'default')
  const solOption = options.find(option => option.id === 'sol')
  // 默认通道与 Sol 指向同一型号时只显示 Sol；旧会话的请求绑定保持原值。
  const defaultIsSol = Boolean(defaultOption?.model.trim() && defaultOption.model.trim() === solOption?.model.trim())
  const visibleOptions = defaultIsSol ? options.filter(option => option.id !== 'default') : options
  const visibleValue = defaultIsSol && value === 'default' ? 'sol' : value
  const selected = visibleOptions.find(option => option.id === visibleValue)
  function place() {
    const rect = trigger.current?.getBoundingClientRect()
    if (!rect) return
    const viewport = window.visualViewport
    const leftEdge = (viewport?.offsetLeft || 0) + 8
    const topEdge = (viewport?.offsetTop || 0) + 8
    const width = Math.max(0, (viewport?.width || window.innerWidth) - 16)
    const bottomEdge = topEdge + Math.max(0, (viewport?.height || window.innerHeight) - 16)
    const aboveSpace = Math.max(0, rect.top - topEdge - 8)
    const belowSpace = Math.max(0, bottomEdge - rect.bottom - 8)
    const above = aboveSpace > belowSpace
    const menuWidth = Math.min(Math.max(rect.width, 188), width)
    // 极短键盘视口允许菜单覆盖入口，避免强制最小高度撑出可见区域。
    const compact = Math.max(aboveSpace, belowSpace) < 48
    const next = {
      left: Math.min(Math.max(rect.left, leftEdge), leftEdge + width - menuWidth),
      top: compact ? topEdge : above ? Math.min(rect.top - 8, bottomEdge) : Math.max(rect.bottom + 8, topEdge),
      width: menuWidth,
      maxHeight: Math.min(260, Math.max(0, bottomEdge - topEdge), compact ? bottomEdge - topEdge : above ? aboveSpace : belowSpace),
      above: !compact && above,
    }
    setPlacement(current => current && Object.keys(next).every(key => current[key as keyof Placement] === next[key as keyof Placement]) ? current : next)
  }
  function close(restore = false) { setOpen(false); if (restore) trigger.current?.focus({ preventScroll: true }) }
  function show() { if (!unavailable) { place(); setOpen(true); if (open) focusCurrent() } }
  function reveal(option: HTMLButtonElement) {
    const list = panel.current
    if (!list) return
    const top = option.offsetTop, bottom = top + option.offsetHeight
    if (top < list.scrollTop) list.scrollTop = top
    else if (bottom > list.scrollTop + list.clientHeight) list.scrollTop = bottom - list.clientHeight
  }
  function focusCurrent() {
    const option = panel.current?.querySelector<HTMLButtonElement>('[aria-selected="true"]') || panel.current?.querySelector<HTMLButtonElement>('[role="option"]')
    option?.focus({ preventScroll: true })
    if (option) reveal(option)
  }
  useLayoutEffect(() => {
    if (!open) return
    focusCurrent()
  }, [open, visibleValue])
  useEffect(() => { if (unavailable) setOpen(false) }, [unavailable])
  useLayoutEffect(() => {
    if (!open) return
    place()
    let frame: number | undefined
    const update = () => { if (frame === undefined) frame = requestAnimationFrame(() => { frame = undefined; place() }) }
    const outside = (event: Event) => { if (event.target instanceof Node && !trigger.current?.contains(event.target) && !panel.current?.contains(event.target)) close() }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('focusin', outside)
    window.addEventListener('scroll', update, true)
    window.addEventListener('resize', update)
    const viewport = window.visualViewport
    viewport?.addEventListener('scroll', update)
    viewport?.addEventListener('resize', update)
    return () => {
      if (frame !== undefined) cancelAnimationFrame(frame)
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('focusin', outside)
      window.removeEventListener('scroll', update, true)
      window.removeEventListener('resize', update)
      viewport?.removeEventListener('scroll', update)
      viewport?.removeEventListener('resize', update)
    }
  }, [open, options.length])
  function navigate(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); close(true); return }
    // Portal 位于 body 末尾；先交还入口焦点，由浏览器沿原表单顺序处理 Tab。
    if (event.key === 'Tab') { close(true); return }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
    event.preventDefault()
    const choices = Array.from(panel.current?.querySelectorAll<HTMLButtonElement>('[role="option"]') || [])
    if (!choices.length) return
    const current = choices.indexOf(document.activeElement as HTMLButtonElement)
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? choices.length - 1 : current < 0 ? (event.key === 'ArrowDown' ? 0 : choices.length - 1) : (current + (event.key === 'ArrowDown' ? 1 : -1) + choices.length) % choices.length
    const option = choices[next]
    option?.focus({ preventScroll: true })
    if (option) reveal(option)
  }
  return <span className="ai-model-picker">
    <button ref={trigger} type="button" className="ai-model-picker-trigger" data-model-key={value} aria-label={label} data-tooltip={open ? undefined : selected ? `${title}\n${aiModelName(selected)} · ${selected.model}` : title} aria-haspopup="listbox" aria-expanded={open && !unavailable} aria-controls={open && !unavailable ? menuID : undefined} disabled={unavailable} onClick={() => open ? close(true) : show()} onKeyDown={event => {
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { event.preventDefault(); show() }
      else if (event.key === 'Escape' && open) { event.preventDefault(); close(true) }
    }}>
      <span>{selected ? modelDisplayName(selected) : unavailableLabel}</span><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg>
    </button>
    {open && !unavailable && placement && createPortal(<div ref={panel} id={menuID} role="listbox" aria-label={label} className="ai-model-picker-options" data-above={placement.above} style={{ left: placement.left, top: placement.top, width: placement.width, maxHeight: placement.maxHeight }} onKeyDown={navigate} onBlur={event => {
      const next = event.relatedTarget
      if (next instanceof Node && (event.currentTarget.contains(next) || trigger.current?.contains(next))) return
      close()
    }}>
      {visibleOptions.map(option => <button type="button" role="option" tabIndex={-1} key={option.id} data-model-key={option.id} aria-selected={option.id === visibleValue} onClick={() => { onChange(option.id); close(true) }}><span className="ai-model-picker-option-label"><span>{aiModelName(option)}</span>{aiModelName(option) !== option.model && <small>{option.model}</small>}</span>{option.id === visibleValue ? <UiIcon name="check" size={15} /> : <span className="ai-model-picker-check-space" aria-hidden="true" />}</button>)}
    </div>, document.body)}
  </span>
}
