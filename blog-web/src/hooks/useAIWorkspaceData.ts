import { useCallback, useEffect, useRef, useState, type Dispatch, type RefObject, type SetStateAction } from 'react'
import { aiApi, type AIBridge, type AIImportedThread, type AIOverview } from '../api/ai'
import { aiProjectLinkApi, type ProjectLink } from '../api/aiProjectLink'
import { ApiError, errorMessage } from '../api/http'
import { useI18n } from '../i18n'
import useAIBridgeReceipts from './useAIBridgeReceipts'

interface Options {
  adminToken: string
  adminRole?: number
  alive: RefObject<boolean>
  setImportSelected: Dispatch<SetStateAction<string>>
  setImportHistory: Dispatch<SetStateAction<AIImportedThread | null>>
  setProjectLinkID: Dispatch<SetStateAction<string>>
  setLocalContinuation: Dispatch<SetStateAction<boolean>>
}

/** 工作台目录与电脑能力分别刷新；过期回执和卸载后的请求不能覆盖当前状态。 */
export default function useAIWorkspaceData({ adminToken, adminRole, alive, setImportSelected, setImportHistory, setProjectLinkID, setLocalContinuation }: Options) {
  const { t } = useI18n()
  const [overview, setOverview] = useState<AIOverview | null>(null)
  const [loadError, setLoadError] = useState('')
  const [overviewRefreshError, setOverviewRefreshError] = useState('')
  const [overviewRefreshBusy, setOverviewRefreshBusy] = useState(false)
  const overviewRevision = useRef(0)
  const [loading, setLoading] = useState(true)
  const [imports, setImports] = useState<AIImportedThread[]>([])
  const [importsLoaded, setImportsLoaded] = useState(false)
  const [projectLinks, setProjectLinks] = useState<ProjectLink[]>([])
  const projectLinksRevision = useRef(0)
  const [importDirectoryError, setImportDirectoryError] = useState('')
  const [bridge, setBridge] = useState<AIBridge | null>(null)
  const [bridgeReadFailed, setBridgeReadFailed] = useState(false)
  const bridgeRevision = useRef(0)
  const bridgeEnabled = useRef(false)
  const bridgeReadRequest = useRef<AbortController | null>(null)
  const bridgeReviewRequests = useRef(new Map<string, AbortController>())
  const bridgeReviewedJobs = useRef(new Map<string, string>())
  const importsRevision = useRef(0)
  const sharedAvailable = overview?.private_knowledge_enabled === true && adminRole === 0

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true); setLoadError('')
    const isTransient = (cause: unknown) => cause instanceof ApiError && (cause.code === 0 || (cause.code >= 500 && cause.code < 600) || cause.code === 10000)
    try {
      let value: AIOverview
      try {
        value = await aiApi.overview(signal)
      } catch (firstError) {
        if (signal?.aborted || !alive.current || !isTransient(firstError)) throw firstError
        await new Promise<void>(resolve => {
          const timer = window.setTimeout(resolve, 600)
          signal?.addEventListener('abort', () => { window.clearTimeout(timer); resolve() }, { once: true })
        })
        if (signal?.aborted || !alive.current) return
        value = await aiApi.overview(signal)
      }
      if (signal?.aborted || !alive.current) return
      setOverview(value)
      setOverviewRefreshError('')
    } catch (cause) { if (!signal?.aborted && alive.current) setLoadError(errorMessage(cause)) }
    finally { if (!signal?.aborted && alive.current) setLoading(false) }
  }, [])

  useEffect(() => {
    alive.current = true
    const abort = new AbortController(); void load(abort.signal)
    return () => {
      alive.current = false; abort.abort(); bridgeReadRequest.current?.abort()
      for (const request of bridgeReviewRequests.current.values()) request.abort()
    }
  }, [load])

  const refreshOverview = useCallback(async (signal?: AbortSignal) => {
    const revision = ++overviewRevision.current
    setOverviewRefreshBusy(true)
    try {
      const value = await aiApi.overview(signal)
      if (!alive.current || signal?.aborted || revision !== overviewRevision.current) return
      setOverview(value); setOverviewRefreshError('')
    } catch (cause) {
      if (alive.current && !signal?.aborted && revision === overviewRevision.current) setOverviewRefreshError(errorMessage(cause))
    } finally {
      if (alive.current && revision === overviewRevision.current) setOverviewRefreshBusy(false)
    }
  }, [])

  const refreshImports = useCallback(async (signal?: AbortSignal) => {
    const revision = ++importsRevision.current
    try {
      const value = await aiApi.imports(signal)
      // 初次读取与定时刷新可能重叠，旧目录不能恢复刚隐藏的聊天。
      if (!signal?.aborted && alive.current && revision === importsRevision.current) { setImports(value); setImportsLoaded(true); setImportDirectoryError('') }
    } catch (cause) {
      if (!signal?.aborted && alive.current && revision === importsRevision.current) setImportDirectoryError(errorMessage(cause))
    }
  }, [])

  useEffect(() => {
    if (!overview) return
    if (!overview.private_knowledge_enabled) { setImports([]); setImportsLoaded(false); setImportDirectoryError(''); setImportSelected(''); setImportHistory(null); return }
    const abort = new AbortController()
    void refreshImports(abort.signal)
    return () => abort.abort()
  }, [overview?.private_knowledge_enabled, refreshImports])

  const bridgeScope = `${adminToken}:${bridge?.device_id || ''}`
  const { preserveBridgeReviews, acceptBridgeCancellation } = useAIBridgeReceipts(bridgeScope, bridgeReviewedJobs, bridgeRevision, bridgeReadRequest, setBridge)

  const refreshBridge = useCallback(async (signal?: AbortSignal) => {
    if (!alive.current || !bridgeEnabled.current || signal?.aborted) return
    const revision = ++bridgeRevision.current
    bridgeReadRequest.current?.abort()
    const abort = new AbortController(); bridgeReadRequest.current = abort
    const cancel = () => abort.abort()
    signal?.addEventListener('abort', cancel, { once: true })
    try {
      const value = await aiApi.bridge(abort.signal)
      if (!alive.current || !bridgeEnabled.current || abort.signal.aborted || revision !== bridgeRevision.current) return
      setBridge(preserveBridgeReviews(value)); setBridgeReadFailed(false)
    } catch (cause) {
      if (!alive.current || !bridgeEnabled.current || abort.signal.aborted || revision !== bridgeRevision.current) return
      setBridge(current => current ? { ...current, online: false } : null); setBridgeReadFailed(true)
      throw cause
    } finally {
      signal?.removeEventListener('abort', cancel)
      if (bridgeReadRequest.current === abort) bridgeReadRequest.current = null
    }
  }, [preserveBridgeReviews])

  const refreshProjectLinks = useCallback(async (signal?: AbortSignal) => {
    if (!alive.current || signal?.aborted) return
    const revision = ++projectLinksRevision.current
    try {
      const value = await aiProjectLinkApi.list(signal)
      if (!signal?.aborted && alive.current && revision === projectLinksRevision.current) setProjectLinks(value.links || [])
    } catch {
      // 项目互通列表属于增强能力；读取失败不影响既有网页/Codex 历史列表。
    }
  }, [])

  useEffect(() => {
    if (!sharedAvailable) { setProjectLinks([]); setProjectLinkID(''); return }
    const abort = new AbortController()
    void refreshProjectLinks(abort.signal)
    return () => abort.abort()
  }, [sharedAvailable, refreshProjectLinks])

  useEffect(() => {
    bridgeEnabled.current = overview?.private_knowledge_enabled === true
    if (!overview?.private_knowledge_enabled) { bridgeReviewedJobs.current.clear(); for (const request of bridgeReviewRequests.current.values()) request.abort(); setBridge(null); setLocalContinuation(false); return }
    const abort = new AbortController(); let timer: ReturnType<typeof setTimeout>
    async function poll() {
      // 目录与电脑能力分别更新，一侧失败不丢弃另一侧已经返回的结果。
      await Promise.allSettled([
        refreshBridge(abort.signal),
        refreshImports(abort.signal),
        sharedAvailable ? refreshProjectLinks(abort.signal) : Promise.resolve(),
      ])
      if (!abort.signal.aborted) timer = setTimeout(() => { void poll() }, 5000)
    }
    void poll()
    return () => { bridgeEnabled.current = false; ++bridgeRevision.current; bridgeReadRequest.current?.abort(); abort.abort(); clearTimeout(timer) }
  }, [overview?.private_knowledge_enabled, sharedAvailable, refreshBridge, refreshImports, refreshProjectLinks])

  async function acknowledgeBridge(id: string, desktopJobs: AIBridge['jobs']) {
    const job = desktopJobs.find(value => value.id === id)
    if (!alive.current || !bridgeEnabled.current || !job || bridgeReviewRequests.current.has(id)) return
    const abort = new AbortController()
    bridgeReviewRequests.current.set(id, abort)
    try {
      const value = await aiApi.reviewBridge(id, abort.signal)
      if (!alive.current || !bridgeEnabled.current || abort.signal.aborted) return
      if (!value || value.id !== id || value.thread_id !== job.thread_id || value.executor === 'api' || !['failed', 'uncertain'].includes(value.status) || typeof value.reviewed_at !== 'string' || !Number.isFinite(Date.parse(value.reviewed_at))) throw new Error(t('服务响应格式不正确，请稍后重试。'))
      bridgeReviewedJobs.current.set(id, value.reviewed_at)
      // 单条核对回执只合并核对时间，旧轮询不能复活提醒或覆盖其他新任务。
      ++bridgeRevision.current
      bridgeReadRequest.current?.abort()
      setBridge(current => current ? { ...current, jobs: current.jobs.map(item => item.id === id ? { ...item, reviewed_at: value.reviewed_at } : item) } : current)
    } finally {
      if (bridgeReviewRequests.current.get(id) === abort) bridgeReviewRequests.current.delete(id)
    }
  }

  return {
    overview, setOverview, loading, loadError, load, overviewRefreshError, overviewRefreshBusy, refreshOverview,
    imports, importsLoaded, importDirectoryError, projectLinks, setProjectLinks, sharedAvailable,
    bridge, setBridge, bridgeReadFailed, bridgeScope, bridgeRevision, bridgeReadRequest,
    refreshBridge, acknowledgeBridge, acceptBridgeCancellation,
  }
}
