import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import useMediaQuery from '../hooks/useMediaQuery'
import { useI18n } from '../i18n'
import {
  computeOutlineScrollState,
  extractChatOutline,
  scrollElementInPane,
  type ChatOutlineTurn,
} from '../lib/aiOutline'
import '../i18n/aiWorkspace'
import { clampOutlineOffset } from '../lib/aiInteraction'
import UiIcon from './UiIcon'
import './ai-chat-navigator.css'
import './ai-chat-navigator-mobile.css'

const SCROLL_HIDE_DELAY_MS = 1600
const STREAM_EXTRACT_THROTTLE_MS = 320
const DESKTOP_HOVER_OPEN_DELAY_MS = 90
const DESKTOP_HOVER_CLOSE_DELAY_MS = 200
const PANEL_EXIT_MS = 160

export interface AIChatNavigatorProps {
  paneRef: React.RefObject<HTMLDivElement | null>
  contentRef: React.RefObject<HTMLDivElement | null>
  /** 父容器最近一次程序性设置 scrollTop 的位置，用于区分程序定位与用户真实滑动 */
  programmaticTopRef?: React.RefObject<number | null>
  /** 会话或内容变化的版本号，用于触发目录重提取（流式期间内部节流） */
  contentKey: string
  /** 是否处于流式吐字中 */
  streaming?: boolean
  /** 是否显示底部「跳到最新」按钮 */
  showLatest: boolean
  onJumpLatest: () => void
  /** 用户主动点击跳转时通知父组件切到 manual，避免自动抢滚动 */
  onManualScroll?: () => void
}

export default function AIChatNavigator({
  paneRef,
  contentRef,
  programmaticTopRef,
  contentKey,
  streaming = false,
  showLatest,
  onJumpLatest,
  onManualScroll,
}: AIChatNavigatorProps) {
  const { t } = useI18n()
  const isMobile = useMediaQuery('(max-width: 760px)')
  const [turns, setTurns] = useState<ChatOutlineTurn[]>([])
  const [paneMetrics, setPaneMetrics] = useState({ clientHeight: 0, scrollHeight: 0 })
  const [activeTurnId, setActiveTurnId] = useState('')
  const [activeHeadingId, setActiveHeadingId] = useState('')
  const [scrollingVisible, setScrollingVisible] = useState(false)
  const [hovering, setHovering] = useState(false)
  const [panelOpen, setPanelOpen] = useState(false)
  const [panelRendered, setPanelRendered] = useState(false)
  const [pinned, setPinned] = useState(false)
  const [verticalOffset, setVerticalOffset] = useState(0)
  const drag = useRef<{ pointer: number; y: number; offset: number } | null>(null)
  useEffect(() => { setVerticalOffset(value => clampOutlineOffset(value, paneMetrics.clientHeight)) }, [paneMetrics.clientHeight])
  const [expandedTurnId, setExpandedTurnId] = useState<string | null>(null)
  const hideTimer = useRef(0)
  const hoverOpenTimer = useRef(0)
  const hoverCloseTimer = useRef(0)
  const exitTimer = useRef(0)
  const extractTimer = useRef(0)
  const rafId = useRef(0)
  const containerRef = useRef<HTMLDivElement>(null)
  const mobileSheetRef = useRef<HTMLDivElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const turnsRef = useRef<ChatOutlineTurn[]>([])
  turnsRef.current = turns

  const hasOutline = useMemo(() => {
    const totalHeadings = turns.reduce((sum, turn) => sum + turn.headings.length, 0)
    const measured = paneMetrics.clientHeight > 0 || paneMetrics.scrollHeight > 0
    // 兼顾「问题数 + 实际可滚高度」：短对话不打扰；满 3 轮且真正超出视口，或 1–2 轮超长多小节回答（≥3 个标题且高度超 1.8 屏）时才展示目录。
    const scrollable = !measured || paneMetrics.scrollHeight > paneMetrics.clientHeight + 160
    const deepLongDoc = !measured
      ? totalHeadings >= 3
      : totalHeadings >= 3 && paneMetrics.scrollHeight > paneMetrics.clientHeight * 1.8
    return scrollable && (turns.length >= 3 || deepLongDoc)
  }, [turns, paneMetrics])

  const syncScrollSpy = useCallback(() => {
    const pane = paneRef.current
    if (!pane) return
    const next = computeOutlineScrollState(pane, turnsRef.current)
    setActiveTurnId(next.activeTurnId)
    setActiveHeadingId(next.activeHeadingId)
  }, [paneRef])

  // 提取目录：非流式立即提取，流式期间节流避免每帧重扫 DOM。
  useEffect(() => {
    const run = () => {
      extractTimer.current = 0
      const root = contentRef.current
      const extracted = extractChatOutline(root, t('提问'))
      turnsRef.current = extracted
      setTurns(extracted)
      const pane = paneRef.current
      if (pane) {
        setPaneMetrics({ clientHeight: pane.clientHeight, scrollHeight: pane.scrollHeight })
        const next = computeOutlineScrollState(pane, extracted)
        setActiveTurnId(next.activeTurnId)
        setActiveHeadingId(next.activeHeadingId)
      }
    }
    window.clearTimeout(extractTimer.current)
    if (streaming) {
      extractTimer.current = window.setTimeout(run, STREAM_EXTRACT_THROTTLE_MS)
    } else {
      run()
    }
    return () => { window.clearTimeout(extractTimer.current) }
  }, [contentKey, streaming, contentRef, paneRef, t])

  // 桌面切窄到移动端时解除固定，避免移动端底部抽屉被 desktop pinned 状态锁死无法点遮罩/Escape 关闭。
  useEffect(() => {
    if (isMobile) setPinned(false)
  }, [isMobile])

  // 会话清空时收起目录卡片。
  useEffect(() => {
    if (!hasOutline) {
      setPanelOpen(false)
      setPanelRendered(false)
      setPinned(false)
    }
  }, [hasOutline])

  // 控制开合双阶段状态：打开立即挂载并平滑滑入，关闭先平滑滑出再卸载，消除生硬闪现。
  useEffect(() => {
    window.clearTimeout(exitTimer.current)
    if (panelOpen) {
      setPanelRendered(true)
      return
    }
    if (!panelRendered) return
    const reduceMotion = Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)').matches)
    if (reduceMotion) {
      setPanelRendered(false)
      return
    }
    exitTimer.current = window.setTimeout(() => {
      exitTimer.current = 0
      setPanelRendered(false)
    }, PANEL_EXIT_MS)
    return () => { window.clearTimeout(exitTimer.current) }
  }, [panelOpen, panelRendered])

  const scheduleHide = useCallback((delay = SCROLL_HIDE_DELAY_MS) => {
    window.clearTimeout(hideTimer.current)
    hideTimer.current = window.setTimeout(() => {
      hideTimer.current = 0
      setScrollingVisible(false)
    }, delay)
  }, [])

  // 目录打开期间暂停隐藏倒计时，避免窗口开着时计时悄悄到期导致点 × 关闭瞬间图标闪没。
  useEffect(() => {
    if (panelOpen) {
      window.clearTimeout(hideTimer.current)
      hideTimer.current = 0
    }
  }, [panelOpen])

  // 监听消息区滚动：滑动时渐显桌面刻度导轨与移动端目录入口，停滑 1.6s 后淡隐（悬停/打开/固定时常显）。
  useEffect(() => {
    const pane = paneRef.current
    if (!pane) return
    const syncMetrics = () => {
      setPaneMetrics(prev => (prev.clientHeight === pane.clientHeight && prev.scrollHeight === pane.scrollHeight ? prev : { clientHeight: pane.clientHeight, scrollHeight: pane.scrollHeight }))
    }
    syncMetrics()
    const resizeObserver = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(syncMetrics) : null
    resizeObserver?.observe(pane)
    if (contentRef.current) resizeObserver?.observe(contentRef.current)
    const handleScroll = () => {
      syncMetrics()
      const progTop = programmaticTopRef?.current
      const isProgrammatic = progTop !== null && progTop !== undefined && Math.abs(pane.scrollTop - progTop) <= 2
      if (!isProgrammatic) {
        setScrollingVisible(true)
        scheduleHide()
      }
      if (!rafId.current) {
        rafId.current = requestAnimationFrame(() => {
          rafId.current = 0
          syncScrollSpy()
        })
      }
    }
    pane.addEventListener('scroll', handleScroll, { passive: true })
    return () => {
      resizeObserver?.disconnect()
      pane.removeEventListener('scroll', handleScroll)
      window.clearTimeout(hideTimer.current)
      window.clearTimeout(hoverOpenTimer.current)
      window.clearTimeout(hoverCloseTimer.current)
      window.clearTimeout(exitTimer.current)
      if (rafId.current) {
        cancelAnimationFrame(rafId.current)
        rafId.current = 0
      }
    }
  }, [paneRef, contentRef, programmaticTopRef, syncScrollSpy, scheduleHide])

  const closePanel = useCallback(() => {
    setPinned(false)
    setPanelOpen(false)
    // 关闭窗口后保持目录入口短暂可见再统一淡出，确保无论打开多久再点 × 退出的节奏都一致顺滑。
    setScrollingVisible(true)
    scheduleHide(900)
  }, [scheduleHide])

  // Escape 与外部点击关闭未固定的目录卡片/手机底部抽屉。
  useEffect(() => {
    if (!panelOpen || pinned) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        closePanel()
        triggerRef.current?.focus({ preventScroll: true })
      }
    }
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Node
      if (containerRef.current?.contains(target) || mobileSheetRef.current?.contains(target) || triggerRef.current?.contains(target)) return
      closePanel()
    }
    document.addEventListener('keydown', onKeyDown)
    document.addEventListener('pointerdown', onPointerDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
      document.removeEventListener('pointerdown', onPointerDown)
    }
  }, [panelOpen, pinned, closePanel])

  const jumpToAnchor = useCallback((anchorId: string, closeIfUnpinned = true) => {
    const pane = paneRef.current
    if (!pane || !anchorId) return
    const target = pane.querySelector<HTMLElement>(`[data-outline-id="${anchorId}"]`)
    if (!target) return
    onManualScroll?.()
    scrollElementInPane(pane, target, 12)
    syncScrollSpy()
    if (closeIfUnpinned && !pinned) closePanel()
  }, [paneRef, onManualScroll, syncScrollSpy, pinned, closePanel])

  const handleShellEnter = () => {
    window.clearTimeout(hoverCloseTimer.current)
    setHovering(true)
    if (!isMobile && !panelOpen) {
      window.clearTimeout(hoverOpenTimer.current)
      hoverOpenTimer.current = window.setTimeout(() => {
        hoverOpenTimer.current = 0
        setPanelOpen(true)
      }, DESKTOP_HOVER_OPEN_DELAY_MS)
    }
  }

  const handleShellLeave = () => {
    window.clearTimeout(hoverOpenTimer.current)
    hoverOpenTimer.current = 0
    setHovering(false)
    if (!pinned && !isMobile) {
      window.clearTimeout(hoverCloseTimer.current)
      hoverCloseTimer.current = window.setTimeout(() => {
        hoverCloseTimer.current = 0
        setPanelOpen(false)
      }, DESKTOP_HOVER_CLOSE_DELAY_MS)
    }
  }

  const railVisible = hasOutline && (scrollingVisible || hovering || panelOpen || pinned)
  const effectiveExpandedTurnId = expandedTurnId ?? activeTurnId

  const moveOutline = (offset: number) => setVerticalOffset(clampOutlineOffset(offset, paneMetrics.clientHeight))
  const outlineNav = (
    <nav className="ai-outline-panel scrollbar-on-scroll" data-state={panelOpen ? 'open' : 'closing'} aria-label={t('对话目录')}>
      <span className="ai-outline-sheet-handle" aria-hidden="true" />
      <header className="ai-outline-header">
        {!isMobile && <button type="button" className="ai-outline-drag" aria-label={t('上下移动目录')} data-tooltip={t('用方向键上下移动目录')}
          onPointerDown={event => { drag.current = { pointer: event.pointerId, y: event.clientY, offset: verticalOffset }; event.currentTarget.setPointerCapture?.(event.pointerId); setPinned(true) }}
          onPointerMove={event => { if (drag.current?.pointer === event.pointerId) moveOutline(drag.current.offset + event.clientY - drag.current.y) }}
          onPointerUp={event => { if (drag.current?.pointer === event.pointerId) { drag.current = null; event.currentTarget.releasePointerCapture?.(event.pointerId) } }}
          onPointerCancel={() => { drag.current = null }}
          onKeyDown={event => { if (event.key === 'ArrowUp' || event.key === 'ArrowDown') { event.preventDefault(); setPinned(true); moveOutline(verticalOffset + (event.key === 'ArrowUp' ? -20 : 20)) } }}
        >↕</button>}
        <strong>{t('对话目录')}</strong>
        <small>{t('{count} 轮', { count: turns.length })}</small>
        <button
          type="button"
          className="ai-outline-pin"
          aria-pressed={pinned}
          aria-label={t(pinned ? '取消固定目录' : '固定目录')}
          data-tooltip={t(pinned ? '取消固定目录' : '固定目录')}
          onClick={() => setPinned(current => !current)}
        >
          {t(pinned ? '已固定' : '固定')}
        </button>
        <button
          type="button"
          className="icon-button ai-outline-close"
          aria-label={t('关闭对话目录')}
          onClick={closePanel}
        >
          <UiIcon name="close" size={16} />
        </button>
      </header>
      <ol className="ai-outline-list">
        {turns.map(turn => {
          const isTurnActive = turn.id === activeTurnId
          const showHeadings = turn.headings.length > 0 && (turns.length <= 4 || effectiveExpandedTurnId === turn.id)
          return (
            <li key={turn.id} className="ai-outline-turn" data-active={isTurnActive ? 'true' : undefined}>
              <div className="ai-outline-turn-row">
                <button
                  type="button"
                  className="ai-outline-item"
                  aria-current={isTurnActive && !activeHeadingId ? 'location' : undefined}
                  onClick={() => jumpToAnchor(turn.id)}
                >
                  <span className="ai-outline-index">#{turn.index}</span>
                  <span className="ai-outline-label">{turn.label}</span>
                </button>
                {turn.headings.length > 0 && turns.length > 4 && (
                  <button
                    type="button"
                    className="ai-outline-expand"
                    aria-expanded={showHeadings}
                    aria-label={t(showHeadings ? '收起小节' : '展开小节')}
                    onClick={() => setExpandedTurnId(current => (current === turn.id ? '' : turn.id))}
                  >
                    {turn.headings.length}
                  </button>
                )}
              </div>
              {showHeadings && (
                <ul className="ai-outline-sublist">
                  {turn.headings.map(heading => (
                    <li key={heading.id} data-level={heading.level}>
                      <button
                        type="button"
                        className="ai-outline-subitem"
                        data-active={heading.id === activeHeadingId ? 'true' : undefined}
                        aria-current={heading.id === activeHeadingId ? 'location' : undefined}
                        onClick={() => jumpToAnchor(heading.id)}
                      >
                        {heading.label}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </li>
          )
        })}
      </ol>
    </nav>
  )

  return <>
    {/* 移动端专属目录入口：保持挂载并用透明度过渡，抽屉打开时柔和淡隐不挡关闭键，关闭后统一滞留 900ms 再淡出 */}
    {hasOutline && (
      <button
        ref={triggerRef}
        type="button"
        className="ai-outline-mobile-trigger"
        data-visible={!panelOpen && scrollingVisible ? 'true' : undefined}
        aria-label={t('展开对话目录')}
        aria-expanded={panelOpen}
        aria-hidden={panelOpen || undefined}
        tabIndex={panelOpen ? -1 : 0}
        data-tooltip={t('对话目录')}
        onClick={() => setPanelOpen(true)}
      >
        <UiIcon name="list" size={17} />
      </button>
    )}

    {/* 移动端通过 Portal 挂到 document.body，绕开 .ai-message-area 的 container/overflow 裁切，以宽敞底部抽屉平滑滑入/滑出 */}
    {hasOutline && panelRendered && isMobile && typeof document !== 'undefined' && createPortal(
      <div ref={mobileSheetRef} className="ai-outline-mobile-portal" data-state={panelOpen ? 'open' : 'closing'}>
        <div className="ai-outline-backdrop" aria-hidden="true" onClick={closePanel} />
        <div className="ai-outline-sheet-wrap">{outlineNav}</div>
      </div>,
      document.body,
    )}

    {hasOutline && !isMobile && (
      <div
        ref={containerRef}
        className="ai-outline-shell"
        style={{ top: 16 + verticalOffset }}
        data-visible={railVisible ? 'true' : undefined}
        data-open={panelOpen ? 'true' : undefined}
        onMouseEnter={handleShellEnter}
        onMouseLeave={handleShellLeave}
      >
        {/* 桌面右侧极简刻度导轨：仅保留刻度横线，悬停展开目录卡片，点击直达对应轮次 */}
        <div className="ai-outline-rail" aria-label={t('对话目录')}>
          {turns.map(turn => {
            const active = turn.id === activeTurnId
            return (
              <button
                key={turn.id}
                type="button"
                className="ai-outline-tick"
                data-active={active ? 'true' : undefined}
                aria-label={`#${turn.index} ${turn.label}`}
                data-tooltip={`#${turn.index} ${turn.label}`}
                onFocus={() => setPanelOpen(true)}
                onClick={() => {
                  setPanelOpen(true)
                  jumpToAnchor(turn.id, false)
                }}
              >
                <span className="ai-outline-tick-bar" aria-hidden="true" />
              </button>
            )
          })}
        </div>

        {/* 桌面悬浮目录卡片 */}
        {panelRendered && outlineNav}
      </div>
    )}

    {/* 底部正中单枚圆形回底图标（对齐 ChatGPT 样式），桌面与手机共用、绝无多余跳跃 */}
    {showLatest && (
      <button
        type="button"
        className="ai-jump-icon ai-jump-latest"
        aria-label={t('跳到最新消息')}
        data-tooltip={t('跳到最新消息')}
        onClick={onJumpLatest}
      >
        <UiIcon name="up" size={17} />
        <span className="sr-only">{t('最新消息')}</span>
      </button>
    )}
  </>
}
