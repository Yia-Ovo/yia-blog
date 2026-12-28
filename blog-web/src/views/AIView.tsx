import '../i18n/ai'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { aiApi } from '../api/ai'
import { aiProjectLinkApi } from '../api/aiProjectLink'
import type { ProjectLink } from '../api/aiProjectLink'
import type { AIAttachment, AIBridge, AIContextMode, AIConversation, AIImportedThread, AIMessage, AIModelKey, AIOverview } from '../api/ai'
import { ApiError, errorMessage } from '../api/http'
import UiIcon from '../components/UiIcon'
import AIModelPicker from '../components/AIModelPicker'
import AIProjectLinkChat from '../components/AIProjectLinkPanel'
import AIAttachmentMenu from '../components/AIAttachmentMenu'
import AIChatNavigator from '../components/AIChatNavigator'
import AIEmptyState from '../components/AIEmptyState'
import AIHistorySidebarContent from '../components/AIHistorySidebarContent'
import AIMessageListItem from '../components/AIMessageListItem'
import { AIBridgeLiveStatusBar, AILocalThreadBanner, AISharedModeBanner } from '../components/AIWorkspaceBanners'
import StatePanel from '../components/StatePanel'
import AIBridgePanel from '../components/AIBridgePanel'
import AIBridgeAttachmentDraft from '../components/AIBridgeAttachmentDraft'
import { useSessions } from '../hooks/useSessions'
import { useI18n } from '../i18n'
import useAIViewport from '../hooks/useAIViewport'
import useAIConversationStream from '../hooks/useAIConversationStream'
import useMediaQuery from '../hooks/useMediaQuery'
import { useAIWorkspaceLayout, type AIWorkspaceDraft } from '../components/AIWorkspaceLayoutContext'
import { getSessions } from '../stores/session'
import AIWorkspaceNavigation from '../components/AIWorkspaceNavigation'
import useAIForkPlan from '../hooks/useAIForkPlan'
import useAISharedRecord from '../hooks/useAISharedRecord'
import { getElementTopInPane } from '../lib/aiOutline'
import { AI_FILE_ACCEPT, attachmentImage } from '../lib/aiAttachments'
import { verifyBridgeAttachment } from '../lib/aiBridgeAttachments'
import { mergeOriginalBridgeMessages } from '../lib/aiBridgeMessages'
import { sharedMessages } from '../lib/aiSharedMessages'
import { aiModelName, aiMessageLabel } from '../lib/aiModels'
import useAILatestButton from '../hooks/useAILatestButton'
import useAIAttachmentComposer from '../hooks/useAIAttachmentComposer'
import { buildAIHistoryEntries } from '../lib/aiHistory'
import useAIConversationActions from '../hooks/useAIConversationActions'
import useAICloudChatRouting from '../hooks/useAICloudChatRouting'
import AIImagePreviewDialog from '../components/AIImagePreviewDialog'
import AIProjectResourcesDialog from '../components/AIProjectResourcesDialog'
import AIActionHint from '../components/AIActionHint'
import AIStudyStatus from '../components/AIStudyStatus'
import AIAnswerStyleToggle from '../components/AIAnswerStyleToggle'
import { aiStudyId } from '../lib/aiStudy'
import './ai.css'
import './ai-responsive.css'

const SHARED_RECORD_ID = 'shared-go-interview'

export default function AIView() {
  const { admin } = useSessions()
  return admin ? <AIWorkspace key={admin.token} /> : null
}

function AIWorkspace() {
  useAIViewport()
  const { t } = useI18n()
  const { admin } = useSessions()
  const layout = useAIWorkspaceLayout()
  const [restored] = useState(() => layout.draftRef?.current || null)
  const cachedDraft = useRef<AIWorkspaceDraft | null>(restored)
  const routeScroll = useRef<number | null>(restored?.scrollTop ?? null)
  const isMobile = useMediaQuery('(max-width: 760px)')
  const isCompactMobile = useMediaQuery('(max-width: 360px)')
  const historyCollapsed = false
  const navigationSlot = useRef<HTMLDivElement>(null)
  const [overview, setOverview] = useState<AIOverview | null>(null)
  const [conversation, setConversation] = useState<AIConversation | null>(null)
  const conversationCache = useRef(new Map<string, AIConversation>())
  const cacheConversation = useCallback((value: AIConversation) => { const cache = conversationCache.current; cache.delete(value.id); cache.set(value.id, value); if (cache.size > 30) { const oldest = cache.keys().next().value; if (oldest) cache.delete(oldest) } setConversation(value) }, [])
  const importHistoryCache = useRef(new Map<string, AIImportedThread>())
  const cacheImportHistory = useCallback((value: AIImportedThread) => { const cache = importHistoryCache.current; cache.delete(value.id); cache.set(value.id, value); if (cache.size > 20) { const oldest = cache.keys().next().value; if (oldest) cache.delete(oldest) } }, [])
  const liveStreamConnected = useRef(false)
  const [selected, setSelected] = useState(restored?.selected ?? '')
  const [input, setInput] = useState(restored?.input ?? '')
  const [bridgeUploading, setBridgeUploading] = useState(false)
  const [imagePreview, setImagePreview] = useState<AIAttachment | null>(null)
  const [resourcesOpen, setResourcesOpen] = useState(false)
  const [cloudOriginLinkID, setCloudOriginLinkID] = useState(restored?.cloudOriginLinkID ?? '')
  const [cloudStudyID, setCloudStudyID] = useState(restored?.cloudStudyID ?? '')
  const [contextMode, setContextMode] = useState<AIContextMode>(restored?.contextMode ?? 'general')
  const [modelKey, setModelKey] = useState<AIModelKey>(restored?.modelKey ?? 'default')
  const modelChoice = useRef<{ revision: number; pending: AIModelKey | null }>({ revision: 0, pending: null })
  const [sharedMode, setSharedMode] = useState(restored?.sharedMode ?? false)
  const disableSharedMode = useCallback(() => setSharedMode(false), [])
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const [loadError, setLoadError] = useState('')
  const [overviewRefreshError, setOverviewRefreshError] = useState('')
  const [overviewRefreshBusy, setOverviewRefreshBusy] = useState(false)
  const overviewRevision = useRef(0)
  const [loading, setLoading] = useState(true)
  const [imports, setImports] = useState<AIImportedThread[]>([])
  const [importsLoaded, setImportsLoaded] = useState(false)
  const [projectLinks, setProjectLinks] = useState<ProjectLink[]>([])
  const [projectLinkID, setProjectLinkID] = useState(restored?.projectLinkID ?? '')
  const projectLinksRevision = useRef(0)
  const [unavailableImportID, setUnavailableImportID] = useState('')
  const [importSelected, setImportSelected] = useState(restored?.importSelected ?? '')
  const [importHistory, setImportHistory] = useState<AIImportedThread | null>(null)
  const [originImportID, setOriginImportID] = useState(restored?.originImportID ?? '')
  const [importBusy, setImportBusy] = useState(false)
  const [importError, setImportError] = useState('')
  const [importDirectoryError, setImportDirectoryError] = useState('')
  const [bridge, setBridge] = useState<AIBridge | null>(null)
  const [bridgeReadFailed, setBridgeReadFailed] = useState(false)
  const bridgeRevision = useRef(0)
  const bridgeEnabled = useRef(false)
  const bridgeReadRequest = useRef<AbortController | null>(null)
  const bridgeReviewRequests = useRef(new Map<string, AbortController>())
  const bridgeReviewedJobs = useRef(new Map<string, string>())
  const bridgeFocusFrame = useRef(0)
  const [localContinuation, setLocalContinuation] = useState(restored?.localContinuation ?? false)
  const bridgeRequest = useRef<AIWorkspaceDraft['pendingBridgeRequest']>(restored?.pendingBridgeRequest ?? null)
  const acceptedBridgeRequests = useRef(new Set<string>())
  const [readingMode, setReadingMode] = useState(restored?.readingMode ?? false)
  const scrollIntent = useRef<'bottom' | 'pin-question' | 'manual'>('bottom')
  const lastProgrammaticTop = useRef<number | null>(null)
  const olderScroll = useRef<{ height: number; top: number } | null>(null)
  const olderLoading = useRef(false)
  const questionField = useRef<HTMLTextAreaElement>(null)
  const resumeQuestion = useRef(false)
  const importRequest = useRef<AbortController | null>(null)
  const importsRevision = useRef(0)
  const historyDialog = useRef<HTMLDialogElement>(null)
  const alive = useRef(true)
  const activeRequest = useRef<AbortController | null>(null)
  const bottom = useRef<HTMLDivElement>(null)
  const messagesPane = useRef<HTMLDivElement>(null)
  const { showLatest, resetLatest, updateLatest, markUserScroll, markScrollKey, markScrollbarScroll } = useAILatestButton(messagesPane, [selected, projectLinkID, importSelected, originImportID, sharedMode].join(':'))
  const messageContent = useRef<HTMLDivElement>(null)
  const chatProgress = useRef<HTMLDivElement>(null)
  const composing = useRef(false)
  const request = useRef<AIWorkspaceDraft['pendingRequest']>(restored?.pendingRequest ?? null)
  const localThreadID = importSelected || originImportID
  const importUnavailable = Boolean(localThreadID && (unavailableImportID === localThreadID || (importsLoaded && !imports.some(item => item.id === localThreadID))))
  const importUnavailableHint = '这段聊天已归档或尚未完成同步。草稿已保留，请选择其他聊天或新建对话。'
  const originalMode = localContinuation && Boolean(localThreadID)
  const draftCopy = !originalMode && !selected && Boolean(originImportID)
  const snapshotDraft = draftCopy && overview?.fork_snapshots === true
  const activeHistoryID = originalMode ? localThreadID : importSelected || (draftCopy ? originImportID : '')
  const { modelBusy, modelRequest, cancelModelRequest, openCloudChat, selectChatModel } = useAICloudChatRouting({ alive, conversationCache, cacheConversation, setOverview, setModelKey, modelChoice, onError: setError })
  function clearModelChoice() { cancelModelRequest(); modelChoice.current = { revision: modelChoice.current.revision + 1, pending: null } }
  const { forkPlan, forkNotes, setForkNotes, forkError, retryFork, forkSourceDialog, forkSource, forkSourceError, forkSourceBusy, readForkSource, closeForkSource } = useAIForkPlan({
    snapshotDraft, originImportID, modelKey, localThreadID, selected, originalMode, conversationForkSnapshotID: conversation?.fork_snapshot_id, alive, t,
  })
  useEffect(() => {
    setImagePreview(null)
  }, [activeHistoryID, selected, sharedMode, originalMode])
  const bridgeReady = Boolean(bridge?.device_id && bridge.thread_ids.includes(localThreadID))
  const sharedAvailable = overview?.private_knowledge_enabled === true && admin?.profile.role === 0
  const bridgeFilesEnabled = admin?.profile.role === 0 && overview?.private_knowledge_enabled === true && bridge?.files_enabled === true
  const bridgeFileHint = admin?.profile.role !== 0 ? '只有超管可以发送文件到电脑。' : bridge?.files_enabled === false ? '电脑同步需要更新后才能发送文件。' : '电脑接续暂时只支持文字，请使用网页聊天发送附件。'
  const isSwitchingWeb = Boolean(selected && !sharedMode && !importUnavailable && !activeHistoryID && conversation?.id !== selected)
  const isSwitchingImport = Boolean(activeHistoryID && !importUnavailable && !snapshotDraft && importHistory?.id !== activeHistoryID)
  const isSwitchingFork = Boolean(snapshotDraft && !forkPlan && !forkError)
  const isSwitchingChat = isSwitchingWeb || isSwitchingImport || isSwitchingFork
  const waiting = originalMode ? Boolean(bridge?.jobs.some(job => job.thread_id === localThreadID && job.executor === 'api' && ['queued', 'claimed', 'running'].includes(job.status))) : Boolean(selected && conversation?.id === selected && conversation.messages?.some(message => message.status === 'pending'))
  const { attachments, setAttachments, bridgeAttachments, setBridgeAttachments, pasteNoticeNames, setPasteNoticeNames, attachmentBusy, attachmentLock, attachmentFile, cameraFile, attachmentMenu, addAttachments, handleQuestionPaste, selectFiles } = useAIAttachmentComposer({ restored, selected, localThreadID, originalMode, sharedMode, importUnavailable, bridgeFilesEnabled, bridgeFileHint, sending, waiting, importBusy, alive, setError })
  cachedDraft.current = { input, selected, projectLinkID, importSelected, originImportID, localContinuation, sharedMode, cloudOriginLinkID, cloudStudyID, contextMode, modelKey, attachments, bridgeAttachments, historyCollapsed, readingMode, scrollTop: messagesPane.current?.scrollTop ?? cachedDraft.current?.scrollTop ?? 0, pendingRequest: request.current, pendingBridgeRequest: bridgeRequest.current }
  useLayoutEffect(() => () => {
    if (layout.draftRef && getSessions().admin?.token === admin?.token) layout.draftRef.current = cachedDraft.current
  }, [layout.draftRef, admin?.token])
  const bridgeFilesWaiting = bridgeAttachments.length > 0 || Boolean(bridge?.jobs.some(job => job.thread_id === localThreadID && job.attachments?.length && ['queued', 'claimed', 'running'].includes(job.status)))
  const bridgeStatus = bridgeReadFailed ? '暂时无法读取电脑连接，请稍后重试。' : !bridge?.device_id ? '请先连接电脑，消息才能发送到 Codex 原聊天。' : !bridgeReady ? '这段原聊天尚未由电脑同步，请等待同步完成。' : bridge.online ? '消息将交给电脑里的 Codex，可按需求修改项目。' : bridgeFilesWaiting ? '电脑离线，带附件的消息将排队等待电脑处理。' : '电脑离线，将由服务器回复，使用最近同步的项目资料。'
  const desktopJobs = originalMode ? bridge?.jobs.filter(job => job.thread_id === localThreadID && !('executor' in job && job.executor === 'api')) || [] : []
  const pendingDesktopJobs = desktopJobs.filter(job => ['queued', 'claimed', 'running'].includes(job.status)).reverse()
  const latestDesktopProblem = [...desktopJobs].reverse().find(job => (job.status === 'failed' || job.status === 'uncertain') && !job.reviewed_at) || null

  useEffect(() => {
    if (!importUnavailable) return
    // 保留失效目标和请求编号，不能把旧草稿自动发送到另一段聊天。
    setUnavailableImportID(localThreadID)
    importRequest.current?.abort(); activeRequest.current?.abort()
    setImportHistory(null); setConversation(null); setImportBusy(false); resetLatest(); setError('')
  }, [importUnavailable, localThreadID])

  useEffect(() => { acceptedBridgeRequests.current.clear() }, [localThreadID])

  useEffect(() => {
    const seen = new Map<string, number>()
    for (const message of importHistory?.messages || []) {
      if (message.role === 'user' && message.client_request_id) seen.set(message.client_request_id, (seen.get(message.client_request_id) || 0) + 1)
    }
    for (const [id, count] of seen) if (count === 1) acceptedBridgeRequests.current.delete(id)
  }, [importHistory])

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
    return () => { alive.current = false; abort.abort(); activeRequest.current?.abort(); modelRequest.current?.abort(); importRequest.current?.abort(); bridgeReadRequest.current?.abort(); for (const request of bridgeReviewRequests.current.values()) request.abort(); cancelAnimationFrame(bridgeFocusFrame.current) }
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

  const preserveBridgeReviews = useCallback((value: AIBridge | null) => {
    if (!value) return null
    const ids = new Set(value.jobs.map(job => job.id))
    for (const id of bridgeReviewedJobs.current.keys()) if (!ids.has(id)) bridgeReviewedJobs.current.delete(id)
    return { ...value, jobs: value.jobs.map(job => job.reviewed_at || !bridgeReviewedJobs.current.has(job.id) ? job : { ...job, reviewed_at: bridgeReviewedJobs.current.get(job.id) }) }
  }, [])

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

  function viewBridgeOriginal(threadID: string) {
    // 当前弹窗只列出本聊天任务；查看结果不重新读取或清除草稿、附件与未确认回执。
    if (!alive.current || !originalMode || threadID !== localThreadID) return false
    // 原生弹窗先由子组件关闭，再把焦点交还消息区，避免在 inert 区域聚焦失败。
    cancelAnimationFrame(bridgeFocusFrame.current)
    bridgeFocusFrame.current = requestAnimationFrame(() => { bridgeFocusFrame.current = 0; if (alive.current) messagesPane.current?.focus({ preventScroll: true }) })
    return true
  }

  async function acknowledgeBridge(id: string) {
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
    if (sending || importBusy || olderLoading.current || attachmentLock.current || !overview?.private_knowledge_enabled) return
    if (before && importUnavailable) return
    const resumeUnavailable = !before && importUnavailable && id === localThreadID
    const cached = !before ? importHistoryCache.current.get(id) ?? null : null
    if (before) olderLoading.current = true
    if (!before) { clearModelChoice(); setCloudOriginLinkID(''); setCloudStudyID(''); setSharedMode(false); setProjectLinkID(''); if (!resumeUnavailable) { setAttachments([]); setBridgeAttachments([]); setPasteNoticeNames([]); bridgeRequest.current = null }; setUnavailableImportID(''); setLocalContinuation(true); setOriginImportID(''); setError('') }
    importRequest.current?.abort()
    if (!before && cached && id !== activeHistoryID) {
      scrollIntent.current = 'bottom'; setSelected(''); setConversation(null); setImportSelected(id); setImportHistory(cached); setContextMode('project'); setImportError(''); request.current = null; historyDialog.current?.close()
      return
    }
    const abort = new AbortController(); importRequest.current = abort
    setImportBusy(true); setImportError('')
    if (!before) { scrollIntent.current = 'bottom'; setSelected(''); setConversation(null); setImportSelected(id); if (cached) setImportHistory(cached); setContextMode('project'); request.current = null; historyDialog.current?.close() }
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

  const { sharedRecord, sharedLoading, sharedError, sharedOlderLoading, loadSharedOlder, retryShared } = useAISharedRecord({
    sharedAvailable, sharedMode, alive, messagesPane, olderScroll, onDisableSharedMode: disableSharedMode,
  })

  const visibleMessages = useMemo(() => {
    if (importUnavailable) return undefined
    if (sharedMode) return sharedMessages(sharedRecord, conversation?.messages)
    if (snapshotDraft) {
      if (forkPlan) return forkPlan.messages
      if (!forkError && importHistory?.id === originImportID) return importHistory.messages?.slice(-20)
      return undefined
    }
    const history = activeHistoryID
      ? (importHistory?.id === activeHistoryID ? importHistory.messages : !importError ? importHistory?.messages : undefined)
      : conversation?.messages
    if (draftCopy) return history?.slice(-20).map(message => ({ ...message, content: Array.from(message.content).slice(0, 4000).join('') }))
    if (!originalMode || isSwitchingImport) return history
    return mergeOriginalBridgeMessages(history, bridge?.jobs.filter(job => job.thread_id === localThreadID) || [], acceptedBridgeRequests.current)
  }, [activeHistoryID, importHistory, importError, isSwitchingImport, conversation?.messages, originalMode, draftCopy, snapshotDraft, forkPlan, forkError, originImportID, bridge?.jobs, localThreadID, importUnavailable, sharedMode, sharedRecord])
  const extraMessageCount = originalMode ? Math.max(0, (visibleMessages?.length || 0) - (importHistory?.messages?.length || 0)) : 0

  function setPaneScrollTop(pane: HTMLDivElement, nextTop: number) {
    pane.scrollTop = nextTop
    lastProgrammaticTop.current = Math.round(pane.scrollTop)
  }

  function attachmentLoaded() {
    const pane = messagesPane.current
    if (pane) {
      if (scrollIntent.current === 'bottom') setPaneScrollTop(pane, pane.scrollHeight)
      else if (scrollIntent.current === 'pin-question') {
        const users = pane.querySelectorAll<HTMLElement>('.ai-message-user')
        const lastUser = users[users.length - 1]
        if (lastUser && pane.scrollHeight > pane.clientHeight) {
          const targetTop = Math.max(0, getElementTopInPane(pane, lastUser) - 12)
          setPaneScrollTop(pane, Math.min(targetTop, Math.max(0, pane.scrollHeight - pane.clientHeight)))
        }
      }
    }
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
    const away = !!pane.querySelector('.ai-message') && distanceFromBottom > 100
    const programmatic = fromUserScroll && lastProgrammaticTop.current !== null && Math.abs(pane.scrollTop - lastProgrammaticTop.current) <= 2
    updateLatest(fromUserScroll && !programmatic)
    if (fromUserScroll) {
      if (programmatic) {
        lastProgrammaticTop.current = null
        return
      }
      lastProgrammaticTop.current = null
      if (away) scrollIntent.current = 'manual'
      else if (distanceFromBottom <= 32 && pane.scrollTop > 20 && pane.scrollHeight > pane.clientHeight + 120) scrollIntent.current = 'bottom'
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

  function scrollMessages() {
    updateScroll(true)
    const pane = messagesPane.current
    if (pane && sharedMode && scrollIntent.current === 'manual' && pane.scrollTop <= 24 && pane.scrollHeight > pane.clientHeight + 100 && sharedRecord?.next_before && !sharedOlderLoading) { void loadSharedOlder(); return }
    if (!pane || scrollIntent.current !== 'manual' || pane.scrollTop > 24 || pane.scrollHeight <= pane.clientHeight + 100 || !activeHistoryID || importHistory?.id !== activeHistoryID || !importHistory.next_before || olderLoading.current) return
    void readImport(activeHistoryID, importHistory.next_before)
  }

  function toggleFocus() {
    const pane = messagesPane.current
    if (pane) olderScroll.current = { height: pane.scrollHeight, top: pane.scrollTop }
    resumeQuestion.current = false
    questionField.current?.blur()
    if (layout.focusMode) setReadingMode(false)
    layout.setFocusMode(!layout.focusMode)
  }

  useEffect(() => {
    if (isMobile || !layout.focusMode) return
    const exit = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented || document.querySelector('dialog[open], .ai-outline-panel')) return
      resumeQuestion.current = false
      setReadingMode(false)
      layout.setFocusMode(false)
      questionField.current?.blur()
    }
    document.addEventListener('keydown', exit)
    return () => document.removeEventListener('keydown', exit)
  }, [isMobile, layout.focusMode, layout.setFocusMode])

  function toggleReading() {
    const pane = messagesPane.current
    if (pane && scrollIntent.current === 'manual') olderScroll.current = { height: pane.scrollHeight, top: pane.scrollTop }
    resumeQuestion.current = readingMode
    if (!readingMode) questionField.current?.blur()
    setReadingMode(current => !current)
  }

  const hasPendingWebReply = !originalMode && !importUnavailable && Boolean(selected && conversation?.id === selected && conversation.messages?.some(message => message.role === 'assistant' && message.status === 'pending'))
  const liveStream = useAIConversationStream({
    enabled: hasPendingWebReply,
    conversationId: selected,
    onFinalConversation: cacheConversation,
    onFinishedOverview: refreshOverview,
  })
  liveStreamConnected.current = Boolean(hasPendingWebReply && liveStream?.connected && liveStream.conversationId === selected)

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
    } else if (!visibleMessages?.length) {
      setPaneScrollTop(pane, 0)
    } else if (scrollIntent.current === 'pin-question') {
      const users = pane.querySelectorAll<HTMLElement>('.ai-message-user')
      const lastUser = users[users.length - 1]
      if (lastUser && pane.scrollHeight > pane.clientHeight) {
        const targetTop = Math.max(0, getElementTopInPane(pane, lastUser) - 12)
        setPaneScrollTop(pane, Math.min(targetTop, Math.max(0, pane.scrollHeight - pane.clientHeight)))
      }
    } else if (scrollIntent.current === 'bottom') {
      setPaneScrollTop(pane, pane.scrollHeight)
    }
    updateScroll(false)
  }, [visibleMessages, waiting, liveStream?.content.length, liveStream?.status, originalMode ? bridge?.jobs : null, readingMode, layout.focusMode])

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
    const observer = new ResizeObserver(() => updateScroll(false))
    observer.observe(pane)
    // 图片、代码展开和回答更新也可能只改变内容高度。
    if (messageContent.current) observer.observe(messageContent.current)
    return () => observer.disconnect()
  }, [loading])

  function choose(id: string) {
    if (sending || importBusy || attachmentLock.current) return
    const item = overview?.conversations.find(value => value.id === id)
    setForkNotes(item?.fork_notes || '')
    if (item?.origin_import_id && (!importsLoaded || !imports.some(value => value.id === item.origin_import_id))) return
    setCloudOriginLinkID(item?.origin_link_id || ''); setCloudStudyID(item?.study_id || '')
    const resumeUnavailableCopy = importUnavailable && id === selected && item?.origin_import_id === localThreadID && request.current?.conversation === id && request.current.importID === localThreadID
    // 恢复同一网页副本时保留丢失回执的请求与附件，其他目标仍使用新请求。
    if (!resumeUnavailableCopy) { setAttachments([]); setPasteNoticeNames([]); request.current = null }
    setUnavailableImportID(''); setBridgeAttachments([]); scrollIntent.current = 'bottom'
    const mode = item?.context_mode || 'general'
    clearModelChoice()
    if (item) setModelKey(resumeUnavailableCopy ? request.current!.modelKey : item.model_key || 'default')
    setImportSelected(''); setImportHistory(null); setOriginImportID(item?.origin_import_id || '')
    setLocalContinuation(false); setContextMode(mode); setSelected(id)
    if (!id) setConversation(null)
    else {
      const cached = conversationCache.current.get(id)
      if (cached) setConversation(cached)
    }
    setProjectLinkID('')
    setSharedMode(item?.shared_record_id === SHARED_RECORD_ID && !item.origin_import_id)
    setError(''); setImportError(''); historyDialog.current?.close(); bridgeRequest.current = null
  }

  function openProjectLink(id: string) {
    if (!sharedAvailable || sending || importBusy || attachmentLock.current) return
    clearModelChoice()
    setCloudOriginLinkID(''); setCloudStudyID('')
    importRequest.current?.abort()
    setUnavailableImportID(''); setImportSelected(''); setImportHistory(null); setOriginImportID(''); setLocalContinuation(false)
    setSelected(''); setConversation(null); setSharedMode(false); setProjectLinkID(id)
    setError(''); setImportError(''); historyDialog.current?.close()
  }

  async function continueInCloud(draft = '', requestedModel?: AIModelKey) {
    if (sending || importBusy || attachmentLock.current || modelBusy || modelRequest.current || request.current || bridgeRequest.current) return
    const link = projectLinks.find(item => item.link_id === projectLinkID)
    if (!link) return
    const studyID = aiStudyId(link.project_id)
    await openCloudChat({ origin_link_id: link.link_id, study_id: studyID, context_mode: 'project', ...(requestedModel ? { model_key: requestedModel } : {}) }, result => {
      const target = result.conversation
      // 同主题会话与可信来源由服务器选择，打开成功前保留原输入和本机任务。
      setCloudOriginLinkID(target.origin_link_id || link.link_id); setCloudStudyID(target.study_id || studyID)
      setProjectLinkID(''); setSharedMode(false); setSelected(target.id)
      setImportSelected(''); setImportHistory(null); setOriginImportID(''); setLocalContinuation(false)
      setInput(draft)
      setContextMode(target.context_mode); setError(''); setImportError('')
      requestAnimationFrame(() => document.getElementById('ai-question')?.focus({ preventScroll: true }))
    })
  }

  async function changeModel(key: AIModelKey) {
    if (importUnavailable || sending || waiting || importBusy || attachmentLock.current || modelBusy || modelRequest.current || (!originalMode && key === modelKey)) return
    if (request.current) { setError(t('上次发送结果尚未确认，请先重试或核对后再切换模型。')); return }
    if (originalMode) {
      if (bridgeRequest.current) { setError(t('上次发送结果尚未确认，请先重试或核对后再切换模型。')); return }
      if (bridgeAttachments.length) { setError(t('发送或移除附件后再切换聊天模式。')); return }
      if (importHistory?.id !== localThreadID) return
      // 切换到新网页聊天；首次发送由服务器继承最近记录，不执行原聊天任务。
      setOriginImportID(localThreadID); setImportSelected(''); setSelected(''); setLocalContinuation(false)
      setConversation(null); setContextMode('project'); setImportError('')
      scrollIntent.current = 'manual'
    }
    await selectChatModel(selected, key, cloudOriginLinkID || conversation?.origin_link_id, !selected || originalMode)
  }

  function continueImport() {
    if (importUnavailable || !localThreadID || importBusy || sending || attachmentLock.current) return
    clearModelChoice()
    if (bridgeAttachments.length) { setError(t('发送或移除附件后再切换聊天模式。')); return }
    const resumeCopyRequest = request.current?.conversation === selected && request.current.importID === localThreadID && request.current.contextMode === 'project' && request.current.modelKey === modelKey
    if (!resumeCopyRequest) { setAttachments([]); request.current = null }
    setOriginImportID(localThreadID); setImportSelected(''); setLocalContinuation(false)
    // 只切换查看路线，保留同绑定网页请求及原聊天可能已入队的请求编号。
    setConversation(null); setContextMode('project')
    setError(''); setImportError(''); document.getElementById('ai-question')?.focus({ preventScroll: true })
  }

  function continueOriginal() {
    if (importUnavailable || !localThreadID || importBusy || sending || attachmentLock.current || attachments.length) return
    setLocalContinuation(true); request.current = null
    setError(''); setImportError(''); scrollIntent.current = 'bottom'; document.getElementById('ai-question')?.focus({ preventScroll: true })
  }

  function changeContext(mode: AIContextMode) {
    if (importUnavailable || sending || waiting || importBusy || attachmentLock.current) return
    clearModelChoice()
    setCloudOriginLinkID(''); setCloudStudyID('')
    setAttachments([])
    setBridgeAttachments([])
    setPasteNoticeNames([])
    // 每段对话使用固定模式，切换后开始新对话，不继承私人历史。
    setSelected(''); setConversation(null); request.current = null; setContextMode(mode); setProjectLinkID('')
    setSharedMode(false)
    setImportSelected(''); setImportHistory(null); setOriginImportID('')
    setLocalContinuation(false); bridgeRequest.current = null; setImportError('')
    setError('')
  }

  async function send(event: FormEvent) {
    event.preventDefault()
    if (snapshotDraft && !forkPlan) return
    if (isSwitchingWeb) return
    const content = input.trim()
    if (importUnavailable || (!content && !attachments.length && !bridgeAttachments.length) || sending || waiting || (actionBusy && actionTarget === selected) || importBusy || attachmentLock.current || (!originalMode && !modelAvailable) || (activeHistoryID && importHistory?.id !== activeHistoryID) || modelBusy) return
    if ([...content].length > 4000) { setError(t('问题最多 4000 字。')); return }
    if (!originalMode && bridgeAttachments.length) { setError(t('发送或移除附件后再切换聊天模式。')); return }
    if (originalMode) {
      if (attachments.length) { setError(t('电脑接续暂时只支持文字，请使用网页聊天发送附件。')); return }
      if (bridgeAttachments.length > 3) { setError(t('每次最多添加 3 个附件。')); return }
      if (bridgeAttachments.length && !bridgeFilesEnabled) { setError(t(bridgeFileHint)); return }
      if (!bridgeReady) { setError(t(bridgeStatus)); return }
      setSending(true); setError('')
      let pendingRequest = bridgeRequest.current
      let drafts = bridgeAttachments, attachmentIds = drafts.map(value => value.id)
      if (!pendingRequest || pendingRequest.thread !== localThreadID || pendingRequest.content !== content || JSON.stringify(pendingRequest.attachmentIds) !== JSON.stringify(attachmentIds)) {
        const previousRequest = pendingRequest
        if (previousRequest) {
          // 旧消息可能已接受并绑定附件；新消息保留原 File，用新 ID 重传，不能重新绑定旧附件。
          drafts = drafts.map(value => previousRequest.attachmentIds.includes(value.id) ? { ...value, id: crypto.randomUUID(), uploaded: undefined } : value)
          attachmentIds = drafts.map(value => value.id)
          setBridgeAttachments(drafts)
        }
        pendingRequest = { id: crypto.randomUUID(), thread: localThreadID, content, attachmentIds }
        bridgeRequest.current = pendingRequest
      }
      if (drafts.length) attachmentLock.current = true
      const abort = new AbortController(); activeRequest.current = abort
      try {
        if (drafts.some(value => !value.uploaded)) setBridgeUploading(true)
        for (const draft of drafts) {
          if (draft.uploaded) continue
          const uploaded = verifyBridgeAttachment(await aiApi.uploadBridgeAttachment(draft.id, localThreadID, draft.file, abort.signal, draft.uploadName), draft)
          if (!alive.current || abort.signal.aborted) return
          setBridgeAttachments(current => current.map(value => value.id === draft.id ? { ...value, uploaded } : value))
        }
        setBridgeUploading(false)
        if (!alive.current || abort.signal.aborted) return
        const job = await aiApi.sendBridge(pendingRequest.id, localThreadID, content, abort.signal, attachmentIds)
        if (!alive.current || abort.signal.aborted) return
        // 接收回执立即使旧快照失效，不能把刚接受的任务覆盖掉。
        ++bridgeRevision.current; bridgeReadRequest.current?.abort()
        if (attachmentIds.length) acceptedBridgeRequests.current.add(job.id)
        setBridge(current => current ? { ...current, jobs: [...current.jobs.filter(value => value.id !== job.id), job] } : current)
        setInput(''); setBridgeAttachments([]); setPasteNoticeNames([]); bridgeRequest.current = null; resetLatest(); scrollIntent.current = 'pin-question'
        // 任务已接受；状态刷新失败不能提示发送失败，避免用户重复发送。
        try { await refreshBridge(abort.signal) } catch { /* 读取失败由桥接状态单独展示。 */ }
      } catch (cause) { if (alive.current && !abort.signal.aborted) setError(errorMessage(cause)) }
      finally { attachmentLock.current = false; if (alive.current) { setSending(false); setBridgeUploading(false) } }
      return
    }
    setSending(true); setError('')
    const importID = importSelected || originImportID
    // 继续已有共享会话时保留服务器绑定，重试仍使用同一关联和请求编号。
    const sharedRecordID = sharedMode ? SHARED_RECORD_ID : selected ? (conversation?.id === selected ? conversation.shared_record_id : undefined) || overview?.conversations.find(item => item.id === selected)?.shared_record_id || '' : ''
    const mode = importID || sharedRecordID ? 'project' : contextMode
    const snapshotID = forkPlan?.id || conversation?.fork_snapshot_id || overview?.conversations.find(item => item.id === selected)?.fork_snapshot_id
    const notes = snapshotDraft ? forkNotes : conversation?.fork_notes || overview?.conversations.find(item => item.id === selected)?.fork_notes || ''
    const originLinkID = cloudOriginLinkID || conversation?.origin_link_id || overview?.conversations.find(item => item.id === selected)?.origin_link_id || ''
    const studyID = cloudStudyID || conversation?.study_id || overview?.conversations.find(item => item.id === selected)?.study_id || ''
    const id = selected || forkPlan?.id || (request.current?.content === content ? request.current.conversation : crypto.randomUUID())
    if (!request.current || request.current.content !== content || request.current.conversation !== id || request.current.contextMode !== mode || request.current.modelKey !== modelKey || request.current.importID !== importID || request.current.sharedRecordID !== sharedRecordID || request.current.attachments !== attachments || request.current.forkID !== snapshotID || request.current.forkNotes !== notes || request.current.originLinkID !== originLinkID || request.current.studyID !== studyID) request.current = { id: crypto.randomUUID(), conversation: id, content, contextMode: mode, modelKey, importID, sharedRecordID, attachments, forkID: snapshotID, forkNotes: notes, originLinkID, studyID }
    const abort = new AbortController(); activeRequest.current = abort
    try {
      const value = await aiApi.send(id, request.current.id, content, abort.signal, mode, importID || undefined, attachments.length ? attachments : undefined, modelKey, sharedRecordID || undefined, snapshotID ? { fork_snapshot_id: snapshotID, fork_notes: notes } : undefined, undefined, originLinkID || undefined, studyID || undefined)
      if (!alive.current || abort.signal.aborted) return
      clearModelChoice()
      finishEdit(); resetLatest(); scrollIntent.current = 'pin-question'; setInput(''); setAttachments([]); setPasteNoticeNames([]); setImportSelected(''); setImportHistory(null); setOriginImportID(importID); setContextMode(mode); cacheConversation(value); setSelected(id); request.current = null
      // 发送回执已确认，目录刷新失败不能变成发送失败或重复请求。
      await refreshOverview(abort.signal)
    } catch (cause) { if (alive.current && !abort.signal.aborted) setError(errorMessage(cause)) }
    finally { if (alive.current) setSending(false) }
  }

  async function retryReply(userMessage: AIMessage) {
    if (originalMode || sharedMode || draftCopy || importUnavailable || isSwitchingWeb || sending || waiting || importBusy || attachmentLock.current || !modelAvailable || !selected || request.current || modelBusy) return
    const content = userMessage.content.trim()
    const retryAttachments = userMessage.attachments || []
    if (!content && !retryAttachments.length) return
    setSending(true); setError('')
    const importID = originImportID
    const sharedRecordID = (conversation?.id === selected ? conversation.shared_record_id : undefined) || overview?.conversations.find(item => item.id === selected)?.shared_record_id || ''
    const mode = importID || sharedRecordID ? 'project' : contextMode
    const snapshotID = conversation?.fork_snapshot_id || overview?.conversations.find(item => item.id === selected)?.fork_snapshot_id
    const notes = conversation?.fork_notes || overview?.conversations.find(item => item.id === selected)?.fork_notes || ''
    const retryRequestId = crypto.randomUUID()
    const abort = new AbortController(); activeRequest.current = abort
    try {
      const value = await aiApi.send(selected, retryRequestId, content, abort.signal, mode, importID || undefined, retryAttachments.length ? retryAttachments : undefined, modelKey, sharedRecordID || undefined, snapshotID ? { fork_snapshot_id: snapshotID, fork_notes: notes } : undefined, undefined, conversation?.origin_link_id || overview?.conversations.find(item => item.id === selected)?.origin_link_id, conversation?.study_id || overview?.conversations.find(item => item.id === selected)?.study_id)
      if (!alive.current || abort.signal.aborted) return
      clearModelChoice()
      resetLatest(); scrollIntent.current = 'pin-question'
      cacheConversation(value)
      await refreshOverview(abort.signal)
    } catch (cause) { if (alive.current && !abort.signal.aborted) setError(errorMessage(cause)) }
    finally { if (alive.current) setSending(false) }
  }

  const { remove, messageAction, beginEdit, cancelEdit, finishEdit, editingId, actionBusy, actionTarget } = useAIConversationActions({
    selected, disabled: sending || waiting || importBusy || attachmentBusy, alive, draft: { input, attachments },
    onDraft: draft => { setInput(draft.input); setAttachments(draft.attachments); requestAnimationFrame(() => questionField.current?.focus({ preventScroll: true })) },
    onUpdated: cacheConversation, onRemoved: id => { conversationCache.current.delete(id); setOverview(current => current ? { ...current, conversations: current.conversations.filter(item => item.id !== id) } : current) },
    onLeave: () => choose(''), onError: setError, refresh: refreshOverview,
  })
  const composerFeedback = sending ? '正在发送，请稍候…' : waiting ? '发送已接受，等待回复。' : request.current || bridgeRequest.current ? '发送结果待确认，请重试或核对。' : ''

  const privateKnowledge = overview?.private_knowledge_enabled === true && contextMode === 'project'
  const modelOptions = overview?.models || [{ id: 'default' as const, name: overview?.model || 'yia-blog', model: overview?.model || '' }]
  const activeModel = modelOptions.find(option => option.id === modelKey)
  const modelAvailable = Boolean(activeModel)
  const modelLabel = activeModel ? aiModelName(activeModel) : t('当前模型未启用')
  const modelPicker = (originalMode || modelOptions.length > 1 || !modelAvailable) && <AIModelPicker value={originalMode ? 'codex' : modelKey} options={modelOptions} label={t('选择模型')} title={t(originalMode ? '选择模型，继承记录并新建聊天。' : '切换模型用于后续消息，保留当前对话和资料。')} unavailableLabel={originalMode ? 'Codex' : t('当前模型未启用')} disabled={importUnavailable || sending || waiting || importBusy || attachmentBusy || modelBusy} onChange={key => { void changeModel(key) }} />
  const showProjectToggle = Boolean(overview?.private_knowledge_enabled && !originalMode)
  const hasComposerToggles = showProjectToggle
  const composerStatusText = bridgeUploading ? t('正在上传附件…') : attachmentBusy ? t('正在处理附件…') : ''
  const composerFallbackLabel = originalMode ? t('Codex 原聊天') : localThreadID ? t('网页副本 · 项目资料') : modelLabel
  const activeProjectLink = sharedAvailable && projectLinkID ? projectLinks.find(item => item.link_id === projectLinkID) || null : null
  const historyEntries = buildAIHistoryEntries(overview, imports, importsLoaded, projectLinks, sharedAvailable)
  const renderHistory = () => overview && <AIHistorySidebarContent
    overview={overview} privateKnowledge={privateKnowledge} projectLinkID={projectLinkID} originalMode={originalMode}
    localThreadID={localThreadID} selected={selected} sending={sending} importBusy={importBusy} attachmentBusy={attachmentBusy}
    importsLoaded={importsLoaded} overviewRefreshError={overviewRefreshError} overviewRefreshBusy={overviewRefreshBusy}
    importError={importError} importDirectoryError={importDirectoryError} modelOptions={modelOptions} entries={historyEntries}
    onNewThread={() => choose('')} onSelectLink={openProjectLink} onSelectImport={id => { void readImport(id) }}
    onSelectWeb={choose} onRefreshOverview={() => { void refreshOverview() }}
  />

  const bridgePanel = overview?.private_knowledge_enabled && <AIBridgePanel key={`${bridge?.device_id || ''}:${localThreadID}`} value={bridge} refresh={refreshBridge} jobs={desktopJobs} onViewOriginal={viewBridgeOriginal} onAcknowledge={acknowledgeBridge} actionsBusy={sending || importBusy || attachmentBusy || bridgeUploading} compact={isMobile} />
  const chatTitle = sharedMode ? t('模拟面试') : importUnavailable ? t('本地 Codex 历史') : activeHistoryID ? (importHistory?.id === activeHistoryID ? importHistory.title : imports.find(item => item.id === activeHistoryID)?.title) || t('本地 Codex 历史') : (conversation?.id === selected ? conversation.title : undefined) || (selected ? overview?.conversations.find(item => item.id === selected)?.title : undefined) || t(originImportID ? '继续本地对话' : '新建对话')

  return <section className="ai-page container workspace-page" data-focus={layout.focusMode ? 'true' : undefined} data-reading={readingMode ? 'true' : undefined} aria-labelledby="ai-title">
    <header className="ai-heading workspace-heading">
      <div className="ai-heading-title"><p className="eyebrow">YOUR WORKSPACE</p><h1 id="ai-title">{t('AI 助手')}<span className="accent-dot">.</span></h1></div>
    </header>
    <dialog ref={forkSourceDialog} className="ai-memory ai-fork-source" aria-label={t('查看固定原文')}>
      <button type="button" className="icon-button" aria-label={t('关闭')} onClick={closeForkSource}><UiIcon name="close" size={18} /></button>
      <h2>{forkSource?.title || t('查看固定原文')}</h2>
      {forkSourceBusy && <p>{t('正在读取对话…')}</p>}
      {forkSourceError && <p className="form-error" role="alert">{forkSourceError}</p>}
      {forkSource?.next_before ? <button type="button" disabled={forkSourceBusy} onClick={() => { void readForkSource(forkSource.next_before) }}>{t('加载更早消息')}</button> : null}
      {forkSource?.messages?.map(message => <article key={message.id}><small>{t(message.role === 'user' ? '你' : 'AI 助手')}</small><p>{message.content}</p></article>)}
    </dialog>
      {loading ? <StatePanel kind="loading" title={t('正在读取对话…')} /> : loadError ? <StatePanel kind="error" message={loadError} onRetry={() => { void load() }} /> : overview && <>
        <div className="ai-layout">
          <aside className="ai-sidebar">{renderHistory()}</aside>
          {sharedAvailable && projectLinkID ? <AIProjectLinkChat key={`${admin?.token || ''}:${projectLinkID}`} linkId={projectLinkID} adminToken={admin?.token || ''} initialLink={activeProjectLink} readingMode={readingMode} onToggleReading={toggleReading} onContinueCloud={continueInCloud} modelOptions={modelOptions} cloudBusy={modelBusy} cloudError={error} onToggleHistory={isMobile ? () => historyDialog.current?.showModal() : undefined} onToggleFocus={toggleFocus} onDeleted={id => { setProjectLinks(current => current.filter(item => item.link_id !== id)); if (projectLinkID === id) setProjectLinkID('') }} onLink={link => setProjectLinks(current => current.map(item => item.link_id === link.link_id ? link : item))} /> : <div className="ai-chat">
            <div className={`ai-chat-toolbar ai-chat-toolbar-web${isCompactMobile ? ' ai-chat-toolbar-compact' : ''}`}>
              {isMobile && <button type="button" className="icon-button ai-mobile-history-trigger" aria-label={t('历史对话')} data-tooltip={t('历史对话')} aria-haspopup="dialog" onClick={() => historyDialog.current?.showModal()}><UiIcon name="clock" size={18} /></button>}
              <h2 className="sr-only">{chatTitle}</h2><AIWorkspaceNavigation title={chatTitle} />
              {!originalMode && <span className="ai-quota">{t('今日 {used} / {limit}', { used: overview.used, limit: overview.daily_limit })}</span>}
              <div ref={navigationSlot} className="ai-chat-navigation-slot" />
              {!isCompactMobile && <AIAnswerStyleToggle />}
              {isMobile && bridgePanel}
              <button type="button" className="ai-tool-button ai-reading-toggle" aria-label={t(readingMode ? '继续提问' : '专注阅读')} data-tooltip={t(readingMode ? '继续提问' : '专注阅读')} aria-pressed={readingMode} aria-controls="ai-composer" onClick={toggleReading}><UiIcon name="book" size={16} /></button>
              <button type="button" className="icon-button ai-focus-toggle" aria-label={t(layout.focusMode ? '退出专注' : '进入专注')} data-tooltip={t(layout.focusMode ? '退出专注' : '进入专注')} onClick={toggleFocus}><svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.5"><path d="M4 8V4h4m8 0h4v4M4 16v4h4m8 0h4v-4" /></svg></button>
              <details className="ai-workspace-tools"><summary aria-label={t('会话控制')} data-tooltip={t('会话控制')}>⋯</summary><div className="ai-workspace-tools-menu">
                {isMobile && <button type="button" className="ai-tool-button" onClick={event => { event.currentTarget.closest('details')?.removeAttribute('open'); toggleFocus() }}>{t(layout.focusMode ? '退出专注' : '进入专注')}</button>}
                {isCompactMobile && <AIAnswerStyleToggle inMenu />}
                <button type="button" className="ai-tool-button" onClick={event => { event.currentTarget.closest('details')?.removeAttribute('open'); toggleReading() }}>{t(readingMode ? '继续提问' : '专注阅读')}</button>
                {!isMobile && bridgePanel}
                {selected && !originalMode && !importUnavailable && <button type="button" className="ai-tool-button" aria-label={t('删除对话')} disabled={waiting || sending} onClick={() => { void remove() }}><UiIcon name="trash" size={16} />{t('删除对话')}</button>}
              </div></details>
            </div>
            {(cloudStudyID || conversation?.study_id) && cloudOriginLinkID && <AIStudyStatus originLinkId={cloudOriginLinkID} studyId={cloudStudyID || conversation?.study_id || ''} adminToken={admin?.token || ''} modelLabel={modelLabel} refreshKey={conversation?.update_at + ':' + visibleMessages?.map(item => item.status).join(',')} unsent={Boolean(input.trim() || attachments.length || request.current)} />}
            <div className="ai-message-area"><div ref={chatProgress} className="ai-chat-progress" hidden aria-hidden="true" />{isSwitchingChat && !!visibleMessages?.length && !error && !importError && !forkError && <div className="ai-switch-bar" role="status">{t('正在切换对话…')}</div>}<div ref={messagesPane} className="ai-messages" tabIndex={0} aria-label={t('聊天记录')} onScroll={scrollMessages} onWheel={markUserScroll} onTouchMove={markUserScroll} onKeyDown={markScrollKey} onPointerDown={markScrollbarScroll} onPointerMove={markScrollbarScroll} aria-live="polite" aria-relevant="additions text"><div ref={messageContent} className="ai-message-content" data-switching={isSwitchingChat && !error && !importError && !forkError ? 'true' : undefined}>
              {!selected && !sharedMode && !importUnavailable && !activeHistoryID && !conversation?.messages?.length && <AIEmptyState privateKnowledge={privateKnowledge} onPickPrompt={question => { setInput(question); document.getElementById('ai-question')?.focus({ preventScroll: true }) }} />}
              {isSwitchingWeb && !visibleMessages?.length && !error && <p className="ai-waiting" role="status">{t('正在读取对话…')}</p>}
              {sharedMode && <AISharedModeBanner sharedLoading={sharedLoading} sharedRecord={sharedRecord} sharedOlderLoading={sharedOlderLoading} sharedError={sharedError} hasVisibleMessages={Boolean(visibleMessages?.length)} onLoadOlder={() => { void loadSharedOlder() }} onRetry={retryShared} />}
              {localThreadID && <AILocalThreadBanner importUnavailable={importUnavailable} importUnavailableHint={importUnavailableHint} originalMode={originalMode} draftCopy={draftCopy} snapshotDraft={snapshotDraft} forkPlan={forkPlan} forkError={forkError} forkNotes={forkNotes} forkNotesDisabled={sending || Boolean(request.current)} canViewForkSource={Boolean(forkPlan || conversation?.fork_snapshot_id)} activeHistoryID={activeHistoryID} importHistory={importHistory} visibleMessageCount={visibleMessages?.length || 0} extraMessageCount={extraMessageCount} importBusy={importBusy} sending={sending} selected={selected} hasAttachments={attachments.length > 0} bridgeStatus={bridgeStatus} importError={importError} onForkNotesChange={setForkNotes} onRetryFork={retryFork} onReadForkSource={() => { void readForkSource() }} onLoadOlderImport={(id, before) => { void readImport(id, before) }} onContinueImport={continueImport} onContinueOriginal={continueOriginal} />}
              {visibleMessages?.map((message, messageIndex) => {
                const activeStream = message.role === 'assistant' && message.status === 'pending' && liveStream && liveStream.conversationId === selected ? liveStream : null
                const displayMessage = activeStream?.modelKey ? { ...message, model_key: activeStream.modelKey } : message
                let precedingUser: AIMessage | null = null
                if (message.role === 'assistant') {
                  for (let i = messageIndex - 1; i >= 0; i -= 1) {
                    const candidate = visibleMessages[i]
                    if (candidate?.role === 'user') { precedingUser = candidate; break }
                  }
                }
                const canRetryWeb = Boolean(
                  message.role === 'assistant' && message.status !== 'pending' && precedingUser &&
                  (precedingUser.content.trim() || precedingUser.attachments?.length) &&
                  !originalMode && !sharedMode && !draftCopy && !importUnavailable && !isSwitchingWeb && selected,
                )
                return <AIMessageListItem
                  key={message.role === 'user' && message.client_request_id ? `bridge-user-${message.client_request_id}` : message.id}
                  message={message}
                  activeStream={activeStream}
                  label={aiMessageLabel(displayMessage, modelOptions, t)}
                  privateKnowledge={privateKnowledge}
                  localThreadID={localThreadID}
                  canRetry={canRetryWeb}
                  retryDisabled={sending || waiting || importBusy || attachmentBusy || !modelAvailable || Boolean(request.current)}
                  onPreviewImage={setImagePreview}
                  onAttachmentLoad={attachmentLoaded}
                  onRetry={precedingUser ? () => { void retryReply(precedingUser!) } : undefined}
                  onEdit={!originalMode && !sharedMode && message.role === 'user' ? () => beginEdit(message) : undefined}
                  onWithdraw={!originalMode && !sharedMode && message.role === 'user' && visibleMessages[messageIndex + 1]?.status === 'pending' ? () => { void messageAction(message.id, 'withdraw') } : undefined}
                  onStop={!originalMode && !sharedMode && message.role === 'assistant' && message.status === 'pending' ? () => { void messageAction(message.id, 'stop') } : undefined}
                  operationDisabled={actionBusy || sending || importBusy || attachmentBusy}
                />
              })}{!importUnavailable && !!pendingDesktopJobs.length && <details className="ai-bridge-pending"><summary>{t('待电脑处理记录（{count}）', { count: pendingDesktopJobs.length })}</summary><ol>{pendingDesktopJobs.map(job => <li key={job.id}><p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(value => value.name).join(' · ')}</p>}<small>{t(({ queued: '等待电脑处理', claimed: '电脑已领取', running: '电脑正在回答', completed: '已同步原会话', failed: '任务未完成', uncertain: '执行状态待本机核对' } as const)[job.status])}</small>{job.message && <p>{job.message}</p>}</li>)}</ol></details>}<div ref={bottom} />
            </div></div><AIChatNavigator
              paneRef={messagesPane}
              contentRef={messageContent}
              mobileToolbarRef={navigationSlot}
              programmaticTopRef={lastProgrammaticTop}
              contentKey={`${selected || activeHistoryID || (sharedMode ? 'shared' : 'new')}:${isSwitchingChat ? 'sw' : 'ok'}:${visibleMessages?.map(m => `${m.id}:${m.status}:${m.content.length}`).join('|') || ''}:${liveStream?.content.length || 0}`}
              streaming={Boolean(hasPendingWebReply && liveStream?.content)}
              showLatest={showLatest}
              onJumpLatest={jumpToLatest}
              onManualScroll={() => { resetLatest(); scrollIntent.current = 'manual' }}
            /></div>
            {!importUnavailable && originalMode && (pendingDesktopJobs.length > 0 || latestDesktopProblem) && <AIBridgeLiveStatusBar bridge={bridge} pendingDesktopJobs={pendingDesktopJobs} latestDesktopProblem={latestDesktopProblem} onDetails={() => { const dialog = document.getElementById('ai-bridge-dialog'); if (dialog instanceof HTMLDialogElement) dialog.showModal() }} />}
            <form id="ai-composer" className="ai-composer" hidden={readingMode} onSubmit={event => { void send(event) }} aria-busy={sending || waiting}>
              {(composerFeedback || editingId) && <div className="ai-composer-feedback" role="status"><span>{t(editingId ? '重新编辑为新提问，原记录保留。' : composerFeedback)}</span>{editingId && <button type="button" className="ai-tool-button" disabled={sending} onClick={cancelEdit}>{t('取消编辑')}</button>}</div>}
              <div className="ai-input-box"><label className="sr-only" htmlFor="ai-question">{t('向 AI 提问')}</label>
                <input ref={attachmentFile} type="file" multiple accept={originalMode ? undefined : AI_FILE_ACCEPT} hidden aria-label={t('选择附件')} onChange={event => { void addAttachments(event.target.files) }} />
                <input ref={cameraFile} type="file" accept="image/*" capture="environment" hidden aria-label={t('拍照提问')} onChange={event => { void addAttachments(event.target.files) }} />
                {!!attachments.length && <div className="ai-attachment-drafts" aria-label={t('待发送附件')}>{attachments.map((a, index) => <div className="ai-attachment-draft" key={index}>{attachmentImage(a) ? <button type="button" className="ai-attachment-preview" aria-label={t('查看图片 {name}', { name: a.name })} onClick={() => setImagePreview(a)}><img src={attachmentImage(a)} alt={a.name} /></button> : <UiIcon name="code" size={23} />}<span data-tooltip={a.name}>{a.name}<small>{t(a.media_type === 'text/plain' ? '文字文件' : '图片')}</small></span><button type="button" aria-label={t('移除附件 {name}', { name: a.name })} disabled={sending || waiting || attachmentBusy} onClick={() => setAttachments(current => current.filter((_, i) => i !== index))}><UiIcon name="close" size={14} /></button></div>)}</div>}
                {!!bridgeAttachments.length && <div className="ai-attachment-drafts" aria-label={t('待发送附件')}>{bridgeAttachments.map(value => <AIBridgeAttachmentDraft key={value.id} value={value} disabled={sending || waiting || attachmentBusy} onRemove={() => { if (!sending && !waiting && !importBusy && !attachmentLock.current) setBridgeAttachments(current => current.filter(draft => draft.id !== value.id)) }} />)}</div>}
                <div className="ai-input-row"><span className="ai-input-prompt" aria-hidden="true">&gt;</span><textarea ref={questionField} id="ai-question" value={input} rows={1} maxLength={8000} placeholder={t(importSelected ? '接着这段对话提问…' : '输入问题…')} disabled={sending} onChange={event => setInput(event.target.value)} onPaste={handleQuestionPaste} onCompositionStart={() => { composing.current = true }} onCompositionEnd={() => { composing.current = false }} onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !composing.current && !event.nativeEvent.isComposing && event.keyCode !== 229) { event.preventDefault(); event.currentTarget.form?.requestSubmit() } }} /></div>
                <div className="ai-input-actions" data-has-toggles={hasComposerToggles ? 'true' : undefined}>
                  <AIAttachmentMenu menuRef={attachmentMenu} label={t('添加附件')} disabled={importUnavailable || sending || waiting || importBusy || attachmentBusy || attachmentLock.current} onDisabled={() => { if (!importUnavailable) setError(t(attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : '正在回答…')) }}>
                    {originalMode && !bridgeFilesEnabled ? <>
                      <small>{t(bridgeFileHint)}</small>
                      <small>{t('网页副本由网站模型回答，不会同步到 Codex 原聊天。')}</small>
                      <button type="button" disabled={sending || waiting || importBusy || attachmentBusy} onClick={() => { if (attachmentMenu.current) attachmentMenu.current.open = false; continueImport() }}><UiIcon name="comment" size={16} />{t('切换到网页副本')}</button>
                    </> : <><button type="button" onClick={() => selectFiles()}><UiIcon name="folder" size={16} />{t('照片或文件')}</button><button type="button" onClick={() => selectFiles(true)}><UiIcon name="eye" size={16} />{t('拍照提问')}</button><small>{t(originalMode ? '图片、文档与代码 · 最多 3 个，每个 5 MB' : '图片、PDF、Word、Excel、文字与代码 · 最多 3 个')}</small>{!originalMode && <small>{t('文档在本机提取原文后发送，扫描件请用截图。')}</small>}</>}
                  </AIAttachmentMenu>
                  {hasComposerToggles && <div className="ai-input-toggles">
                    {showProjectToggle && <button type="button" className="ai-composer-toggle ai-project-toggle" aria-haspopup="dialog" aria-controls="ai-resources-dialog" data-tooltip={t('查看资料不会改变当前会话、草稿或阅读位置。')} onClick={() => setResourcesOpen(true)}><UiIcon name="folder" size={14} /><span>{t('项目资料')}</span></button>}
                  </div>}
                  <div className="ai-input-submit">
                    {composerStatusText || !modelPicker ? <span className="ai-input-status">{composerStatusText || composerFallbackLabel}</span> : modelPicker}
                    <AIActionHint label={t(bridgeUploading ? '正在上传附件…' : sending || waiting ? '正在回答…' : '发送')}><button type="submit" className="ai-send" aria-label={t(bridgeUploading ? '正在上传附件…' : sending || waiting ? '正在回答…' : '发送')} disabled={(actionBusy && actionTarget === selected) || (snapshotDraft && !forkPlan) || importUnavailable || sending || waiting || importBusy || attachmentBusy || (!originalMode && !modelAvailable) || (Boolean(activeHistoryID) && importHistory?.id !== activeHistoryID) || (originalMode && !bridgeReady) || (!input.trim() && !attachments.length && !bridgeAttachments.length) || modelBusy}><UiIcon name="up" size={19} /></button></AIActionHint>
                  </div>
                </div>
              </div>
              <p className="ai-composer-hint ai-composer-shortcut">{t('回车发送，Shift + 回车换行。')}</p>
              {(() => {
                const activeNames = pasteNoticeNames.filter(name => originalMode ? bridgeAttachments.some(draft => draft.file.name === name) : attachments.some(item => item.name === name))
                return activeNames.length > 0 && !error ? <p className="ai-composer-hint" role="status">{t('粘贴内容超过 4000 字，已自动封装为附件 {name}。', { name: activeNames.join(', ') })}</p> : null
              })()}
              {!!attachments.length && <p className="ai-composer-hint">{t('附件随对话保存，并发送给模型服务。')}</p>}
              {localThreadID && <p className="ai-composer-hint">{t(originalMode ? bridgeFilesWaiting ? '原文件随消息发送到电脑；电脑离线时会排队等待。' : '电脑在线可操作项目；离线 API 只回答，不会修改电脑文件。' : '网页副本由网站模型回答，不会同步到 Codex 原聊天。')}</p>}
              {modelBusy && <p className="ai-composer-hint" role="status">{t('正在保存模型选择…')}</p>}
              {error && <p className="form-error" role="alert">{error}</p>}
            </form>
          </div>}
        </div>
        <dialog ref={historyDialog} className="ai-history-dialog" aria-label={t('历史对话')}><button type="button" className="icon-button ai-dialog-close" aria-label={t('关闭历史对话')} onClick={() => historyDialog.current?.close()}><UiIcon name="close" size={18} /></button>{renderHistory()}</dialog>
        <AIImagePreviewDialog value={imagePreview} onClose={() => setImagePreview(null)} />
        {overview?.private_knowledge_enabled && resourcesOpen && <AIProjectResourcesDialog open={resourcesOpen} overview={overview} mode={contextMode} messages={visibleMessages || []} conversationId={selected} originLinkId={cloudOriginLinkID || conversation?.origin_link_id || ''} studyId={cloudStudyID || conversation?.study_id || ''} adminToken={admin?.token || ''} disabled={sending || waiting || importBusy || originalMode || Boolean(projectLinkID)} onModeChange={changeContext} onRefresh={refreshOverview} onClose={() => setResourcesOpen(false)} />}
      </>}
  </section>
}
