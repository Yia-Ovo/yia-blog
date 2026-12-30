import { useEffect, useLayoutEffect, type Dispatch, type RefObject, type SetStateAction } from 'react'
import type { AIBridge, AIMessage } from '../api/ai'
import type { AIWorkspaceDraft } from '../components/AIWorkspaceLayoutContext'

interface Options {
  messagesPane: RefObject<HTMLDivElement | null>
  messageContent: RefObject<HTMLDivElement | null>
  chatProgress: RefObject<HTMLDivElement | null>
  questionField: RefObject<HTMLTextAreaElement | null>
  cachedDraft: RefObject<AIWorkspaceDraft | null>
  routeScroll: RefObject<number | null>
  scrollIntent: RefObject<'bottom' | 'manual'>
  lastProgrammaticTop: RefObject<number | null>
  olderScroll: RefObject<{ height: number; top: number } | null>
  resumeQuestion: RefObject<boolean>
  updateLatest: (fromUserScroll: boolean) => boolean
  resetLatest: () => void
  visibleMessages?: AIMessage[]
  isSwitchingChat: boolean
  waiting: boolean
  streamLength?: number
  streamStatus?: string
  originalMode: boolean
  bridgeJobs?: AIBridge['jobs']
  readingMode: boolean
  setReadingMode: Dispatch<SetStateAction<boolean>>
  focusMode: boolean
  setFocusMode: (focus: boolean) => void
  isMobile: boolean
  input: string
  loading: boolean
  alive: RefObject<boolean>
  localThreadID: string
  bridgeFocusFrame: RefObject<number>
  projectLinkID: string
}

/** 阅读意图与窗口切换共用同一位置恢复链，正文增长不会打断用户的手动阅读。 */
export default function useAIWorkspaceReading({
  messagesPane, messageContent, chatProgress, questionField, cachedDraft, routeScroll, scrollIntent,
  lastProgrammaticTop, olderScroll, resumeQuestion, updateLatest, resetLatest, visibleMessages,
  isSwitchingChat, waiting, streamLength, streamStatus, originalMode, bridgeJobs, readingMode,
  setReadingMode, focusMode, setFocusMode, isMobile, input, loading, projectLinkID, alive, localThreadID, bridgeFocusFrame,
}: Options) {
  function setPaneScrollTop(pane: HTMLDivElement, nextTop: number) {
    pane.scrollTop = nextTop
    lastProgrammaticTop.current = Math.round(pane.scrollTop)
  }

  function attachmentLoaded() {
    const pane = messagesPane.current
    if (pane && scrollIntent.current === 'bottom') setPaneScrollTop(pane, pane.scrollHeight)
    updateScroll(false)
  }

  function updateScroll(fromUserScroll = false) {
    const pane = messagesPane.current
    if (!pane) return
    if (cachedDraft.current) cachedDraft.current.scrollTop = pane.scrollTop
    const maximum = Math.max(0, pane.scrollHeight - pane.clientHeight)
    if (chatProgress.current) {
      chatProgress.current.hidden = maximum === 0
      chatProgress.current.style.transform = `scaleX(${maximum ? Math.max(0, Math.min(1, pane.scrollTop / maximum)) : 0})`
    }
    const distanceFromBottom = pane.scrollHeight - pane.clientHeight - pane.scrollTop
    const programmatic = fromUserScroll && lastProgrammaticTop.current !== null && Math.abs(pane.scrollTop - lastProgrammaticTop.current) <= 2
    const manual = updateLatest(fromUserScroll && !programmatic)
    if (fromUserScroll) {
      if (programmatic) {
        lastProgrammaticTop.current = null
        return
      }
      lastProgrammaticTop.current = null
      // 内容增长与程序定位的 scroll 事件不能中断跟随，只有真实手势改变阅读意图。
      if (manual) scrollIntent.current = distanceFromBottom <= 32 ? 'bottom' : 'manual'
    }
  }

  function jumpToLatest() {
    resetLatest()
    scrollIntent.current = 'bottom'
    const pane = messagesPane.current
    if (!pane) return
    if (pane.scrollTo) pane.scrollTo({ top: pane.scrollHeight, behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
    else pane.scrollTop = pane.scrollHeight
  }

  function toggleFocus() {
    const pane = messagesPane.current
    if (pane) olderScroll.current = { height: pane.scrollHeight, top: pane.scrollTop }
    resumeQuestion.current = false
    questionField.current?.blur()
    if (focusMode) setReadingMode(false)
    setFocusMode(!focusMode)
  }

  useEffect(() => {
    if (isMobile || !focusMode) return
    const exit = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || document.querySelector('dialog[open], .ai-outline-panel')) return
      resumeQuestion.current = false
      setReadingMode(false)
      setFocusMode(false)
      questionField.current?.blur()
    }
    document.addEventListener('keydown', exit)
    return () => document.removeEventListener('keydown', exit)
  }, [isMobile, focusMode, setFocusMode])

  function toggleReading() {
    const pane = messagesPane.current
    if (pane && scrollIntent.current === 'manual') olderScroll.current = { height: pane.scrollHeight, top: pane.scrollTop }
    resumeQuestion.current = readingMode
    if (!readingMode) questionField.current?.blur()
    setReadingMode(current => !current)
  }

  useLayoutEffect(() => {
    const pane = messagesPane.current
    if (!pane) return
    if (routeScroll.current !== null && visibleMessages?.length && !isSwitchingChat) {
      setPaneScrollTop(pane, routeScroll.current)
      routeScroll.current = null
      scrollIntent.current = 'manual'
    } else if (olderScroll.current) {
      setPaneScrollTop(pane, olderScroll.current.top + pane.scrollHeight - olderScroll.current.height)
      olderScroll.current = null
      scrollIntent.current = 'manual'
      resetLatest()
    } else if (!visibleMessages?.length) {
      setPaneScrollTop(pane, 0)
    } else if (scrollIntent.current === 'bottom') {
      setPaneScrollTop(pane, pane.scrollHeight)
    }
    updateScroll(false)
  }, [visibleMessages, waiting, streamLength, streamStatus, originalMode ? bridgeJobs : null, readingMode, focusMode])

  useLayoutEffect(() => {
    const field = questionField.current
    if (!field || readingMode) return
    field.style.height = 'auto'
    field.style.height = `${field.scrollHeight}px`
    if (resumeQuestion.current) { resumeQuestion.current = false; field.focus({ preventScroll: true }) }
  }, [input, readingMode])

  useEffect(() => {
    const pane = messagesPane.current
    if (!pane || typeof ResizeObserver === 'undefined') return
    let frame = 0
    const observer = new ResizeObserver(() => {
      if (frame) return
      frame = requestAnimationFrame(() => {
        frame = 0
        if (scrollIntent.current === 'bottom') setPaneScrollTop(pane, pane.scrollHeight)
        updateScroll(false)
      })
    })
    observer.observe(pane)
    // 图片、代码展开和回答更新也可能只改变内容高度。
    if (messageContent.current) observer.observe(messageContent.current)
    return () => { observer.disconnect(); if (frame) cancelAnimationFrame(frame) }
  }, [loading, projectLinkID])

  function viewBridgeOriginal(threadID: string) {
    // 当前弹窗只列出本聊天任务；查看结果不重新读取或清除草稿、附件与未确认回执。
    if (!alive.current || !originalMode || threadID !== localThreadID) return false
    // 原生弹窗先由子组件关闭，再把焦点交还消息区，避免在 inert 区域聚焦失败。
    cancelAnimationFrame(bridgeFocusFrame.current)
    bridgeFocusFrame.current = requestAnimationFrame(() => { bridgeFocusFrame.current = 0; if (alive.current) messagesPane.current?.focus({ preventScroll: true }) })
    return true
  }

  return { attachmentLoaded, updateScroll, jumpToLatest, toggleFocus, toggleReading, viewBridgeOriginal }
}
