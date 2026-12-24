import { useEffect, useRef, useState } from 'react'
import { aiApi, type AISharedView } from '../api/ai'
import { errorMessage } from '../api/http'
import { mergeSharedPages } from '../lib/aiSharedMessages'

interface Options {
  sharedAvailable: boolean
  sharedMode: boolean
  alive: React.RefObject<boolean>
  messagesPane: React.RefObject<HTMLDivElement | null>
  olderScroll: React.RefObject<{ height: number; top: number } | null>
  onDisableSharedMode: () => void
}

export default function useAISharedRecord({
  sharedAvailable,
  sharedMode,
  alive,
  messagesPane,
  olderScroll,
  onDisableSharedMode,
}: Options) {
  const [sharedRecord, setSharedRecord] = useState<AISharedView | null>(null)
  const sharedRecordRef = useRef<AISharedView | null>(null)
  const [sharedLoading, setSharedLoading] = useState(false)
  const [sharedError, setSharedError] = useState('')
  const [sharedRetry, setSharedRetry] = useState(0)
  const [sharedOlderLoading, setSharedOlderLoading] = useState(false)
  const sharedOlderRequest = useRef<AbortController | null>(null)

  useEffect(() => {
    if (!sharedAvailable || !sharedMode) {
      setSharedLoading(false); setSharedOlderLoading(false)
      if (!sharedAvailable) { onDisableSharedMode(); sharedRecordRef.current = null; setSharedRecord(null) }
      return
    }
    const abort = new AbortController(); let timer: ReturnType<typeof setTimeout> | undefined
    setSharedLoading(!sharedRecordRef.current)
    async function poll() {
      try {
        const value = await aiApi.shared(0, abort.signal)
        if (abort.signal.aborted || !alive.current) return
        const merged = mergeSharedPages(sharedRecordRef.current, value)
        sharedRecordRef.current = merged; setSharedRecord(merged); setSharedError('')
      } catch (cause) { if (!abort.signal.aborted && alive.current) setSharedError(errorMessage(cause)) }
      finally { if (!abort.signal.aborted && alive.current) setSharedLoading(false) }
      if (!abort.signal.aborted) timer = setTimeout(() => { void poll() }, 5000)
    }
    void poll()
    return () => {
      abort.abort(); clearTimeout(timer)
      const older = sharedOlderRequest.current
      sharedOlderRequest.current = null; older?.abort()
      // 重新加载也要释放旧分页忙状态；迟到的旧请求不能清掉新请求。
      if (alive.current) setSharedOlderLoading(false)
    }
  }, [sharedAvailable, sharedMode, sharedRetry, alive, onDisableSharedMode])

  useEffect(() => () => { sharedOlderRequest.current?.abort() }, [])

  async function loadSharedOlder() {
    if (!sharedMode || !sharedRecordRef.current?.next_before || sharedOlderLoading || sharedOlderRequest.current) return
    const abort = new AbortController(); sharedOlderRequest.current = abort
    const before = sharedRecordRef.current.next_before
    setSharedOlderLoading(true)
    try {
      const value = await aiApi.shared(before, abort.signal)
      if (abort.signal.aborted || !alive.current) return
      const merged = mergeSharedPages(sharedRecordRef.current, value, true)
      if (merged !== sharedRecordRef.current && messagesPane.current) olderScroll.current = { height: messagesPane.current.scrollHeight, top: messagesPane.current.scrollTop }
      sharedRecordRef.current = merged; setSharedRecord(merged); setSharedError('')
    } catch (cause) { if (!abort.signal.aborted && alive.current) setSharedError(errorMessage(cause)) }
    finally {
      if (sharedOlderRequest.current === abort) {
        sharedOlderRequest.current = null
        if (alive.current) setSharedOlderLoading(false)
      }
    }
  }

  return {
    sharedRecord,
    sharedLoading,
    sharedError,
    sharedOlderLoading,
    loadSharedOlder,
    retryShared: () => setSharedRetry(value => value + 1),
  }
}
