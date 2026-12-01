import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import type { NewsFamily } from '../api/news'
import UiIcon from './UiIcon'

interface Props { value: NewsFamily; options: { value: NewsFamily; label: string }[]; label: string; onChange: (value: NewsFamily) => void }

/** NewsSourceMenu 保留来源筛选语义，菜单按页面主题呈现并支持键盘与触屏选择。 */
export default function NewsSourceMenu({ value, options, label, onChange }: Props) {
  const [open, setOpen] = useState(false)
  const [above, setAbove] = useState(false)
  const [maxHeight, setMaxHeight] = useState(320)
  const shell = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const menuID = useId()
  const selected = options.find(option => option.value === value) || options[0]

  function show() {
    const rect = trigger.current?.getBoundingClientRect()
    const upward = !!rect && window.innerHeight - rect.bottom < 300 && rect.top > window.innerHeight - rect.bottom
    setAbove(upward)
    if (rect) setMaxHeight(Math.max(80, Math.min(320, (upward ? rect.top : window.innerHeight - rect.bottom) - 16)))
    setOpen(true)
  }
  function close(restore = false) { setOpen(false); if (restore) trigger.current?.focus({ preventScroll: true }) }
  useEffect(() => {
    if (!open) return
    const selectedOption = panel.current?.querySelector<HTMLButtonElement>('[aria-selected="true"]')
    if (panel.current && selectedOption) panel.current.scrollTop = Math.max(0, selectedOption.offsetTop - panel.current.clientHeight / 2 + selectedOption.offsetHeight / 2)
    selectedOption?.focus({ preventScroll: true })
    const outside = (event: Event) => { if (event.target instanceof Node && !shell.current?.contains(event.target)) setOpen(false) }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('focusin', outside)
    return () => { document.removeEventListener('pointerdown', outside); document.removeEventListener('focusin', outside) }
  }, [open])

  function navigate(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); close(true); return }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
    event.preventDefault()
    const choices = Array.from(panel.current?.querySelectorAll<HTMLButtonElement>('[role="option"]') || [])
    const current = choices.indexOf(document.activeElement as HTMLButtonElement)
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? choices.length - 1 : (current + (event.key === 'ArrowDown' ? 1 : -1) + choices.length) % choices.length
    const option = choices[next]
    option?.focus({ preventScroll: true })
    if (option && panel.current) {
      const top = option.offsetTop, bottom = top + option.offsetHeight
      if (top < panel.current.scrollTop) panel.current.scrollTop = top
      else if (bottom > panel.current.scrollTop + panel.current.clientHeight) panel.current.scrollTop = bottom - panel.current.clientHeight
    }
  }

  return <div ref={shell} className="news-source-menu">
    <button ref={trigger} type="button" className="news-source-trigger" aria-label={label} aria-haspopup="listbox" aria-expanded={open} aria-controls={open ? menuID : undefined} onClick={() => open ? close() : show()} onKeyDown={event => { if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { event.preventDefault(); show() } }}>
      <span>{selected?.label}</span><svg className="news-source-chevron" data-open={open} width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg>
    </button>
    {open && <div ref={panel} id={menuID} role="listbox" aria-label={label} className="news-source-options" data-above={above} style={{ maxHeight }} onKeyDown={navigate}>
      {options.map(option => <button type="button" role="option" tabIndex={-1} key={option.value} aria-selected={option.value === value} onClick={() => { onChange(option.value); close(true) }}><span>{option.label}</span>{option.value === value ? <UiIcon name="check" size={15} /> : <span className="news-source-check-space" aria-hidden="true" />}</button>)}
    </div>}
  </div>
}
