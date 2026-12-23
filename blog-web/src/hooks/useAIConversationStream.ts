import { useEffect, useState } from 'react'
import { aiApi, subscribeConversationEvents } from '../api/ai'
import type { AIConversation, AIModelKey } from '../api/ai'

export interface LiveAIStreamState {
  conversationId: string
  requestId: string
  modelKey?: AIModelKey
  content: string
  status?: string
}

interface Options {
  enabled: boolean
  conversationId: string
  onFinalConversation: (conversation: AIConversation) => void
  onFinishedOverview: (signal: AbortSignal) => Promise<void>
}

// 订阅网页 AI 会话的端到端 SSE 实时吐字流；切会话或组件卸载立即取消，异常时静默交由轮询兜底。
export default function useAIConversationStream({ enabled, conversationId, onFinalConversation, onFinishedOverview }: Options) {
  const [liveStream, setLiveStream] = useState<LiveAIStreamState | null>(null)

  useEffect(() => {
    if (!enabled || !conversationId) {
      setLiveStream(current => current && current.conversationId === conversationId ? null : current)
      return
    }
    const abort = new AbortController()
    let active = true
    const syncFinal = async () => {
      try {
        const latest = await aiApi.conversation(conversationId, abort.signal)
        if (!active || abort.signal.aborted) return
        onFinalConversation(latest)
        if (!latest.messages?.some(message => message.status === 'pending')) {
          setLiveStream(null)
          await onFinishedOverview(abort.signal)
        }
      } catch { /* 轮询兜底继续收口。 */ }
    }
    void subscribeConversationEvents(conversationId, {
      snapshot: snap => {
        if (!active || abort.signal.aborted) return
        if (snap.active && snap.request_id) {
          setLiveStream({ conversationId: snap.conversation_id, requestId: snap.request_id, modelKey: snap.model_key, content: snap.content || '', status: snap.status })
        }
      },
      event: event => {
        if (!active || abort.signal.aborted) return
        if (event.type === 'delta' && event.delta) {
          setLiveStream(current => {
            const same = current && current.conversationId === event.conversation_id && current.requestId === event.request_id
            const prev = same ? current.content : ''
            return { conversationId: event.conversation_id, requestId: event.request_id, modelKey: event.model_key || (same ? current.modelKey : undefined), content: (prev + event.delta).slice(-120000), status: '' }
          })
        } else if (event.type === 'status') {
          setLiveStream(current => {
            const same = current && current.conversationId === event.conversation_id && current.requestId === event.request_id
            return { conversationId: event.conversation_id, requestId: event.request_id, modelKey: event.model_key || (same ? current.modelKey : undefined), content: same ? current.content : '', status: event.message || '' }
          })
        } else if (event.type === 'done' || event.type === 'error') {
          void syncFinal()
        }
      },
    }, abort.signal).catch(() => { /* SSE 不可用时由既有 2 秒轮询平滑接管。 */ })
    return () => { active = false; abort.abort() }
  }, [enabled, conversationId, onFinalConversation, onFinishedOverview])

  return liveStream
}
