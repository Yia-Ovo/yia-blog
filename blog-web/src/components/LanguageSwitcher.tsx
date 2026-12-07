import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { localeNames, locales, useI18n } from '../i18n'
import UiIcon from './UiIcon'
import './language-switcher.css'

export default function LanguageSwitcher() {
  const { locale, setLocale, t } = useI18n()
  const [open, setOpen] = useState(false)
  const [alignStart, setAlignStart] = useState(false)
  const shell = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  const menuID = useId()

  function show() {
    const rect = trigger.current?.getBoundingClientRect()
    setAlignStart(!!rect && rect.right < 172)
    setOpen(true)
  }
  function close(restore = false) {
    setOpen(false)
    if (restore) trigger.current?.focus({ preventScroll: true })
  }

  useEffect(() => {
    if (!open) return
    panel.current?.querySelector<HTMLButtonElement>('[aria-selected="true"]')?.focus({ preventScroll: true })
    const outside = (event: Event) => {
      if (event.target instanceof Node && !shell.current?.contains(event.target)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    document.addEventListener('focusin', outside)
    return () => {
      document.removeEventListener('pointerdown', outside)
      document.removeEventListener('focusin', outside)
    }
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

  return <div ref={shell} className="language-switcher">
    <button ref={trigger} type="button" className="language-switcher-trigger" aria-label={t('界面语言')} aria-haspopup="listbox" aria-expanded={open} aria-controls={open ? menuID : undefined} onClick={() => open ? close() : show()} onKeyDown={event => {
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { event.preventDefault(); show() }
    }}>
      <span lang={locale}>{localeNames[locale]}</span><svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" aria-hidden="true"><path d="m6 9 6 6 6-6" /></svg>
    </button>
    {open && <div ref={panel} id={menuID} role="listbox" aria-label={t('界面语言')} className="language-switcher-options" data-align-start={alignStart || undefined} onKeyDown={navigate} onBlur={event => {
      const next = event.relatedTarget
      if (!(next instanceof Node) || !event.currentTarget.contains(next)) close()
    }}>
      {locales.map(value => <button type="button" role="option" tabIndex={-1} key={value} lang={value} aria-selected={value === locale} onClick={() => { setLocale(value); close(true) }}>
        <span>{localeNames[value]}</span>{value === locale ? <UiIcon name="check" size={15} /> : <span className="language-switcher-check-space" aria-hidden="true" />}
      </button>)}
    </div>}
  </div>
}
