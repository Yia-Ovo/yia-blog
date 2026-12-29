import { useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { createPortal } from 'react-dom'
import useMediaQuery from '../hooks/useMediaQuery'
import { useI18n } from '../i18n'
import { buildOutlineScrollIndex, extractChatOutline, locateOutlineScrollState, readOutlineHoverPreview, scrollElementInPane, type ChatOutlineTurn, type OutlineScrollAnchor, type OutlineScrollState } from '../lib/aiOutline'
import '../i18n/aiWorkspace'
import { clampOutlineOffset } from '../lib/aiInteraction'
import UiIcon from './UiIcon'
import './ai-chat-navigator.css'
import './ai-chat-navigator-mobile.css'

const STREAM_EXTRACT_THROTTLE_MS = 320
const PANEL_EXIT_MS = 160
const HOVER_CLOSE_MS = 220
export interface AIChatNavigatorProps {
  paneRef: React.RefObject<HTMLDivElement | null>
  contentRef: React.RefObject<HTMLDivElement | null>
  mobileToolbarRef?: React.RefObject<HTMLDivElement | null>
  programmaticTopRef?: React.RefObject<number | null>
  contentKey: string
  scopeKey?: string
  contentReady?: boolean
  streaming?: boolean
  showLatest: boolean
  onJumpLatest: () => void
  onManualScroll?: () => void
}
export default function AIChatNavigator({ paneRef, contentRef, mobileToolbarRef, programmaticTopRef, contentKey, scopeKey, contentReady = true, streaming = false, showLatest, onJumpLatest, onManualScroll }: AIChatNavigatorProps) {
  const { t } = useI18n()
  const isMobile = useMediaQuery('(max-width: 760px)')
  const panelId = useId()
  const [turns, setTurns] = useState<ChatOutlineTurn[]>([])
  const [paneMetrics, setPaneMetrics] = useState({ clientHeight: 0, scrollHeight: 0 })
  const [activeTurnId, setActiveTurnId] = useState('')
  const [activeHeadingId, setActiveHeadingId] = useState('')
  const [panelOpen, setPanelOpen] = useState(false)
  const [panelRequest, setPanelRequest] = useState(0)
  const [panelRendered, setPanelRendered] = useState(false)
  const [hoverPreview, setHoverPreview] = useState<{ id: string; index: number; title: string; reply: string; top: number } | null>(null)
  const [pinned, setPinned] = useState(false)
  const [verticalOffset, setVerticalOffset] = useState(0)
  const [expandedTurnId, setExpandedTurnId] = useState<string | null>(null)
  const navigationScope = scopeKey ?? contentKey.split(':', 1)[0]!
  const [measuredScope, setMeasuredScope] = useState<string | null>(null)
  const viewRef = useRef({ scope: navigationScope, ready: contentReady })
  viewRef.current = { scope: navigationScope, ready: contentReady }
  const measuredScopeRef = useRef<string | null>(null)
  const drag = useRef<{ pointer: number; y: number; offset: number } | null>(null)
  const exitTimer = useRef(0), extractTimer = useRef(0), rafId = useRef(0), focusFrame = useRef(0), hoverCloseTimer = useRef(0)
  const hovered = useRef(false), focusOnOpen = useRef(true), restoringFocus = useRef(false), pinnedRef = useRef(pinned)
  pinnedRef.current = pinned
  const containerRef = useRef<HTMLDivElement>(null), mobileSheetRef = useRef<HTMLDivElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null), lastTriggerRef = useRef<HTMLButtonElement | null>(null)
  const requestedAnchor = useRef('')
  const turnsRef = useRef<ChatOutlineTurn[]>([])
  const anchorsRef = useRef<OutlineScrollAnchor[]>([])
  const geometryDirty = useRef(true)
  const activeRef = useRef<OutlineScrollState>({ activeTurnId: '', activeHeadingId: '' })
  const extractLatest = useRef<() => void>(() => {})
  const streamingRef = useRef(streaming)
  streamingRef.current = streaming
  turnsRef.current = turns
  const hasOutline = useMemo(() => {
    const totalHeadings = turns.reduce((sum, turn) => sum + turn.headings.length, 0)
    const measured = paneMetrics.clientHeight > 0 || paneMetrics.scrollHeight > 0
    const scrollable = !measured || paneMetrics.scrollHeight > paneMetrics.clientHeight + 160
    const deepLongDoc = !measured ? totalHeadings >= 3 : totalHeadings >= 3 && paneMetrics.scrollHeight > paneMetrics.clientHeight * 1.8
    return contentReady && measuredScope === navigationScope && scrollable && (turns.length >= 3 || deepLongDoc)
  }, [turns, paneMetrics, contentReady, measuredScope, navigationScope])
  const applyScrollState = useCallback((next: OutlineScrollState) => {
    if (activeRef.current.activeTurnId !== next.activeTurnId) setActiveTurnId(next.activeTurnId)
    if (activeRef.current.activeHeadingId !== next.activeHeadingId) setActiveHeadingId(next.activeHeadingId)
    activeRef.current = next
  }, [])
  const syncScrollSpy = useCallback(() => {
    const pane = paneRef.current
    if (!pane) return
    if (geometryDirty.current) {
      anchorsRef.current = buildOutlineScrollIndex(pane, turnsRef.current)
      geometryDirty.current = false
    }
    applyScrollState(locateOutlineScrollState(anchorsRef.current, pane.scrollTop, turnsRef.current[0]?.id || ''))
  }, [paneRef, applyScrollState])
  const scheduleScrollSpy = useCallback(() => {
    if (rafId.current) return
    const scope = viewRef.current.scope
    rafId.current = requestAnimationFrame(() => {
      rafId.current = 0
      const pane = paneRef.current
      if (!pane || !viewRef.current.ready || viewRef.current.scope !== scope || contentRef.current?.dataset.switching === 'true') return
      setPaneMetrics(prev => prev.clientHeight === pane.clientHeight && prev.scrollHeight === pane.scrollHeight ? prev : { clientHeight: pane.clientHeight, scrollHeight: pane.scrollHeight })
      syncScrollSpy()
      measuredScopeRef.current = scope; setMeasuredScope(scope)
    })
  }, [paneRef, contentRef, syncScrollSpy])
  // 切会话立即隔离旧刻度，首个动画帧在父层恢复阅读位置后再揭示正确进度。
  useLayoutEffect(() => {
    measuredScopeRef.current = null; setMeasuredScope(null)
    window.clearTimeout(extractTimer.current); extractTimer.current = 0
    if (rafId.current) { cancelAnimationFrame(rafId.current); rafId.current = 0 }
    anchorsRef.current = []; geometryDirty.current = true
    activeRef.current = { activeTurnId: '', activeHeadingId: '' }
    setActiveTurnId(''); setActiveHeadingId(''); setHoverPreview(null)
    setPanelOpen(false); setPanelRendered(false); setPinned(false); setExpandedTurnId(null)
    window.clearTimeout(hoverCloseTimer.current); window.clearTimeout(exitTimer.current)
    if (focusFrame.current) { cancelAnimationFrame(focusFrame.current); focusFrame.current = 0 }
    hovered.current = false; requestedAnchor.current = ''; lastTriggerRef.current = null
  }, [navigationScope, contentReady])
  // 固定间隔读取最新内容，连续增量不重新延后提取。
  useLayoutEffect(() => {
    const run = () => {
      extractTimer.current = 0
      if (!viewRef.current.ready || viewRef.current.scope !== navigationScope || contentRef.current?.dataset.switching === 'true') { measuredScopeRef.current = null; setMeasuredScope(null); return }
      const extracted = extractChatOutline(contentRef.current, t('提问'))
      turnsRef.current = extracted
      setTurns(extracted)
      geometryDirty.current = true
      scheduleScrollSpy()
    }
    extractLatest.current = run
    if (!streaming || measuredScopeRef.current !== navigationScope) { window.clearTimeout(extractTimer.current); run() }
    else if (!extractTimer.current) extractTimer.current = window.setTimeout(() => extractLatest.current(), STREAM_EXTRACT_THROTTLE_MS)
  }, [contentKey, streaming, contentRef, t, scheduleScrollSpy, navigationScope, contentReady])
  useEffect(() => {
    const pane = paneRef.current, content = contentRef.current
    if (!pane) return
    const invalidate = () => { geometryDirty.current = true; scheduleScrollSpy() }
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(invalidate) : null
    observer?.observe(pane)
    if (content) observer?.observe(content)
    const mutations = content && typeof MutationObserver !== 'undefined' ? new MutationObserver(() => {
      invalidate()
      if (!extractTimer.current) extractTimer.current = window.setTimeout(() => extractLatest.current(), streamingRef.current ? STREAM_EXTRACT_THROTTLE_MS : 0)
    }) : null
    if (content) mutations?.observe(content, { childList: true, subtree: true, characterData: true })
    pane.addEventListener('scroll', scheduleScrollSpy, { passive: true })
    content?.addEventListener('toggle', invalidate, true)
    content?.addEventListener('load', invalidate, true)
    window.addEventListener('resize', invalidate)
    invalidate()
    return () => {
      observer?.disconnect()
      mutations?.disconnect()
      pane.removeEventListener('scroll', scheduleScrollSpy)
      content?.removeEventListener('toggle', invalidate, true)
      content?.removeEventListener('load', invalidate, true)
      window.removeEventListener('resize', invalidate)
    }
  }, [paneRef, contentRef, scheduleScrollSpy])
  useEffect(() => () => {
    window.clearTimeout(extractTimer.current); window.clearTimeout(exitTimer.current); window.clearTimeout(hoverCloseTimer.current)
    if (rafId.current) cancelAnimationFrame(rafId.current)
    if (focusFrame.current) cancelAnimationFrame(focusFrame.current)
    extractTimer.current = 0; exitTimer.current = 0; rafId.current = 0; focusFrame.current = 0; hoverCloseTimer.current = 0
  }, [])
  useEffect(() => { setVerticalOffset(value => clampOutlineOffset(value, paneMetrics.clientHeight)) }, [paneMetrics.clientHeight])
  useEffect(() => { if (isMobile) { setPinned(false); setHoverPreview(null) } }, [isMobile])
  useEffect(() => { if (!hasOutline) { setPanelOpen(false); setPanelRendered(false); setPinned(false); setHoverPreview(null) } }, [hasOutline])
  useEffect(() => {
    setHoverPreview(current => {
      if (!current) return null
      const turn = turns.find(item => item.id === current.id)
      if (!turn) return null
      const next = readOutlineHoverPreview(contentRef.current, turn)
      return next.title === current.title && next.reply === current.reply ? current : { ...current, ...next }
    })
  }, [turns, contentRef])
  useEffect(() => {
    window.clearTimeout(exitTimer.current)
    if (panelOpen) { setPanelRendered(true); return }
    if (!panelRendered) return
    if (window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) { setPanelRendered(false); return }
    exitTimer.current = window.setTimeout(() => { exitTimer.current = 0; setPanelRendered(false) }, PANEL_EXIT_MS)
    return () => window.clearTimeout(exitTimer.current)
  }, [panelOpen, panelRendered])
  const closePanel = useCallback((restoreFocus = true) => {
    window.clearTimeout(hoverCloseTimer.current)
    setPinned(false); setPanelOpen(false); setHoverPreview(null)
    if (!restoreFocus) return
    if (focusFrame.current) cancelAnimationFrame(focusFrame.current)
    focusFrame.current = requestAnimationFrame(() => {
      focusFrame.current = 0
      const previous = lastTriggerRef.current
      const fallback = isMobile ? triggerRef.current : containerRef.current?.querySelector<HTMLButtonElement>('.ai-outline-tick[data-active="true"], .ai-outline-tick')
      const trigger = previous?.isConnected && previous.getClientRects().length ? previous : fallback
      restoringFocus.current = true
      trigger?.focus({ preventScroll: true })
      restoringFocus.current = false
    })
  }, [isMobile])
  const openPanel = (trigger: HTMLButtonElement, anchorId = '', moveFocus = true) => {
    window.clearTimeout(hoverCloseTimer.current)
    if (focusFrame.current) { cancelAnimationFrame(focusFrame.current); focusFrame.current = 0 }
    focusOnOpen.current = moveFocus
    setPanelRequest(value => value + 1)
    setHoverPreview(null)
    lastTriggerRef.current = trigger; requestedAnchor.current = anchorId || activeTurnId
    if (anchorId) setExpandedTurnId(anchorId)
    setPanelOpen(true)
  }
  const showPreview = (turn: ChatOutlineTurn, trigger: HTMLButtonElement) => {
    if (panelOpen || restoringFocus.current) return
    window.clearTimeout(hoverCloseTimer.current)
    const top = Math.max(0, Math.min((containerRef.current?.clientHeight || 136) - 136, trigger.offsetTop + trigger.clientHeight / 2 - 52))
    setHoverPreview({ id: turn.id, index: turn.index, ...readOutlineHoverPreview(contentRef.current, turn), top })
  }
  const scheduleHoverClose = () => {
    window.clearTimeout(hoverCloseTimer.current)
    hoverCloseTimer.current = window.setTimeout(() => {
      hoverCloseTimer.current = 0
      if (!hovered.current && !pinnedRef.current && !containerRef.current?.contains(document.activeElement)) closePanel(false)
    }, HOVER_CLOSE_MS)
  }
  useLayoutEffect(() => {
    if (!panelOpen || !panelRendered) return
    const host = isMobile ? mobileSheetRef.current : containerRef.current
    const target = requestedAnchor.current ? host?.querySelector<HTMLButtonElement>('[data-outline-target="' + requestedAnchor.current + '"]') : host?.querySelector<HTMLButtonElement>('.ai-outline-item[aria-current], .ai-outline-item')
    if (isMobile || focusOnOpen.current) target?.focus({ preventScroll: true })
    // 只滚动目录列表；scrollIntoView 可能连同正文或页面祖先一起移动。
    const list = target?.closest<HTMLOListElement>('.ai-outline-list')
    if (list && target && list.clientHeight > 0) {
      const row = target.getBoundingClientRect(), viewport = list.getBoundingClientRect()
      const scale = viewport.height > 0 ? viewport.height / (list.offsetHeight || list.clientHeight) : 1
      const top = viewport.top + list.clientTop * scale, bottom = top + list.clientHeight * scale
      const delta = (row.top < top ? row.top - top : row.bottom > bottom ? row.bottom - bottom : 0) / scale
      list.scrollTop = Math.max(0, Math.min(Math.max(0, list.scrollHeight - list.clientHeight), list.scrollTop + delta))
    }
    requestedAnchor.current = ''
  }, [panelOpen, panelRendered, isMobile, panelRequest])
  useEffect(() => {
    if (!isMobile || !panelOpen || !panelRendered) return
    const background = paneRef.current?.closest<HTMLElement>('.ai-chat')
    const previous = background?.inert || false
    if (background) background.inert = true
    return () => { if (background) background.inert = previous }
  }, [isMobile, panelOpen, panelRendered, paneRef])
  useEffect(() => {
    if (!panelOpen && !hoverPreview) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') { if (pinned && !isMobile) return; event.preventDefault(); event.stopPropagation(); closePanel(panelOpen); return }
      if (event.key !== 'Tab' || !isMobile) return
      const controls = Array.from(mobileSheetRef.current?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)') || [])
      const first = controls[0], last = controls[controls.length - 1]
      if (event.shiftKey && document.activeElement === first || !event.shiftKey && document.activeElement === last) { event.preventDefault(); (event.shiftKey ? last : first)?.focus() }
    }
    const onPointerDown = (event: PointerEvent) => {
      if (pinned) return
      const target = event.target as Node
      if (containerRef.current?.contains(target) || mobileSheetRef.current?.contains(target) || triggerRef.current?.contains(target) || lastTriggerRef.current?.contains(target)) return
      closePanel(false)
    }
    document.addEventListener('keydown', onKeyDown, true); document.addEventListener('pointerdown', onPointerDown)
    return () => { document.removeEventListener('keydown', onKeyDown, true); document.removeEventListener('pointerdown', onPointerDown) }
  }, [panelOpen, hoverPreview, pinned, isMobile, closePanel])
  const jumpToAnchor = useCallback((anchorId: string) => {
    const pane = paneRef.current, target = pane?.querySelector<HTMLElement>('[data-outline-id="' + anchorId + '"]')
    if (!pane || !target) return
    onManualScroll?.()
    if (programmaticTopRef) programmaticTopRef.current = null
    scrollElementInPane(pane, target, 12); scheduleScrollSpy()
    if (!pinned) closePanel()
  }, [paneRef, programmaticTopRef, onManualScroll, scheduleScrollSpy, pinned, closePanel])
  const railGroups = useMemo(() => {
    const available = Math.max(8, Math.min(280, (paneMetrics.clientHeight || 380) - 80 - verticalOffset))
    const slots = Math.max(1, Math.min(32, Math.floor(available / 8), turns.length))
    return Array.from({ length: turns.length ? slots : 0 }, (_, slot) => {
      const start = Math.floor(slot * turns.length / slots), end = Math.floor((slot + 1) * turns.length / slots) - 1
      return turns.slice(start, end + 1)
    })
  }, [turns, paneMetrics.clientHeight, verticalOffset])
  const effectiveExpandedTurnId = expandedTurnId ?? activeTurnId
  const activeTurnIndex = turns.find(turn => turn.id === activeTurnId)?.index || 1
  const moveOutline = (offset: number) => setVerticalOffset(clampOutlineOffset(offset, paneMetrics.clientHeight))
  const outlineNav = <nav id={panelId} className="ai-outline-panel scrollbar-on-scroll" data-state={panelOpen ? 'open' : 'closing'} aria-label={t('对话目录')}>
    <span className="ai-outline-sheet-handle" aria-hidden="true" />
    <header className="ai-outline-header">
      {!isMobile && <button type="button" className="ai-outline-drag" aria-label={t('上下移动目录')} data-tooltip={t('用方向键上下移动目录')}
        onPointerDown={event => { drag.current = { pointer: event.pointerId, y: event.clientY, offset: verticalOffset }; event.currentTarget.setPointerCapture?.(event.pointerId); setPinned(true) }}
        onPointerMove={event => { if (drag.current?.pointer === event.pointerId) moveOutline(drag.current.offset + event.clientY - drag.current.y) }}
        onPointerUp={event => { if (drag.current?.pointer === event.pointerId) { drag.current = null; event.currentTarget.releasePointerCapture?.(event.pointerId) } }}
        onPointerCancel={() => { drag.current = null }}
        onKeyDown={event => { if (event.key === 'ArrowUp' || event.key === 'ArrowDown') { event.preventDefault(); setPinned(true); moveOutline(verticalOffset + (event.key === 'ArrowUp' ? -20 : 20)) } }}>↕</button>}
      <strong>{t('对话目录')}</strong><small>{t('{count} 轮', { count: turns.length })}</small>
      {!isMobile && <button type="button" className="ai-outline-pin" aria-pressed={pinned} aria-label={t(pinned ? '取消固定目录' : '固定目录')} data-tooltip={t(pinned ? '取消固定目录' : '固定目录')} onClick={() => setPinned(current => !current)}>{t(pinned ? '已固定' : '固定')}</button>}
      <button type="button" className="icon-button ai-outline-close" aria-label={t('关闭对话目录')} onClick={() => closePanel()}><UiIcon name="close" size={16} /></button>
    </header>
    <ol className="ai-outline-list">{turns.map(turn => {
      const active = turn.id === activeTurnId, showHeadings = turn.headings.length > 0 && (turns.length <= 4 || effectiveExpandedTurnId === turn.id)
      return <li key={turn.id} className="ai-outline-turn" data-active={active ? 'true' : undefined}>
        <div className="ai-outline-turn-row"><button type="button" className="ai-outline-item" data-outline-target={turn.id} aria-current={active && !activeHeadingId ? 'location' : undefined} onClick={() => jumpToAnchor(turn.id)}><span className="ai-outline-index">#{turn.index}</span><span className="ai-outline-label">{turn.label}</span></button>
          {turn.headings.length > 0 && turns.length > 4 && <button type="button" className="ai-outline-expand" aria-expanded={showHeadings} aria-label={t(showHeadings ? '收起小节' : '展开小节')} onClick={() => setExpandedTurnId(current => current === turn.id ? '' : turn.id)}>{turn.headings.length}</button>}</div>
        {showHeadings && <ul className="ai-outline-sublist">{turn.headings.map(heading => <li key={heading.id} data-level={heading.level}><button type="button" className="ai-outline-subitem" data-active={heading.id === activeHeadingId ? 'true' : undefined} aria-current={heading.id === activeHeadingId ? 'location' : undefined} onClick={() => jumpToAnchor(heading.id)}>{heading.label}</button></li>)}</ul>}
      </li>
    })}</ol>
  </nav>
  const mobileToolbar = mobileToolbarRef?.current
  const mobileTrigger = hasOutline && isMobile ? <button ref={triggerRef} type="button" className="ai-outline-mobile-trigger" data-docked={mobileToolbar ? 'true' : undefined} data-visible="true" aria-label={t('展开对话目录')} aria-expanded={panelOpen} aria-controls={panelId} data-tooltip={t('对话目录')} onClick={event => openPanel(event.currentTarget)}><UiIcon name="list" size={14} /><span>{t('目录')}</span></button> : null
  return <>
    {mobileTrigger && (mobileToolbar ? createPortal(mobileTrigger, mobileToolbar) : mobileTrigger)}
    {hasOutline && panelRendered && isMobile && createPortal(<div ref={mobileSheetRef} className="ai-outline-mobile-portal" data-state={panelOpen ? 'open' : 'closing'}>
      <div className="ai-outline-backdrop" aria-hidden="true" onClick={() => closePanel()} />
      <div className="ai-outline-sheet-wrap" role="dialog" aria-modal="true" aria-label={t('对话目录')}>{outlineNav}</div>
    </div>, document.body)}
    {hasOutline && !isMobile && <div ref={containerRef} className="ai-outline-shell" style={{ top: 16 + verticalOffset }} data-visible="true" data-open={panelOpen ? 'true' : undefined} data-preview={hoverPreview ? 'true' : undefined}
      onMouseEnter={() => {
        hovered.current = true; window.clearTimeout(hoverCloseTimer.current)
        const trigger = containerRef.current?.querySelector<HTMLButtonElement>('.ai-outline-tick[data-active="true"], .ai-outline-tick')
        if (!panelOpen && trigger) openPanel(trigger, activeTurnId, false)
      }}
      onMouseLeave={() => { hovered.current = false; scheduleHoverClose() }}
      onFocusCapture={() => window.clearTimeout(hoverCloseTimer.current)}
      onBlurCapture={event => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) scheduleHoverClose() }}>
      <div className="ai-outline-rail" style={{ '--ai-outline-slots': railGroups.length } as CSSProperties} aria-label={t('对话目录')}>{railGroups.map((group, groupIndex) => {
        const first = group[0]!, last = group[group.length - 1]!
        const finalGroup = groupIndex === railGroups.length - 1
        const hoverTarget = group.find(turn => turn.id === activeTurnId) || (activeTurnIndex > last.index ? last : first)
        const label = group.length === 1 ? '#' + first.index + ' ' + first.label : '#' + first.index + '–#' + last.index + ' ' + t('对话目录')
        const active = group.some(turn => turn.id === activeTurnId)
        return <button key={first.id} type="button" className="ai-outline-tick" data-active={active ? 'true' : undefined} aria-label={label} aria-expanded={panelOpen} aria-controls={panelId} aria-describedby={hoverPreview?.id === first.id ? `${panelId}-preview` : undefined}
          onMouseEnter={event => { if (!pinned) openPanel(event.currentTarget, hoverTarget.id, false) }} onFocus={event => showPreview(first, event.currentTarget)}
          onKeyDown={event => { if (event.key === 'ArrowRight') { event.preventDefault(); openPanel(event.currentTarget, first.id) } }} onClick={event => {
          lastTriggerRef.current = event.currentTarget
          // 最末刻度直接落到最后一轮；其余合并组仍先展开目录选择具体轮次。
          if (group.length > 1 && !finalGroup) openPanel(event.currentTarget, first.id)
          else jumpToAnchor((finalGroup ? last : first).id)
        }}><span className="ai-outline-tick-bar" aria-hidden="true" /></button>
      })}</div>
      {hoverPreview && !panelRendered && <div id={`${panelId}-preview`} className="ai-outline-preview" role="tooltip" style={{ top: hoverPreview.top }}>
        <strong><span>#{hoverPreview.index}</span>{hoverPreview.title}</strong>{hoverPreview.reply && <p>{hoverPreview.reply}</p>}
      </div>}
      {panelRendered && outlineNav}
    </div>}
    {showLatest && <button type="button" className="ai-jump-icon ai-jump-latest" aria-label={t('跳到最新消息')} data-tooltip={t('跳到最新消息')} onClick={() => { paneRef.current?.focus({ preventScroll: true }); onJumpLatest() }}><UiIcon name="up" size={17} /><span className="sr-only">{t('最新消息')}</span></button>}
  </>
}
