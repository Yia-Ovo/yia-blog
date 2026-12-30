import { useCallback, useEffect, useRef, type Dispatch, type RefObject, type SetStateAction } from 'react'
import { aiApi, type AIImportedThread } from '../api/ai'
import { errorMessage } from '../api/http'

interface Options {
  enabled: boolean
  activeHistoryID: string
  localThreadID: string
  importUnavailable: boolean
  snapshotDraft: boolean
  sending: boolean
  importBusy: boolean
  setImportBusy: Dispatch<SetStateAction<boolean>>
  setImportError: Dispatch<SetStateAction<string>>
  setImportHistory: Dispatch<SetStateAction<AIImportedThread | null>>
  alive: RefObject<boolean>
  importRequest: RefObject<AbortController | null>
  olderLoading: RefObject<boolean>
  attachmentLock: RefObject<boolean>
  messagesPane: RefObject<HTMLDivElement | null>
  olderScroll: RefObject<{ height: number; top: number } | null>
  onPrepare: (resumeUnavailable: boolean) => void
  onSelect: (id: string, cached: AIImportedThread | null) => void
}

/** 原聊天读取、分页和轮询共用有界缓存；切换取消请求，旧页位置由阅读层恢复。 */
export default function useAIImportedThread({
  enabled, activeHistoryID, localThreadID, importUnavailable, snapshotDraft, sending, importBusy,
  setImportBusy, setImportError, setImportHistory, alive, importRequest, olderLoading,
  attachmentLock, messagesPane, olderScroll, onPrepare, onSelect,
}: Options) {
  const importHistoryCache = useRef(new Map<string, AIImportedThread>())
  const cacheImportHistory = useCallback((value: AIImportedThread) => { const cache = importHistoryCache.current; cache.delete(value.id); cache.set(value.id, value); if (cache.size > 20) { const oldest = cache.keys().next().value; if (oldest) cache.delete(oldest) } }, [])
  useEffect(() => {
    if (!activeHistoryID || importBusy || importUnavailable || snapshotDraft) return
    const abort = new AbortController(); let timer: ReturnType<typeof setTimeout>
    async function poll() {
      try {
        const value = await aiApi.imported(activeHistoryID, 0, abort.signal)
        if (abort.signal.aborted || !alive.current) return
        setImportError('')
        setImportHistory(current => {
          const next = !current || current.id !== value.id
            ? value
            : (() => {
              const first = current.messages?.findIndex(m => m.id === value.messages?.[0]?.id) ?? -1
              return first >= 0 ? { ...value, next_before: current.next_before, messages: [...(current.messages || []).slice(0, first), ...(value.messages || [])] } : value
            })()
          cacheImportHistory(next)
          return next
        })
      } catch (cause) { if (!abort.signal.aborted && alive.current) setImportError(errorMessage(cause)) }
      if (!abort.signal.aborted) timer = setTimeout(() => { void poll() }, 5000)
    }
    void poll()
    return () => { abort.abort(); clearTimeout(timer) }
  }, [activeHistoryID, importBusy, importUnavailable, snapshotDraft])

  async function readImport(id: string, before = 0) {
    if (sending || importBusy || olderLoading.current || attachmentLock.current || !enabled) return
    if (before && importUnavailable) return
    const resumeUnavailable = !before && importUnavailable && id === localThreadID
    const cached = !before ? importHistoryCache.current.get(id) ?? null : null
    if (before) olderLoading.current = true
    if (!before) onPrepare(resumeUnavailable)
    importRequest.current?.abort()
    if (!before && cached && id !== activeHistoryID) {
      onSelect(id, cached)
      return
    }
    const abort = new AbortController(); importRequest.current = abort
    setImportBusy(true); setImportError('')
    if (!before) onSelect(id, cached)
    try {
      const value = await aiApi.imported(id, before, abort.signal)
      if (!alive.current || abort.signal.aborted) return
      if (before && messagesPane.current) olderScroll.current = { height: messagesPane.current.scrollHeight, top: messagesPane.current.scrollTop }
      setImportHistory(current => {
        const next = before && current?.id === id ? { ...value, messages: [...(value.messages || []), ...(current.messages || [])] } : value
        cacheImportHistory(next)
        return next
      })
    } catch (cause) {
      if (alive.current && !abort.signal.aborted) {
        if (!before) setImportHistory(current => current?.id === id ? current : null)
        setImportError(errorMessage(cause))
      }
    }
    finally { olderLoading.current = false; if (alive.current && !abort.signal.aborted) setImportBusy(false) }
  }

  return { readImport }
}
