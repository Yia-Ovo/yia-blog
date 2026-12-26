import { useEffect, useRef, useState } from 'react'
import { aiStudyApi, type AIStudySnapshot } from '../api/aiStudy'
import { errorMessage } from '../api/http'

interface StudyState { scope: string; snapshot: AIStudySnapshot | null; loading: boolean; error: string }

export default function useAIStudySnapshot(originLinkId: string, studyId: string, adminToken: string, refreshKey = '') {
  const scope = `${adminToken}:${originLinkId}:${studyId}`
  const activeScope = useRef(scope); activeScope.current = scope
  const [retry, setRetry] = useState(0)
  const [state, setState] = useState<StudyState>({ scope, snapshot: null, loading: Boolean(originLinkId && studyId && adminToken), error: '' })

  useEffect(() => {
    if (!originLinkId || !studyId || !adminToken) { setState({ scope, snapshot: null, loading: false, error: '' }); return }
    let disposed = false, revision = 0
    let controller: AbortController | null = null
    const read = async () => {
      controller?.abort()
      const current = new AbortController(); controller = current
      const version = ++revision
      setState(previous => ({ scope, snapshot: previous.scope === scope ? previous.snapshot : null, loading: true, error: '' }))
      try {
        const snapshot = await aiStudyApi.snapshot(originLinkId, studyId, current.signal)
        if (disposed || current.signal.aborted || version !== revision || activeScope.current !== scope || snapshot.origin_link_id !== originLinkId || snapshot.study_id !== studyId) return
        setState({ scope, snapshot, loading: false, error: '' })
      } catch (cause) {
        if (!disposed && !current.signal.aborted && version === revision && activeScope.current === scope) setState({ scope, snapshot: null, loading: false, error: errorMessage(cause) })
      }
    }
    void read()
    const timer = window.setInterval(() => { if (document.visibilityState !== 'hidden') void read() }, 15000)
    return () => { disposed = true; revision++; controller?.abort(); window.clearInterval(timer) }
  }, [originLinkId, studyId, adminToken, scope, refreshKey, retry])

  return { ...(state.scope === scope ? state : { scope, snapshot: null, loading: Boolean(originLinkId && studyId && adminToken), error: '' }), refresh: () => setRetry(value => value + 1) }
}
