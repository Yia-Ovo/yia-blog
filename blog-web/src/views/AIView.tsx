import '../i18n/ai'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { ClipboardEvent, FormEvent } from 'react'
import { aiApi } from '../api/ai'
import { aiProjectLinkApi } from '../api/aiProjectLink'
import type { ProjectLink } from '../api/aiProjectLink'
import type { AIForkPlan } from '../api/ai'
import type { AIAttachment, AIBridge, AIContextMode, AIConversation, AIImportedThread, AIMessage, AIModelKey, AIOverview, AISharedView } from '../api/ai'
import { ApiError, errorMessage } from '../api/http'
import UiIcon from '../components/UiIcon'
import AIModelPicker from '../components/AIModelPicker'
import AIProjectLinkChat, { projectLinkEngineLabel, projectLinkStateLabel } from '../components/AIProjectLinkPanel'
import AIAttachmentMenu from '../components/AIAttachmentMenu'
import AIHistoryList from '../components/AIHistoryList'
import StatePanel from '../components/StatePanel'
import AIBridgePanel from './AIBridgePanel'
import AIBridgeAttachmentDraft from '../components/AIBridgeAttachmentDraft'
import AIBridgeMessageAttachments from '../components/AIBridgeMessageAttachments'
import { useSessions } from '../hooks/useSessions'
import { useI18n } from '../i18n'
import useAIViewport from '../hooks/useAIViewport'
import useAIConversationStream from '../hooks/useAIConversationStream'
import { isKnownFailure } from '../lib/aiFailures'
import { renderAIAnswer } from '../lib/aiAnswer'
import { AI_FILE_ACCEPT, AI_PASTE_FILE_THRESHOLD, attachmentImage, createPastedTextFile, prepareAttachment, preparePastedTextAttachments } from '../lib/aiAttachments'
import { prepareBridgeAttachment, verifyBridgeAttachment, type AIBridgeAttachmentDraft as BridgeFileDraft } from '../lib/aiBridgeAttachments'
import { mergeOriginalBridgeMessages } from '../lib/aiBridgeMessages'
import { mergeSharedPages, sharedMessages } from '../lib/aiSharedMessages'
import { aiModelName, aiReplyModelName } from '../lib/aiModels'
import './ai.css'

const SHARED_RECORD_ID = 'shared-go-interview'

function renderAnswer(source: string) {
  return renderAIAnswer(source)
}

export default function AIView() {
  const { admin } = useSessions()
  return admin ? <AIWorkspace key={admin.token} /> : null
}

function AIWorkspace() {
  useAIViewport()
  const { t } = useI18n()
  const { admin } = useSessions()
  const [overview, setOverview] = useState<AIOverview | null>(null)
  const [conversation, setConversation] = useState<AIConversation | null>(null)
  const [selected, setSelected] = useState('')
  const [input, setInput] = useState('')
  const [attachments, setAttachments] = useState<AIAttachment[]>([])
  const [bridgeAttachments, setBridgeAttachments] = useState<BridgeFileDraft[]>([])
  const [pasteNoticeNames, setPasteNoticeNames] = useState<string[]>([])
  const [bridgeUploading, setBridgeUploading] = useState(false)
  const [attachmentBusy, setAttachmentBusy] = useState(false)
  const attachmentLock = useRef(false)
  const attachmentFile = useRef<HTMLInputElement>(null)
  const cameraFile = useRef<HTMLInputElement>(null)
  const attachmentMenu = useRef<HTMLDetailsElement>(null)
  const imageDialog = useRef<HTMLDialogElement>(null)
  const [imagePreview, setImagePreview] = useState<AIAttachment | null>(null)
  const [contextMode, setContextMode] = useState<AIContextMode>('general')
  const [modelKey, setModelKey] = useState<AIModelKey>('default')
  const modelChoice = useRef<{ revision: number; pending: AIModelKey | null }>({ revision: 0, pending: null })
  const [sharedMode, setSharedMode] = useState(false)
  const [sharedRecord, setSharedRecord] = useState<AISharedView | null>(null)
  const sharedRecordRef = useRef<AISharedView | null>(null)
  const [sharedLoading, setSharedLoading] = useState(false)
  const [sharedError, setSharedError] = useState('')
  const [sharedRetry, setSharedRetry] = useState(0)
  const [sharedOlderLoading, setSharedOlderLoading] = useState(false)
  const sharedOlderRequest = useRef<AbortController | null>(null)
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
  const [projectLinkID, setProjectLinkID] = useState('')
  const projectLinksRevision = useRef(0)
  const [unavailableImportID, setUnavailableImportID] = useState('')
  const [importSelected, setImportSelected] = useState('')
  const [importHistory, setImportHistory] = useState<AIImportedThread | null>(null)
  const [originImportID, setOriginImportID] = useState('')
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
  const [localContinuation, setLocalContinuation] = useState(false)
  const bridgeRequest = useRef<{ id: string; thread: string; content: string; attachmentIds: string[] } | null>(null)
  const acceptedBridgeRequests = useRef(new Set<string>())
  const [showLatest, setShowLatest] = useState(false)
  const [readingMode, setReadingMode] = useState(false)
  const followLatest = useRef(true)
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
  const messageContent = useRef<HTMLDivElement>(null)
  const chatProgress = useRef<HTMLDivElement>(null)
  const composing = useRef(false)
  const request = useRef<{ id: string; conversation: string; content: string; contextMode: AIContextMode; modelKey: AIModelKey; importID: string; sharedRecordID: string; attachments: AIAttachment[]; forkID?: string; forkNotes?: string } | null>(null)
  const localThreadID = importSelected || originImportID
  const importUnavailable = Boolean(localThreadID && (unavailableImportID === localThreadID || (importsLoaded && !imports.some(item => item.id === localThreadID))))
  const importUnavailableHint = '这段聊天已归档或尚未完成同步。草稿已保留，请选择其他聊天或新建对话。'
  const originalMode = localContinuation && Boolean(localThreadID)
  const draftCopy = !originalMode && !selected && Boolean(originImportID)
  const snapshotDraft = draftCopy && overview?.fork_snapshots === true
  const activeHistoryID = originalMode ? localThreadID : importSelected || (draftCopy ? originImportID : '')
  function clearModelChoice() { modelChoice.current = { revision: modelChoice.current.revision + 1, pending: null } }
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
  }, [snapshotDraft, originImportID, modelKey, forkRetry])
  useEffect(() => {
    forkSourceDialog.current?.close(); forkSourceRequest.current?.abort(); setForkSource(null)
    return () => forkSourceRequest.current?.abort()
  }, [localThreadID, selected, originalMode])
  useEffect(() => {
    imageDialog.current?.close()
    setImagePreview(null)
  }, [activeHistoryID, selected, sharedMode, originalMode])
  const bridgeReady = Boolean(bridge?.device_id && bridge.thread_ids.includes(localThreadID))
  const sharedAvailable = overview?.private_knowledge_enabled === true && admin?.profile.role === 0
  const bridgeFilesEnabled = admin?.profile.role === 0 && overview?.private_knowledge_enabled === true && bridge?.files_enabled === true
  const bridgeFileHint = admin?.profile.role !== 0 ? '只有超管可以发送文件到电脑。' : bridge?.files_enabled === false ? '电脑同步需要更新后才能发送文件。' : '电脑接续暂时只支持文字，请使用网页聊天发送附件。'
  const bridgeFilesWaiting = bridgeAttachments.length > 0 || Boolean(bridge?.jobs.some(job => job.thread_id === localThreadID && job.attachments?.length && ['queued', 'claimed', 'running'].includes(job.status)))
  const bridgeStatus = bridgeReadFailed ? '暂时无法读取电脑连接，请稍后重试。' : !bridge?.device_id ? '请先连接电脑，消息才能发送到 Codex 原聊天。' : !bridgeReady ? '这段原聊天尚未由电脑同步，请等待同步完成。' : bridge.online ? '消息将交给电脑里的 Codex，可按需求修改项目。' : bridgeFilesWaiting ? '电脑离线，带附件的消息将排队等待电脑处理。' : '电脑离线，将由服务器回复，使用最近同步的项目资料。'
  const waiting = originalMode ? Boolean(bridge?.jobs.some(job => job.thread_id === localThreadID && job.executor === 'api' && ['queued', 'claimed', 'running'].includes(job.status))) : (conversation?.messages?.some(message => message.status === 'pending') || false)
  const desktopJobs = originalMode ? bridge?.jobs.filter(job => job.thread_id === localThreadID && !('executor' in job && job.executor === 'api')) || [] : []
  const pendingDesktopJobs = desktopJobs.filter(job => ['queued', 'claimed', 'running'].includes(job.status)).reverse()
  const latestDesktopProblem = [...desktopJobs].reverse().find(job => (job.status === 'failed' || job.status === 'uncertain') && !job.reviewed_at) || null

  useEffect(() => {
    if (!importUnavailable) return
    // 保留失效目标和请求编号，不能把旧草稿自动发送到另一段聊天。
    setUnavailableImportID(localThreadID)
    importRequest.current?.abort(); activeRequest.current?.abort()
    setImportHistory(null); setConversation(null); setImportBusy(false); setShowLatest(false); setError('')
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
    return () => { alive.current = false; abort.abort(); activeRequest.current?.abort(); importRequest.current?.abort(); sharedOlderRequest.current?.abort(); bridgeReadRequest.current?.abort(); for (const request of bridgeReviewRequests.current.values()) request.abort(); cancelAnimationFrame(bridgeFocusFrame.current) }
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
    if (!overview?.private_knowledge_enabled) { setImports([]); setImportsLoaded(false); setImportDirectoryError(''); setImportSelected(''); setImportHistory(null); return }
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
          if (!current || current.id !== value.id) return value
          const first = current.messages?.findIndex(m => m.id === value.messages?.[0]?.id) ?? -1
          return first >= 0 ? { ...value, next_before: current.next_before, messages: [...(current.messages || []).slice(0, first), ...(value.messages || [])] } : value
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
    if (before) olderLoading.current = true
    if (!before) { clearModelChoice(); setSharedMode(false); setProjectLinkID(''); if (!resumeUnavailable) { setAttachments([]); setBridgeAttachments([]); setPasteNoticeNames([]); bridgeRequest.current = null }; setUnavailableImportID(''); setLocalContinuation(true); setOriginImportID(''); setError('') }
    importRequest.current?.abort()
    const abort = new AbortController(); importRequest.current = abort
    setImportBusy(true); setImportError('')
    if (!before) { followLatest.current = true; setSelected(''); setConversation(null); setImportSelected(id); setImportHistory(null); setContextMode('project'); request.current = null; historyDialog.current?.close() }
    try {
      const value = await aiApi.imported(id, before, abort.signal)
      if (!alive.current || abort.signal.aborted) return
      if (before && messagesPane.current) olderScroll.current = { height: messagesPane.current.scrollHeight, top: messagesPane.current.scrollTop }
      setImportHistory(current => before && current?.id === id ? { ...value, messages: [...(value.messages || []), ...(current.messages || [])] } : value)
    } catch (cause) { if (alive.current && !abort.signal.aborted) setImportError(errorMessage(cause)) }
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
        setConversation(value)
        if (modelRevision === modelChoice.current.revision && modelChoice.current.pending === null && !request.current) setModelKey(value.model_key || 'default')
        setError('')
        if (value.messages?.some(message => message.status === 'pending')) timer = setTimeout(() => { void poll() }, 2000)
        else {
          await refreshOverview(abort.signal)
        }
      } catch (cause) { if (!abort.signal.aborted) { setError(errorMessage(cause)); timer = setTimeout(() => { void poll() }, 5000) } }
    }
    void poll()
    return () => { abort.abort(); if (timer) clearTimeout(timer) }
  }, [selected, sending, originalMode, importUnavailable, refreshOverview])

  useEffect(() => {
    if (!sharedAvailable || !sharedMode) {
      setSharedLoading(false); setSharedOlderLoading(false)
      if (!sharedAvailable) { setSharedMode(false); sharedRecordRef.current = null; setSharedRecord(null) }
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
  }, [sharedAvailable, sharedMode, sharedRetry])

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

  const visibleMessages = useMemo(() => {
    if (importUnavailable) return undefined
    if (sharedMode) return sharedMessages(sharedRecord, conversation?.messages)
    if (snapshotDraft) return forkPlan?.messages
    const history = activeHistoryID ? importHistory?.id === activeHistoryID ? importHistory.messages : undefined : conversation?.messages
    if (draftCopy) return history?.slice(-20).map(message => ({ ...message, content: Array.from(message.content).slice(0, 4000).join('') }))
    if (!originalMode) return history
    return mergeOriginalBridgeMessages(history, bridge?.jobs.filter(job => job.thread_id === localThreadID) || [], acceptedBridgeRequests.current)
  }, [activeHistoryID, importHistory, conversation?.messages, originalMode, draftCopy, snapshotDraft, forkPlan, bridge?.jobs, localThreadID, importUnavailable, sharedMode, sharedRecord])
  const extraMessageCount = originalMode ? Math.max(0, (visibleMessages?.length || 0) - (importHistory?.messages?.length || 0)) : 0

  function attachmentLoaded() {
    if (followLatest.current && messagesPane.current) messagesPane.current.scrollTop = messagesPane.current.scrollHeight
    updateScroll()
  }

  function updateScroll() {
    const pane = messagesPane.current
    if (!pane) return
    const maximum = Math.max(0, pane.scrollHeight - pane.clientHeight)
    if (chatProgress.current) {
      chatProgress.current.hidden = maximum === 0
      chatProgress.current.style.transform = `scaleX(${maximum ? Math.max(0, Math.min(1, pane.scrollTop / maximum)) : 0})`
    }
    const away = !!pane.querySelector('.ai-message') && pane.scrollHeight - pane.clientHeight - pane.scrollTop > 100
    followLatest.current = !away; setShowLatest(away)
  }

  function jumpToLatest() {
    followLatest.current = true
    const pane = messagesPane.current
    if (!pane) return
    if (pane.scrollTo) pane.scrollTo({ top: pane.scrollHeight, behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
    else pane.scrollTop = pane.scrollHeight
  }

  function scrollMessages() {
    updateScroll()
    const pane = messagesPane.current
    if (pane && sharedMode && !followLatest.current && pane.scrollTop <= 24 && pane.scrollHeight > pane.clientHeight + 100 && sharedRecord?.next_before && !sharedOlderLoading) { void loadSharedOlder(); return }
    if (!pane || followLatest.current || pane.scrollTop > 24 || pane.scrollHeight <= pane.clientHeight + 100 || !activeHistoryID || importHistory?.id !== activeHistoryID || !importHistory.next_before || olderLoading.current) return
    void readImport(activeHistoryID, importHistory.next_before)
  }

  function toggleReading() {
    const pane = messagesPane.current
    if (pane && !followLatest.current) olderScroll.current = { height: pane.scrollHeight, top: pane.scrollTop }
    resumeQuestion.current = readingMode
    setReadingMode(current => !current)
  }

  const hasPendingWebReply = !originalMode && !importUnavailable && Boolean(selected && conversation?.id === selected && conversation.messages?.some(message => message.role === 'assistant' && message.status === 'pending'))
  const liveStream = useAIConversationStream({
    enabled: hasPendingWebReply,
    conversationId: selected,
    onFinalConversation: setConversation,
    onFinishedOverview: refreshOverview,
  })

  useLayoutEffect(() => {
    const pane = messagesPane.current
    if (!pane) return
    if (olderScroll.current) {
      pane.scrollTop = olderScroll.current.top + pane.scrollHeight - olderScroll.current.height
      olderScroll.current = null
    } else if (!visibleMessages?.length) pane.scrollTop = 0
    else if (followLatest.current) pane.scrollTop = pane.scrollHeight
    updateScroll()
  }, [visibleMessages, waiting, liveStream?.content.length, liveStream?.status, originalMode ? bridge?.jobs : null, readingMode])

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
    const observer = new ResizeObserver(updateScroll)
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
    const resumeUnavailableCopy = importUnavailable && id === selected && item?.origin_import_id === localThreadID && request.current?.conversation === id && request.current.importID === localThreadID
    // 恢复同一网页副本时保留丢失回执的请求与附件，其他目标仍使用新请求。
    if (!resumeUnavailableCopy) { setAttachments([]); setPasteNoticeNames([]); request.current = null }
    setUnavailableImportID(''); setBridgeAttachments([]); followLatest.current = true
    const mode = item?.context_mode || 'general'
    clearModelChoice()
    if (item) setModelKey(resumeUnavailableCopy ? request.current!.modelKey : item.model_key || 'default')
    setImportSelected(''); setImportHistory(null); setOriginImportID(item?.origin_import_id || '')
    setLocalContinuation(false); setContextMode(mode); setSelected(id); setConversation(null); setProjectLinkID('')
    setSharedMode(item?.shared_record_id === SHARED_RECORD_ID && !item.origin_import_id)
    setError(''); setImportError(''); historyDialog.current?.close(); bridgeRequest.current = null
  }

  function openProjectLink(id: string) {
    if (!sharedAvailable || sending || importBusy || attachmentLock.current) return
    importRequest.current?.abort()
    setUnavailableImportID(''); setImportSelected(''); setImportHistory(null); setOriginImportID(''); setLocalContinuation(false)
    setSelected(''); setConversation(null); setSharedMode(false); setProjectLinkID(id)
    setError(''); setImportError(''); historyDialog.current?.close()
  }

  function continueInCloud() {
    if (sending || importBusy || attachmentLock.current) return
    setProjectLinkID(''); setSharedMode(false); setSelected(''); setConversation(null)
    setImportSelected(''); setImportHistory(null); setOriginImportID(''); setLocalContinuation(false)
    setContextMode('project'); setError(''); setImportError(''); request.current = null
    requestAnimationFrame(() => document.getElementById('ai-question')?.focus({ preventScroll: true }))
  }

  function changeModel(key: AIModelKey) {
    if (importUnavailable || sending || waiting || importBusy || attachmentLock.current || (!originalMode && key === modelKey)) return
    if (request.current) { setError(t('上次发送结果尚未确认，请先重试或核对后再切换模型。')); return }
    if (originalMode) {
      if (bridgeRequest.current) { setError(t('上次发送结果尚未确认，请先重试或核对后再切换模型。')); return }
      if (bridgeAttachments.length) { setError(t('发送或移除附件后再切换聊天模式。')); return }
      if (importHistory?.id !== localThreadID) return
      // 切换到新网页聊天；首次发送由服务器继承最近记录，不执行原聊天任务。
      setOriginImportID(localThreadID); setImportSelected(''); setSelected(''); setLocalContinuation(false)
      setConversation(null); setContextMode('project'); setImportError('')
      followLatest.current = false
    }
    // 只选择后续消息模型；迟到详情不能覆盖尚未发送的选择。
    modelChoice.current = { revision: modelChoice.current.revision + 1, pending: key }
    setModelKey(key); setError('')
  }

  function continueImport() {
    if (importUnavailable || !localThreadID || importBusy || sending || attachmentLock.current) return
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
    setError(''); setImportError(''); followLatest.current = true; document.getElementById('ai-question')?.focus({ preventScroll: true })
  }

  function changeContext(mode: AIContextMode) {
    if (importUnavailable || sending || waiting || importBusy || attachmentLock.current) return
    clearModelChoice()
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
    const content = input.trim()
    if (importUnavailable || (!content && !attachments.length && !bridgeAttachments.length) || sending || waiting || importBusy || attachmentLock.current || (!originalMode && !modelAvailable) || (activeHistoryID && importHistory?.id !== activeHistoryID)) return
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
        setInput(''); setBridgeAttachments([]); setPasteNoticeNames([]); bridgeRequest.current = null; followLatest.current = true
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
    const id = selected || forkPlan?.id || (request.current?.content === content ? request.current.conversation : crypto.randomUUID())
    if (!request.current || request.current.content !== content || request.current.conversation !== id || request.current.contextMode !== mode || request.current.modelKey !== modelKey || request.current.importID !== importID || request.current.sharedRecordID !== sharedRecordID || request.current.attachments !== attachments || request.current.forkID !== snapshotID || request.current.forkNotes !== notes) request.current = { id: crypto.randomUUID(), conversation: id, content, contextMode: mode, modelKey, importID, sharedRecordID, attachments, forkID: snapshotID, forkNotes: notes }
    const abort = new AbortController(); activeRequest.current = abort
    try {
      const value = await aiApi.send(id, request.current.id, content, abort.signal, mode, importID || undefined, attachments.length ? attachments : undefined, modelKey, sharedRecordID || undefined, snapshotID ? { fork_snapshot_id: snapshotID, fork_notes: notes } : undefined)
      if (!alive.current || abort.signal.aborted) return
      clearModelChoice()
      followLatest.current = true; setInput(''); setAttachments([]); setPasteNoticeNames([]); setImportSelected(''); setImportHistory(null); setOriginImportID(importID); setContextMode(mode); setConversation(value); setSelected(id); request.current = null
      // 发送回执已确认，目录刷新失败不能变成发送失败或重复请求。
      await refreshOverview(abort.signal)
    } catch (cause) { if (alive.current && !abort.signal.aborted) setError(errorMessage(cause)) }
    finally { if (alive.current) setSending(false) }
  }

  async function addAttachments(files: FileList | null) {
    if (importUnavailable) return
    if (originalMode && !bridgeFilesEnabled) { setError(t(bridgeFileHint)); return }
    if (!files?.length || sending || waiting || importBusy || attachmentLock.current) return
    if (originalMode) {
      if (bridgeAttachments.length + files.length > 3) { setError(t('每次最多添加 3 个附件。')); return }
      const prepared: BridgeFileDraft[] = [], failures: string[] = []
      for (const file of Array.from(files)) {
        try { prepared.push(prepareBridgeAttachment(file)) }
        catch (cause) { failures.push(t('文件“{name}”未添加：{reason}', { name: file.name, reason: t(errorMessage(cause)) })) }
      }
      if (prepared.length) setBridgeAttachments(current => current.length + prepared.length <= 3 ? [...current, ...prepared] : current)
      setError(failures.join('\n'))
      return
    }
    if (attachments.length + files.length > 3) { setError(t('每次最多添加 3 个附件。')); return }
    attachmentLock.current = true; setAttachmentBusy(true); setError('')
    try {
      const prepared: AIAttachment[] = []
      for (const file of Array.from(files)) prepared.push(await prepareAttachment(file))
      if (!alive.current) return
      const next = [...attachments, ...prepared]
      if (next.filter(a => a.media_type === 'text/plain').reduce((total, a) => total + [...a.data].length, 0) > 12000) throw new Error('本次文字附件合计最多 12000 字。')
      setAttachments(next)
    } catch (cause) { if (alive.current) setError(t(errorMessage(cause))) }
    finally { attachmentLock.current = false; if (alive.current) setAttachmentBusy(false) }
  }

  function handleQuestionPaste(event: ClipboardEvent<HTMLTextAreaElement>) {
    const pasted = event.clipboardData?.getData('text/plain') || ''
    if (!pasted) return
    const normalized = pasted.replace(/\r\n?/g, '\n')
    if ([...normalized].length <= AI_PASTE_FILE_THRESHOLD || !normalized.trim()) return
    event.preventDefault()
    if (importUnavailable) return
    if (sending || waiting || importBusy || attachmentBusy || attachmentLock.current) {
      setPasteNoticeNames([])
      setError(t(attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : '正在回答…'))
      return
    }
    if (originalMode) {
      if (!bridgeFilesEnabled) { setPasteNoticeNames([]); setError(t(bridgeFileHint)); return }
      if (bridgeAttachments.length >= 3) { setPasteNoticeNames([]); setError(t('每次最多添加 3 个附件。')); return }
      try {
        const file = createPastedTextFile(normalized, bridgeAttachments.map(value => value.file.name))
        const draft = prepareBridgeAttachment(file)
        setBridgeAttachments(current => current.length < 3 ? [...current, draft] : current)
        setError('')
        setPasteNoticeNames([file.name])
      } catch (cause) {
        setPasteNoticeNames([])
        setError(t(errorMessage(cause)))
      }
      return
    }
    try {
      const created = preparePastedTextAttachments(normalized, attachments)
      setAttachments(current => current.length + created.length <= 3 ? [...current, ...created] : current)
      setError('')
      setPasteNoticeNames(created.map(item => item.name))
    } catch (cause) {
      setPasteNoticeNames([])
      setError(t(errorMessage(cause)))
    }
  }

  function selectFiles(camera = false) {
    if (attachmentMenu.current) attachmentMenu.current.open = false
    if (importUnavailable) return
    if (sending || waiting || importBusy || attachmentBusy || attachmentLock.current) { setError(t(attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : '正在回答…')); return }
    if (originalMode && !bridgeFilesEnabled) { setError(t(bridgeFileHint)); return }
    const picker = camera ? cameraFile.current : attachmentFile.current
    if (picker) { picker.value = ''; picker.click() }
  }

  async function remove() {
    if (!selected || waiting || sending) return
    if (!window.confirm(t('删除此对话？'))) return
    try { await aiApi.remove(selected); if (alive.current) { choose(''); setOverview(await aiApi.overview()) } }
    catch (cause) { if (alive.current) setError(errorMessage(cause)) }
  }

  const privateKnowledge = overview?.private_knowledge_enabled === true && contextMode === 'project'
  async function readForkSource(before = 0) {
    const id = forkPlan?.id || conversation?.fork_snapshot_id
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
  const modelOptions = overview?.models || [{ id: 'default' as const, name: overview?.model || 'yia-blog', model: overview?.model || '' }]
  const activeModel = modelOptions.find(option => option.id === modelKey)
  const modelAvailable = Boolean(activeModel)
  const modelLabel = activeModel ? aiModelName(activeModel) : t('当前模型未启用')
  const modelPicker = (originalMode || modelOptions.length > 1 || !modelAvailable) && <AIModelPicker value={originalMode ? 'codex' : modelKey} options={modelOptions} label={t('选择模型')} title={t(originalMode ? '选择模型，继承记录并新建聊天。' : '切换模型用于后续消息，保留当前对话和资料。')} unavailableLabel={originalMode ? 'Codex' : t('当前模型未启用')} disabled={importUnavailable || sending || waiting || importBusy || attachmentBusy} onChange={changeModel} />
  const showProjectToggle = Boolean(overview?.private_knowledge_enabled && !originalMode)
  const hasComposerToggles = showProjectToggle
  const composerStatusText = bridgeUploading ? t('正在上传附件…') : attachmentBusy ? t('正在处理附件…') : ''
  const composerFallbackLabel = originalMode ? t('Codex 原聊天') : localThreadID ? t('网页副本 · 项目资料') : modelLabel
  function messageLabel(message: AIMessage) {
    if (message.shared_source) return `${message.role === 'user' ? t('你') + ' · ' : ''}${({ codex: 'Codex', claude: 'CC', web: t('网页') })[message.shared_source]}`
    if (message.role === 'user') return t('你')
    const source = aiReplyModelName(message.model_key, modelOptions)
    return source ? `${source} · ${t('服务器回复')}` : t(message.id.startsWith('api-answer-') ? '服务器回复' : 'AI 助手')
  }
  const availableConversations = overview?.conversations.filter(item => !item.origin_import_id || importsLoaded && imports.some(value => value.id === item.origin_import_id)) || []
  const prompts = privateKnowledge ? [
    { icon: 'book', title: '练习面试', question: '按照资料里的学习进度，继续问我一道面试题。' },
    { icon: 'code', title: '理解项目', question: '结合我的项目，解释 JWT 为什么需要 token_version。' },
    { icon: 'activity', title: '排查问题', question: '帮我分析博客首次访问慢的原因，给出修改方案。' },
  ] as const : [
    { icon: 'book', title: '练习面试', question: '请问我一道 Go 后端面试题，等我回答后再点评。' },
    { icon: 'code', title: '理解代码', question: '解释 JWT 与 token_version 的用途，给出一个简单例子。' },
    { icon: 'activity', title: '排查问题', question: '我会提供遇到的问题，请帮我分析原因和排查步骤。' },
  ] as const
  const activeProjectLink = sharedAvailable && projectLinkID ? projectLinks.find(item => item.link_id === projectLinkID) || null : null
  const historyEntries = [
    ...availableConversations.map(item => ({ id: item.id, title: item.title, updatedAt: item.update_at, source: 'web' as const, model: item.model_key, link: undefined as ProjectLink | undefined })),
    ...imports.map(item => ({ id: item.id, title: item.title, updatedAt: item.updated_at, source: 'codex' as const, model: undefined, link: undefined as ProjectLink | undefined })),
    ...(sharedAvailable ? projectLinks.map(item => ({ id: item.link_id, title: item.workspace_label || item.project_id, updatedAt: item.updated_at, source: 'link' as const, model: undefined, link: item })) : []),
  ].sort((a, b) => {
    const aActiveLink = a.source === 'link' && a.link?.enabled ? 1 : 0
    const bActiveLink = b.source === 'link' && b.link?.enabled ? 1 : 0
    if (aActiveLink !== bActiveLink) return bActiveLink - aActiveLink
    return (Date.parse(b.updatedAt) || 0) - (Date.parse(a.updatedAt) || 0) || `${a.source}:${a.id}`.localeCompare(`${b.source}:${b.id}`)
  })
  const renderHistory = () => overview && <>
    <div className="ai-project-card"><span className="ai-project-mark">Y<span>.</span></span><div><strong>{privateKnowledge ? 'yia-blog' : t('通用聊天')}</strong><small>{t(privateKnowledge ? '项目与面试资料' : '独立对话')}</small></div></div>
    <button type="button" className="ai-new-thread" disabled={sending} onClick={() => choose('')}><UiIcon name="plus" size={17} />{t('新建对话')}</button>
    <p className="ai-rail-label">{t('历史对话')}</p>
    <AIHistoryList label={t('历史对话')}>
      {historyEntries.map(item => <button type="button" key={`${item.source}:${item.id}`} data-history-source={item.source} className={item.source === 'link' && item.link && !item.link.enabled ? 'ai-history-link-closed' : undefined} disabled={sending || importBusy || attachmentBusy} aria-current={(item.source === 'link' ? projectLinkID === item.id : item.source === 'codex' ? !projectLinkID && originalMode && localThreadID === item.id : !projectLinkID && !originalMode && selected === item.id) ? 'true' : undefined} onClick={() => item.source === 'link' ? openProjectLink(item.id) : item.source === 'codex' ? void readImport(item.id) : choose(item.id)}><UiIcon name={item.source === 'link' ? 'folder' : 'comment'} size={15} /><span><strong>{item.title}</strong><span className="ai-history-meta"><span className="ai-history-source">{item.source === 'link' && item.link ? projectLinkEngineLabel(item.link.engine) : item.source === 'codex' ? 'Codex' : t('网页')}</span>{item.source === 'link' && item.link && <span className={`ai-history-model${item.link.enabled && item.link.online ? ' ai-history-link-online' : ''}`}>{t(projectLinkStateLabel(item.link))}</span>}{item.source === 'web' && item.model && <span className="ai-history-model">{aiReplyModelName(item.model, modelOptions)}</span>}<small>{new Date(item.updatedAt).toLocaleDateString()}</small></span></span></button>)}
      {!historyEntries.length && <p className="ai-rail-empty">{t(!importsLoaded && overview.conversations.some(item => item.origin_import_id) ? '本地会话目录同步中…' : '你的对话会保存在这里。')}</p>}
    </AIHistoryList>
    {overviewRefreshError && <div className="ai-overview-error"><p className="form-error" role="alert">{t('对话列表暂时无法刷新，已发送的消息已保留。')}</p><button type="button" className="ai-tool-button" disabled={overviewRefreshBusy || sending} onClick={() => { void refreshOverview() }}>{t('重新加载')}</button></div>}
    {overview.private_knowledge_enabled && <>
      {(importError || importDirectoryError) && <p className="form-error" role="alert">{importError || importDirectoryError}</p>}
    </>}
    <div className="ai-rail-footer"><span><i className="ai-status-dot" />{projectLinkID ? t('项目实时互通') : originalMode ? t('Codex 原聊天') : privateKnowledge ? t('已关联 {count} 份资料', { count: overview.knowledge_documents }) : t('通用聊天 · 未关联站主私有资料')}</span><small>{t(projectLinkID ? '指令同步到本机对话，按有序队列实时回流。' : originalMode ? '电脑在线时接续原聊天，离线时由服务器回复。' : '对话自动保存，可以跨设备继续。')}</small></div>
  </>

  return <section className="ai-page container workspace-page" data-reading={readingMode ? 'true' : undefined} aria-labelledby="ai-title">
    <header className="ai-heading workspace-heading">
      <div className="ai-heading-title"><p className="eyebrow">YOUR WORKSPACE</p><h1 id="ai-title">{t('AI 助手')}<span className="accent-dot">.</span></h1></div>
      <div className="ai-heading-actions">
        <button type="button" className="icon-button ai-mobile-history" aria-label={t('历史对话')} onClick={() => historyDialog.current?.showModal()} disabled={!overview}><UiIcon name="clock" size={18} /></button>
        {overview?.private_knowledge_enabled && <AIBridgePanel key={`${bridge?.device_id || ''}:${localThreadID}`} value={bridge} refresh={refreshBridge} jobs={desktopJobs} onViewOriginal={viewBridgeOriginal} onAcknowledge={acknowledgeBridge} actionsBusy={sending || importBusy || attachmentBusy || bridgeUploading} />}
      </div>
    </header>
    <dialog ref={forkSourceDialog} className="ai-memory ai-fork-source" aria-label={t('查看固定原文')}>
      <button type="button" className="icon-button" aria-label={t('关闭')} onClick={() => { forkSourceDialog.current?.close(); forkSourceRequest.current?.abort(); setForkSourceBusy(false) }}><UiIcon name="close" size={18} /></button>
      <h2>{forkSource?.title || t('查看固定原文')}</h2>
      {forkSourceBusy && <p>{t('正在读取对话…')}</p>}
      {forkSourceError && <p className="form-error" role="alert">{forkSourceError}</p>}
      {forkSource?.next_before ? <button type="button" disabled={forkSourceBusy} onClick={() => { void readForkSource(forkSource.next_before) }}>{t('加载更早消息')}</button> : null}
      {forkSource?.messages?.map(message => <article key={message.id}><small>{t(message.role === 'user' ? '你' : 'AI 助手')}</small><p>{message.content}</p></article>)}
    </dialog>
      {loading ? <StatePanel kind="loading" title={t('正在读取对话…')} /> : loadError ? <StatePanel kind="error" message={loadError} onRetry={() => { void load() }} /> : overview && <>
        <div className="ai-layout">
          <aside className="ai-sidebar">{renderHistory()}</aside>
          {sharedAvailable && projectLinkID ? <AIProjectLinkChat key={`${admin?.token || ''}:${projectLinkID}`} linkId={projectLinkID} initialLink={activeProjectLink} readingMode={readingMode} onToggleReading={toggleReading} onContinueCloud={continueInCloud} onDeleted={id => { setProjectLinks(current => current.filter(item => item.link_id !== id)); if (projectLinkID === id) setProjectLinkID('') }} onLink={link => setProjectLinks(current => current.map(item => item.link_id === link.link_id ? link : item))} /> : <div className="ai-chat">
            <div className="ai-chat-toolbar"><h2>{sharedMode ? t('模拟面试') : importUnavailable ? t('本地 Codex 历史') : activeHistoryID ? importHistory?.id === activeHistoryID ? importHistory.title : t('本地 Codex 历史') : conversation?.title || t(originImportID ? '继续本地对话' : '新建对话')}</h2>{!originalMode && <span className="ai-quota">{t('今日 {used} / {limit}', { used: overview.used, limit: overview.daily_limit })}</span>}<button type="button" className="ai-tool-button ai-reading-toggle" aria-pressed={readingMode} aria-controls="ai-composer" onClick={toggleReading}><UiIcon name={readingMode ? 'comment' : 'book'} size={16} />{t(readingMode ? '继续提问' : '专注阅读')}</button>{selected && !originalMode && !importUnavailable && <button type="button" className="icon-button" aria-label={t('删除对话')} title={t('删除对话')} disabled={waiting || sending} onClick={() => { void remove() }}><UiIcon name="trash" size={16} /></button>}</div>
            <div className="ai-message-area"><div ref={chatProgress} className="ai-chat-progress" hidden aria-hidden="true" /><div ref={messagesPane} className="ai-messages" tabIndex={0} aria-label={t('聊天记录')} onScroll={scrollMessages} aria-live="polite" aria-relevant="additions text"><div ref={messageContent} className="ai-message-content">
              {!sharedMode && !importUnavailable && !activeHistoryID && !conversation?.messages?.length && <div className="ai-empty"><div className="ai-empty-mark" aria-hidden="true">Y<span>.</span></div><p className="eyebrow">YIA-BLOG / YOUR WORKSPACE</p><h2>{t('今天想聊什么？')}</h2><p>{t('练一道面试题，或把项目里的一个问题讲清楚。')}</p><div className="ai-prompts">{prompts.map(prompt => <button type="button" key={prompt.title} onClick={() => { setInput(t(prompt.question)); document.getElementById('ai-question')?.focus({ preventScroll: true }) }}><UiIcon name={prompt.icon} size={19} /><strong>{t(prompt.title)}</strong><span>{t(prompt.question)}</span><UiIcon name="arrow" size={15} /></button>)}</div></div>}
              {sharedMode && <div className="ai-import-banner">
                <p>{t('在哪聊由哪端回答，三端只同步消息和进度。')}</p>
                {sharedLoading && <p className="small-help" role="status">{t('正在读取三端共享记录…')}</p>}
                {sharedRecord && <small>{t('已显示 {shown} / {total} 条消息', { shown: sharedRecord.messages.length, total: sharedRecord.total })}</small>}
                {sharedRecord?.next_before ? <button type="button" className="ai-tool-button" disabled={sharedOlderLoading} onClick={() => { void loadSharedOlder() }}>{t(sharedOlderLoading ? '正在读取对话…' : '加载更早消息')}</button> : null}
                {!sharedLoading && !sharedError && sharedRecord && !visibleMessages?.length && <p className="small-help">{t('三端共享记录暂无消息。')}</p>}
                {sharedError && <><p className="form-error" role="alert">{t(sharedError)}</p><button type="button" className="ai-tool-button" onClick={() => setSharedRetry(value => value + 1)}>{t('重新加载')}</button></>}
              </div>}
              {localThreadID && <div className="ai-import-banner">
                {importUnavailable ? <p className="form-error" role="alert">{t(importUnavailableHint)}</p> : <>
                <p>{t(originalMode ? 'Codex 原聊天 · 在线电脑接续，离线服务器回复' : '网页副本 · 不会同步到 Codex 原聊天')}</p>
                {draftCopy && !snapshotDraft && <p className="small-help">{t('新聊天将继承最近 20 条文字记录，每条最多 4000 字；首次发送后保存，完整历史仍可在原聊天查看。')}</p>}
                {snapshotDraft && <div className="ai-fork-plan">
                  <p className="small-help">{forkPlan ? t('固定快照 · 已纳入 {shown} / {total} 条文字', { shown: forkPlan.messages.length, total: forkPlan.total_messages }) : t('正在准备历史快照…')}</p>
                  {forkError && <><p className="form-error" role="alert">{forkError}</p><button type="button" onClick={() => setForkRetry(value => value + 1)}>{t('重新加载')}</button></>}
                  <p className="small-help">{t('保留完整问答，不从句中截断；未纳入的内容可查原文或补充接续说明。')}</p>
                  <details><summary>{t('接续说明（可选）')}</summary><label htmlFor="ai-fork-notes">{t('填写已确认的目标、约束和待办，最多 2000 字。')}</label><textarea id="ai-fork-notes" rows={3} maxLength={2000} value={forkNotes} disabled={sending || Boolean(request.current)} onChange={event => setForkNotes(event.target.value)} /></details>
                </div>}
                {(forkPlan || conversation?.fork_snapshot_id) && <button type="button" className="ai-tool-button" onClick={() => { void readForkSource() }}>{t('查看固定原文')}</button>}
                {activeHistoryID && importHistory?.id === activeHistoryID && <><small>{t('已显示 {shown} / {total} 条消息', { shown: visibleMessages?.length || 0, total: importHistory.total_messages + extraMessageCount })}</small>{!draftCopy && importHistory.next_before > 0 && <button type="button" className="ai-tool-button" disabled={importBusy} onClick={() => { void readImport(activeHistoryID, importHistory.next_before) }}>{t('加载更早消息')}</button>}</>}
                {originalMode ? <button type="button" className="ai-tool-button" disabled={importBusy || sending || (!selected && !importHistory)} onClick={continueImport}>{t(selected ? '查看网页副本' : '新建网页副本')}</button> : <button type="button" className="ai-tool-button" disabled={importBusy || sending || attachments.length > 0} onClick={continueOriginal}>{t('在 Codex 原聊天继续')}</button>}
                {originalMode && <p className="small-help">{t(bridgeStatus)}</p>}
                {activeHistoryID && !importHistory && !importError && <p className="small-help">{t('正在读取对话…')}</p>}
                {activeHistoryID && importError && <p className="form-error" role="alert">{importError}</p>}
                </>}
              </div>}
              {visibleMessages?.map(message => {
                const activeStream = message.role === 'assistant' && message.status === 'pending' && liveStream && liveStream.conversationId === selected ? liveStream : null
                const displayMessage = activeStream?.modelKey ? { ...message, model_key: activeStream.modelKey } : message
                return <article className={`ai-message ai-message-${message.role}`} key={message.role === 'user' && message.client_request_id ? `bridge-user-${message.client_request_id}` : message.id}>
                <span className="ai-message-label">{message.role === 'assistant' && <span className="ai-author-mark" aria-hidden="true">Y.</span>}{messageLabel(displayMessage)}</span>
                {!!message.attachments?.length && <div className="ai-message-attachments">{message.attachments.map((a, index) => attachmentImage(a) ? <figure key={index}><button type="button" aria-label={t('查看图片 {name}', { name: a.name })} onClick={() => { setImagePreview(a); imageDialog.current?.showModal() }}><img src={attachmentImage(a)} alt={a.name} loading="lazy" onLoad={attachmentLoaded} /></button><figcaption>{a.name}</figcaption></figure> : <details className="ai-text-attachment" key={index}><summary><UiIcon name="code" size={15} />{a.name}</summary><pre>{a.data}</pre></details>)}</div>}
                {message.status === 'pending' ? (activeStream?.content ? <div className="reading-content ai-answer" dangerouslySetInnerHTML={{ __html: renderAnswer(activeStream.content) }} /> : <p className="ai-waiting" role="status">{t(activeStream?.status || (privateKnowledge ? '正在结合资料回答，离开页面后仍会继续…' : '正在回答，离开页面后仍会继续…'))}</p>) : message.role === 'user' || message.status === 'failed' ? <p className={message.status === 'failed' ? 'form-error' : ''}>{isKnownFailure(message) ? t(message.content) : message.content}</p> : <div className="reading-content ai-answer" dangerouslySetInnerHTML={{ __html: renderAnswer(message.content) }} />}
                {!!message.bridge_attachments?.length && localThreadID && <AIBridgeMessageAttachments values={message.bridge_attachments} threadID={localThreadID} onLoad={attachmentLoaded} />}
                {!!message.sources?.length && <details className="ai-sources"><summary>{t('参考了 {count} 段资料', { count: message.sources.length })}</summary>{message.sources.map((source, index) => {
                  const isWeb = /^https?:\/\//i.test(source.path)
                  return <details key={index}><summary>{isWeb ? <a href={source.path} target="_blank" rel="noopener noreferrer">{source.path}</a> : `${source.path}:${source.line}`}<span>{t(isWeb ? '检索于' : '资料更新于')} {new Date(source.updated_at).toLocaleString()}</span></summary><pre>{source.excerpt}</pre></details>
                })}</details>}
              </article>})}{!importUnavailable && !!pendingDesktopJobs.length && <details className="ai-bridge-pending"><summary>{t('待电脑处理记录（{count}）', { count: pendingDesktopJobs.length })}</summary><ol>{pendingDesktopJobs.map(job => <li key={job.id}><p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(value => value.name).join(' · ')}</p>}<small>{t(({ queued: '等待电脑处理', claimed: '电脑已领取', running: '电脑正在回答', completed: '已同步原会话', failed: '任务未完成', uncertain: '执行状态待本机核对' } as const)[job.status])}</small>{job.message && <p>{job.message}</p>}</li>)}</ol></details>}<div ref={bottom} />
            </div></div>{showLatest && <button type="button" className="ai-jump-latest" aria-label={t('跳到最新消息')} title={t('跳到最新消息')} onClick={jumpToLatest}><UiIcon name="up" size={19} /><span>{t('最新消息')}</span></button>}</div>
            {!importUnavailable && originalMode && (pendingDesktopJobs.length > 0 || latestDesktopProblem) && <div className={`ai-bridge-live-status${!pendingDesktopJobs.length && latestDesktopProblem ? ' ai-bridge-live-status-error' : ''}`} role="status">
              {pendingDesktopJobs.length > 0 ? (() => {
                const currentJob = pendingDesktopJobs[pendingDesktopJobs.length - 1]!
                const label = currentJob.status === 'running' ? 'Codex 正在本机处理，请稍候…' : currentJob.status === 'claimed' ? '电脑已领取，正在准备原聊天与附件…' : bridge?.online ? '已入队，等待电脑 Codex 领取…' : '电脑桥接当前离线，已排队等待重连…'
                return <><strong>{t(label)}</strong>{currentJob.message && <span>{currentJob.message}</span>}</>
              })() : latestDesktopProblem && <>
                <strong>{t(latestDesktopProblem.status === 'uncertain' ? '上次 Codex 任务状态待本机核对' : '上次 Codex 任务未完成')}</strong>
                {latestDesktopProblem.message && <span>{latestDesktopProblem.message}</span>}
              </>}
            </div>}
            <form id="ai-composer" className="ai-composer" onSubmit={event => { void send(event) }} aria-busy={sending || waiting}>
              <div className="ai-input-box"><label className="sr-only" htmlFor="ai-question">{t('向 AI 提问')}</label>
                <input ref={attachmentFile} type="file" multiple accept={originalMode ? undefined : AI_FILE_ACCEPT} hidden aria-label={t('选择附件')} onChange={event => { void addAttachments(event.target.files) }} />
                <input ref={cameraFile} type="file" accept="image/*" capture="environment" hidden aria-label={t('拍照提问')} onChange={event => { void addAttachments(event.target.files) }} />
                {!!attachments.length && <div className="ai-attachment-drafts" aria-label={t('待发送附件')}>{attachments.map((a, index) => <div className="ai-attachment-draft" key={index}>{attachmentImage(a) ? <button type="button" className="ai-attachment-preview" aria-label={t('查看图片 {name}', { name: a.name })} onClick={() => { setImagePreview(a); imageDialog.current?.showModal() }}><img src={attachmentImage(a)} alt={a.name} /></button> : <UiIcon name="code" size={23} />}<span title={a.name}>{a.name}<small>{t(a.media_type === 'text/plain' ? '文字文件' : '图片')}</small></span><button type="button" aria-label={t('移除附件 {name}', { name: a.name })} disabled={sending || waiting || attachmentBusy} onClick={() => setAttachments(current => current.filter((_, i) => i !== index))}><UiIcon name="close" size={14} /></button></div>)}</div>}
                {!!bridgeAttachments.length && <div className="ai-attachment-drafts" aria-label={t('待发送附件')}>{bridgeAttachments.map(value => <AIBridgeAttachmentDraft key={value.id} value={value} disabled={sending || waiting || attachmentBusy} onRemove={() => { if (!sending && !waiting && !importBusy && !attachmentLock.current) setBridgeAttachments(current => current.filter(draft => draft.id !== value.id)) }} />)}</div>}
                <div className="ai-input-row"><span className="ai-input-prompt" aria-hidden="true">&gt;</span><textarea ref={questionField} id="ai-question" value={input} rows={1} maxLength={8000} placeholder={t(importSelected ? '接着这段对话提问…' : '输入问题…')} disabled={sending} onChange={event => setInput(event.target.value)} onPaste={handleQuestionPaste} onCompositionStart={() => { composing.current = true }} onCompositionEnd={() => { composing.current = false }} onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !composing.current && !event.nativeEvent.isComposing && event.keyCode !== 229) { event.preventDefault(); event.currentTarget.form?.requestSubmit() } }} /></div>
                <div className="ai-input-actions" data-has-toggles={hasComposerToggles ? 'true' : undefined}>
                  <AIAttachmentMenu menuRef={attachmentMenu} label={t('添加附件')} disabled={importUnavailable || sending || waiting || importBusy || attachmentBusy || attachmentLock.current} onDisabled={() => { if (!importUnavailable) setError(t(attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : '正在回答…')) }}>
                    {originalMode && !bridgeFilesEnabled ? <>
                      <small>{t(bridgeFileHint)}</small>
                      <small>{t('网页副本由网站模型回答，不会同步到 Codex 原聊天。')}</small>
                      <button type="button" disabled={sending || waiting || importBusy || attachmentBusy} onClick={() => { if (attachmentMenu.current) attachmentMenu.current.open = false; continueImport() }}><UiIcon name="comment" size={16} />{t('切换到网页副本')}</button>
                    </> : <><button type="button" onClick={() => selectFiles()}><UiIcon name="folder" size={16} />{t('照片或文件')}</button><button type="button" onClick={() => selectFiles(true)}><UiIcon name="eye" size={16} />{t('拍照提问')}</button><small>{t(originalMode ? '图片、文档与代码 · 最多 3 个，每个 5 MB' : '图片、PDF、文字与代码 · 最多 3 个')}</small>{!originalMode && <small>{t('PDF 在本机读取文字后发送，扫描件请用截图。')}</small>}</>}
                  </AIAttachmentMenu>
                  {hasComposerToggles && <div className="ai-input-toggles">
                    {showProjectToggle && <button type="button" className="ai-composer-toggle ai-project-toggle" aria-pressed={contextMode === 'project'} title={t(contextMode === 'project' ? '已开启项目资料；切换模式会新建对话。' : '不发送项目资料与项目记忆。')} disabled={importUnavailable || sending || waiting || importBusy || attachmentLock.current} onClick={() => changeContext(contextMode === 'project' ? 'general' : 'project')}><UiIcon name="folder" size={14} /><span>{t('项目资料')}</span></button>}
                  </div>}
                  <div className="ai-input-submit">
                    {composerStatusText || !modelPicker ? <span className="ai-input-status">{composerStatusText || composerFallbackLabel}</span> : modelPicker}
                    <button type="submit" className="ai-send" aria-label={t(bridgeUploading ? '正在上传附件…' : sending || waiting ? '正在回答…' : '发送')} title={t(bridgeUploading ? '正在上传附件…' : sending || waiting ? '正在回答…' : '发送')} disabled={(snapshotDraft && !forkPlan) || importUnavailable || sending || waiting || importBusy || attachmentBusy || (!originalMode && !modelAvailable) || (Boolean(activeHistoryID) && importHistory?.id !== activeHistoryID) || (originalMode && !bridgeReady) || (!input.trim() && !attachments.length && !bridgeAttachments.length)}><UiIcon name="up" size={19} /></button>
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
              {error && <p className="form-error" role="alert">{error}</p>}
            </form>
          </div>}
        </div>
        <dialog ref={historyDialog} className="ai-history-dialog" aria-label={t('历史对话')}><button type="button" className="icon-button ai-dialog-close" aria-label={t('关闭历史对话')} onClick={() => historyDialog.current?.close()}><UiIcon name="close" size={18} /></button>{renderHistory()}</dialog>
        <dialog ref={imageDialog} className="ai-memory ai-image-preview" aria-label={t('查看附件图片')} onClose={() => setImagePreview(null)} onCancel={() => setImagePreview(null)} onClick={event => {
          if (event.target !== event.currentTarget) return
          const rect = event.currentTarget.getBoundingClientRect()
          if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) { imageDialog.current?.close(); setImagePreview(null) }
        }}><header><strong>{imagePreview?.name}</strong><button type="button" className="icon-button" aria-label={t('关闭图片')} onClick={() => { imageDialog.current?.close(); setImagePreview(null) }}><UiIcon name="close" size={18} /></button></header>{imagePreview && <img src={attachmentImage(imagePreview)} alt={imagePreview.name} />}</dialog>
      </>}
  </section>
}
