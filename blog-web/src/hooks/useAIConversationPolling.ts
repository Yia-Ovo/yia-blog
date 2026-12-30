import { useEffect, type Dispatch, type RefObject, type SetStateAction } from 'react'
import { aiApi, type AIConversation, type AIModelKey } from '../api/ai'
import type { AIWorkspaceDraft } from '../components/AIWorkspaceLayoutContext'
import { errorMessage } from '../api/http'

interface Options {
  selected: string; sending: boolean; originalMode: boolean; importUnavailable: boolean
  modelChoice: RefObject<{ revision: number; pending: AIModelKey | null }>
  request: RefObject<AIWorkspaceDraft['pendingRequest']>; liveStreamConnected: RefObject<boolean>
  setModelKey: Dispatch<SetStateAction<AIModelKey>>; setConversation: Dispatch<SetStateAction<AIConversation | null>>
  cacheConversation: (value: AIConversation) => void; setError: (message: string) => void
  refreshOverview: (signal?: AbortSignal) => Promise<void>
}

/** 网页会话与模型在空闲时持续同步，SSE 不可用时沿用轮询并取消旧目标请求。 */
export default function useAIConversationPolling({ selected, sending, originalMode, importUnavailable,
  modelChoice, request, liveStreamConnected, setModelKey, setConversation, cacheConversation, setError, refreshOverview }: Options) {
  useEffect(() => {
    if (!selected || originalMode || importUnavailable) { setConversation(null); return }
    const abort = new AbortController(); let timer: ReturnType<typeof setTimeout> | undefined
    async function poll() {
      try {
        const modelRevision = modelChoice.current.revision
        const value = await aiApi.conversation(selected, abort.signal)
        if (abort.signal.aborted) return
        cacheConversation(value)
        if (modelRevision === modelChoice.current.revision && modelChoice.current.pending === null && !request.current) setModelKey(value.model_key || 'default')
        setError('')
        if (value.messages?.some(message => message.status === 'pending')) timer = setTimeout(() => { void poll() }, liveStreamConnected.current ? 8000 : 2000)
        else {
          await refreshOverview(abort.signal)
          // 空闲时也读取跨端消息与模型选择；SSE 断开后仍能接到另一端的新回答。
          if (!abort.signal.aborted) timer = setTimeout(() => { void poll() }, liveStreamConnected.current ? 8000 : 3000)
        }
      } catch (cause) { if (!abort.signal.aborted) { setConversation(current => current?.id === selected ? current : null); setError(errorMessage(cause)); timer = setTimeout(() => { void poll() }, 5000) } }
    }
    void poll()
    return () => { abort.abort(); if (timer) clearTimeout(timer) }
  }, [selected, sending, originalMode, importUnavailable, refreshOverview, cacheConversation])

}
