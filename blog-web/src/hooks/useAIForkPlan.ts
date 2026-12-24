import { useEffect, useRef, useState } from 'react'
import { aiApi, type AIForkPlan, type AIImportedThread, type AIModelKey } from '../api/ai'
import { errorMessage } from '../api/http'

interface Options {
  snapshotDraft: boolean
  originImportID: string
  modelKey: AIModelKey
  localThreadID: string
  selected: string
  originalMode: boolean
  conversationForkSnapshotID?: string
  alive: React.RefObject<boolean>
  t: (key: string) => string
}

export default function useAIForkPlan({
  snapshotDraft,
  originImportID,
  modelKey,
  localThreadID,
  selected,
  originalMode,
  conversationForkSnapshotID,
  alive,
  t,
}: Options) {
  const [forkPlan, setForkPlan] = useState<AIForkPlan | null>(null)
  const [forkNotes, setForkNotes] = useState('')
  const [forkError, setForkError] = useState('')
  const [forkRetry, setForkRetry] = useState(0)
  const forkIdentity = useRef<{ source: string; model: AIModelKey; id: string } | null>(null)
  const forkSourceDialog = useRef<HTMLDialogElement>(null)
  const forkSourceRequest = useRef<AbortController | null>(null)
  const [forkSource, setForkSource] = useState<AIImportedThread | null>(null)
  const [forkSourceError, setForkSourceError] = useState('')
  const [forkSourceBusy, setForkSourceBusy] = useState(false)

  useEffect(() => {
    if (!snapshotDraft) { setForkPlan(null); setForkError(''); forkIdentity.current = null; return }
    const abort = new AbortController()
    if (forkIdentity.current?.source !== originImportID || forkIdentity.current?.model !== modelKey) forkIdentity.current = { source: originImportID, model: modelKey, id: crypto.randomUUID() }
    const identity = forkIdentity.current
    setForkPlan(null); setForkError('')
    void aiApi.prepareFork(identity.id, originImportID, modelKey, abort.signal).then(value => {
      if (abort.signal.aborted || !alive.current) return
      if (value.id !== identity.id || value.source_id !== originImportID || value.model_key !== modelKey || !/^[a-f0-9]{64}$/.test(value.digest) || !Array.isArray(value.messages) || value.total_messages < value.messages.length) throw new Error(t('服务响应格式不正确，请稍后重试。'))
      setForkPlan(value)
    }).catch(cause => { if (!abort.signal.aborted && alive.current) setForkError(errorMessage(cause)) })
    return () => abort.abort()
  }, [snapshotDraft, originImportID, modelKey, forkRetry, alive, t])

  useEffect(() => {
    forkSourceDialog.current?.close(); forkSourceRequest.current?.abort(); setForkSource(null)
    return () => forkSourceRequest.current?.abort()
  }, [localThreadID, selected, originalMode])

  async function readForkSource(before = 0) {
    const id = forkPlan?.id || conversationForkSnapshotID
    if (!id || forkSourceBusy) return
    forkSourceRequest.current?.abort()
    const abort = new AbortController(); forkSourceRequest.current = abort
    setForkSourceBusy(true); setForkSourceError('')
    if (!before) { setForkSource(null); forkSourceDialog.current?.showModal() }
    try {
      const value = await aiApi.forkSource(id, before, abort.signal)
      if (abort.signal.aborted || !alive.current || value.id !== id) return
      setForkSource(current => before && current?.id === id ? { ...value, messages: [...(value.messages || []), ...(current.messages || [])] } : value)
    } catch (cause) { if (!abort.signal.aborted && alive.current) setForkSourceError(errorMessage(cause)) }
    finally { if (forkSourceRequest.current === abort && alive.current) setForkSourceBusy(false) }
  }

  function closeForkSource() {
    forkSourceDialog.current?.close()
    forkSourceRequest.current?.abort()
    setForkSourceBusy(false)
  }

  return {
    forkPlan,
    forkNotes,
    setForkNotes,
    forkError,
    retryFork: () => setForkRetry(value => value + 1),
    forkSourceDialog,
    forkSource,
    forkSourceError,
    forkSourceBusy,
    readForkSource,
    closeForkSource,
  }
}
