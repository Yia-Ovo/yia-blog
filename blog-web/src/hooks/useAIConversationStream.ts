import { useEffect, useRef, useState } from 'react'
import { aiApi, subscribeConversationEvents } from '../api/ai'
import type { AIConversation, AIModelKey } from '../api/ai'

export interface LiveAIStreamState {
  conversationId: string
  requestId: string
  modelKey?: AIModelKey
  content: string
  status?: string
  connected: boolean
}

interface Options {
  enabled: boolean
  conversationId: string
  onFinalConversation: (conversation: AIConversation) => void
  onFinishedOverview: (signal: AbortSignal) => Promise<void>
}

const STREAM_MAX_CHARS = 120000
const INSTANT_BURST_THRESHOLD = 12

// 避免在 UTF-16 代理对中间截断表情或生僻字。
function safeSliceEnd(text: string, targetEnd: number): number {
  if (targetEnd >= text.length) return text.length
  const code = text.charCodeAt(targetEnd - 1)
  if (code >= 0xd800 && code <= 0xdbff && targetEnd < text.length) return targetEnd + 1
  return targetEnd
}

function prefersInstantReveal(): boolean {
  if (typeof window === 'undefined' || typeof window.requestAnimationFrame !== 'function') return true
  if (typeof document !== 'undefined' && document.hidden) return true
  return Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)').matches)
}

// 订阅网页 AI 会话的端到端 SSE 实时吐字流：
// - snapshot 断线续流时立即展示已有正文，避免重复打字；
// - 上游突发大块 delta 时用 requestAnimationFrame 按积压自适应平滑展开，消除块状卡顿感；
// - 切会话或组件卸载立即取消，异常时静默交由轮询兜底。
export default function useAIConversationStream({ enabled, conversationId, onFinalConversation, onFinishedOverview }: Options) {
  const [liveStream, setLiveStream] = useState<LiveAIStreamState | null>(null)
  const targetRef = useRef<{ conversationId: string; requestId: string; modelKey?: AIModelKey; full: string; shown: number; status: string; connected: boolean } | null>(null)
  const frameRef = useRef(0)

  useEffect(() => {
    const stopFrame = () => {
      if (frameRef.current) {
        window.cancelAnimationFrame(frameRef.current)
        frameRef.current = 0
      }
    }
    if (!enabled || !conversationId) {
      stopFrame()
      if (targetRef.current?.conversationId === conversationId) targetRef.current = null
      setLiveStream(current => current && current.conversationId === conversationId ? null : current)
      return
    }

    const abort = new AbortController()
    let active = true

    const emitState = () => {
      const state = targetRef.current
      if (!active || abort.signal.aborted || !state) return
      setLiveStream({
        conversationId: state.conversationId,
        requestId: state.requestId,
        modelKey: state.modelKey,
        content: state.full.slice(0, state.shown),
        status: state.status,
        connected: state.connected,
      })
    }

    const stepFrame = () => {
      frameRef.current = 0
      const state = targetRef.current
      if (!active || abort.signal.aborted || !state) return
      const remaining = state.full.length - state.shown
      if (remaining <= 0) return
      const step = prefersInstantReveal() ? remaining : Math.min(remaining, Math.max(4, Math.ceil(remaining / 8)))
      state.shown = safeSliceEnd(state.full, state.shown + step)
      emitState()
      if (state.shown < state.full.length) {
        frameRef.current = window.requestAnimationFrame(stepFrame)
      }
    }

    const scheduleReveal = (immediate: boolean) => {
      const state = targetRef.current
      if (!state) return
      const remaining = state.full.length - state.shown
      if (immediate || prefersInstantReveal() || remaining <= INSTANT_BURST_THRESHOLD) {
        stopFrame()
        state.shown = state.full.length
        emitState()
        return
      }
      if (!frameRef.current) {
        frameRef.current = window.requestAnimationFrame(stepFrame)
      }
    }

    const syncFinal = async () => {
      try {
        const latest = await aiApi.conversation(conversationId, abort.signal)
        if (!active || abort.signal.aborted) return
        stopFrame()
        onFinalConversation(latest)
        if (!latest.messages?.some(message => message.status === 'pending')) {
          targetRef.current = null
          setLiveStream(null)
          await onFinishedOverview(abort.signal)
        }
      } catch { /* 轮询兜底继续收口。 */ }
    }

    void subscribeConversationEvents(conversationId, {
      snapshot: snap => {
        if (!active || abort.signal.aborted) return
        if (snap.active && snap.request_id) {
          const full = (snap.content || '').slice(-STREAM_MAX_CHARS)
          targetRef.current = {
            conversationId: snap.conversation_id,
            requestId: snap.request_id,
            modelKey: snap.model_key,
            full,
            shown: full.length,
            status: snap.status || '',
            connected: true,
          }
          scheduleReveal(true)
        } else {
          targetRef.current = {
            conversationId: snap.conversation_id,
            requestId: '',
            full: '',
            shown: 0,
            status: '',
            connected: false,
          }
          emitState()
        }
      },
      event: event => {
        if (!active || abort.signal.aborted) return
        if (event.type === 'delta' && event.delta) {
          const prev = targetRef.current
          const same = Boolean(prev && prev.conversationId === event.conversation_id && prev.requestId === event.request_id)
          const rawNext = (same ? prev!.full : '') + event.delta
          const trimmed = rawNext.length > STREAM_MAX_CHARS
          const full = trimmed ? rawNext.slice(-STREAM_MAX_CHARS) : rawNext
          const shown = same ? (trimmed ? Math.max(0, prev!.shown - (rawNext.length - STREAM_MAX_CHARS)) : prev!.shown) : 0
          targetRef.current = {
            conversationId: event.conversation_id,
            requestId: event.request_id,
            modelKey: event.model_key || (same ? prev!.modelKey : undefined),
            full,
            shown,
            status: '',
            connected: true,
          }
          scheduleReveal(false)
        } else if (event.type === 'status') {
          const prev = targetRef.current
          const same = Boolean(prev && prev.conversationId === event.conversation_id && prev.requestId === event.request_id)
          targetRef.current = {
            conversationId: event.conversation_id,
            requestId: event.request_id,
            modelKey: event.model_key || (same ? prev!.modelKey : undefined),
            full: same ? prev!.full : '',
            shown: same ? prev!.shown : 0,
            status: event.message || '',
            connected: true,
          }
          emitState()
        } else if (event.type === 'done' || event.type === 'error') {
          void syncFinal()
        }
      },
    }, abort.signal).catch(() => { /* SSE 不可用时由既有 2 秒轮询平滑接管。 */ }).finally(() => {
      if (!active || abort.signal.aborted) return
      if (targetRef.current?.connected) {
        targetRef.current = { ...targetRef.current, connected: false }
        emitState()
      }
    })

    return () => {
      active = false
      stopFrame()
      abort.abort()
    }
  }, [enabled, conversationId, onFinalConversation, onFinishedOverview])

  return liveStream
}
