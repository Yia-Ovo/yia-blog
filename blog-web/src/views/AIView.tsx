import '../i18n/ai'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { aiApi } from '../api/ai'
import type { AIAttachment, AIContextMode, AIConversation, AIImportedThread, AIMessage, AIModelKey } from '../api/ai'
import { errorMessage } from '../api/http'
import AIModelPicker from '../components/AIModelPicker'
import AIWorkspaceComposer from '../components/AIWorkspaceComposer'
import AIWorkspaceView from '../components/AIWorkspaceView'
import AIProjectLinkChat from '../components/AIProjectLinkPanel'
import AIEmptyState from '../components/AIEmptyState'
import LoadingIndicator from '../components/LoadingIndicator'
import AIHistorySidebarContent from '../components/AIHistorySidebarContent'
import { AIBridgeLiveStatusBar, AILocalThreadBanner, AISharedModeBanner } from '../components/AIWorkspaceBanners'
import AIBridgeQueueRecords from '../components/AIBridgeQueueRecords'
import useAIWorkspaceData from '../hooks/useAIWorkspaceData'
import useAIWorkspaceNotice from '../hooks/useAIWorkspaceNotice'
import useAIConversationPolling from '../hooks/useAIConversationPolling'
import useAIConversationCache from '../hooks/useAIConversationCache'
import useAIImportedThread from '../hooks/useAIImportedThread'
import useAIWorkspaceReading from '../hooks/useAIWorkspaceReading'
import AIBridgePanel from '../components/AIBridgePanel'
import { useSessions } from '../hooks/useSessions'
import { useI18n } from '../i18n'
import useAIViewport from '../hooks/useAIViewport'
import useAIConversationStream from '../hooks/useAIConversationStream'
import useMediaQuery from '../hooks/useMediaQuery'
import { useAIWorkspaceLayout, type AIWorkspaceDraft } from '../components/AIWorkspaceLayoutContext'
import { getSessions } from '../stores/session'
import useAIForkPlan from '../hooks/useAIForkPlan'
import useAISharedRecord from '../hooks/useAISharedRecord'
import { verifyBridgeAttachment } from '../lib/aiBridgeAttachments'
import { mergeOriginalBridgeMessages } from '../lib/aiBridgeMessages'
import { sharedMessages } from '../lib/aiSharedMessages'
import { aiModelName } from '../lib/aiModels'
import useAILatestButton from '../hooks/useAILatestButton'
import useAIAttachmentComposer from '../hooks/useAIAttachmentComposer'
import { buildAIHistoryEntries } from '../lib/aiHistory'
import useAIConversationActions from '../hooks/useAIConversationActions'
import useAICloudChatRouting from '../hooks/useAICloudChatRouting'
import AIProjectResourcesDialog from '../components/AIProjectResourcesDialog'
import AIStudyStatus from '../components/AIStudyStatus'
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
  const [conversation, setConversation] = useState<AIConversation | null>(null)
  const { conversationCache, cacheConversation } = useAIConversationCache(setConversation)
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
  const { error, errorVersion, setError, setFreshError } = useAIWorkspaceNotice()
  const [projectLinkID, setProjectLinkID] = useState(restored?.projectLinkID ?? '')
  const [unavailableImportID, setUnavailableImportID] = useState('')
  const [importSelected, setImportSelected] = useState(restored?.importSelected ?? '')
  const [importHistory, setImportHistory] = useState<AIImportedThread | null>(null)
  const [originImportID, setOriginImportID] = useState(restored?.originImportID ?? '')
  const [importBusy, setImportBusy] = useState(false)
  const [importError, setImportError] = useState('')
  const bridgeFocusFrame = useRef(0)
  const [localContinuation, setLocalContinuation] = useState(restored?.localContinuation ?? false)
  const bridgeRequest = useRef<AIWorkspaceDraft['pendingBridgeRequest']>(restored?.pendingBridgeRequest ?? null)
  const acceptedBridgeRequests = useRef(new Set<string>())
  const [readingMode, setReadingMode] = useState(restored?.readingMode ?? false)
  const scrollIntent = useRef<'bottom' | 'manual'>('bottom')
  const lastProgrammaticTop = useRef<number | null>(null)
  const olderScroll = useRef<{ height: number; top: number } | null>(null)
  const olderLoading = useRef(false)
  const questionField = useRef<HTMLTextAreaElement>(null)
  const resumeQuestion = useRef(false)
  const importRequest = useRef<AbortController | null>(null)
  const historyDialog = useRef<HTMLDialogElement>(null)
  const alive = useRef(true)
  const activeRequest = useRef<AbortController | null>(null)
  const messagesPane = useRef<HTMLDivElement>(null)
  const { showLatest, resetLatest, updateLatest, markUserScroll, markScrollKey, markScrollbarScroll } = useAILatestButton(messagesPane, [selected, projectLinkID, importSelected, originImportID, sharedMode].join(':'))
  const messageContent = useRef<HTMLDivElement>(null)
  const chatProgress = useRef<HTMLDivElement>(null)
  const request = useRef<AIWorkspaceDraft['pendingRequest']>(restored?.pendingRequest ?? null)
  const {
    overview, setOverview, loading, loadError, load, overviewRefreshError, overviewRefreshBusy, refreshOverview,
    imports, importsLoaded, importDirectoryError, projectLinks, setProjectLinks, sharedAvailable,
    bridge, setBridge, bridgeReadFailed, bridgeScope, bridgeRevision, bridgeReadRequest,
    refreshBridge, acknowledgeBridge, acceptBridgeCancellation,
  } = useAIWorkspaceData({ adminToken: admin?.token || '', adminRole: admin?.profile.role, alive, setImportSelected, setImportHistory, setProjectLinkID, setLocalContinuation })
  const localThreadID = importSelected || originImportID
  const importUnavailable = Boolean(localThreadID && (unavailableImportID === localThreadID || (importsLoaded && !imports.some(item => item.id === localThreadID))))
  const importUnavailableHint = '这段聊天已归档或尚未完成同步。草稿已保留，请选择其他聊天或新建对话。'
  const originalMode = localContinuation && Boolean(localThreadID)
  const draftCopy = !originalMode && !selected && Boolean(originImportID)
  const snapshotDraft = draftCopy && overview?.fork_snapshots === true
  const activeHistoryID = originalMode ? localThreadID : importSelected || (draftCopy ? originImportID : '')
  const { modelBusy, modelRequest, cancelModelRequest, openCloudChat, selectChatModel } = useAICloudChatRouting({ alive, conversationCache, cacheConversation, setOverview, setModelKey, modelChoice, onError: setFreshError })
  useEffect(() => () => { activeRequest.current?.abort(); modelRequest.current?.abort(); importRequest.current?.abort(); cancelAnimationFrame(bridgeFocusFrame.current) }, [])
  function clearModelChoice() { cancelModelRequest(); modelChoice.current = { revision: modelChoice.current.revision + 1, pending: null } }
  const { forkPlan, forkNotes, setForkNotes, forkError, retryFork, forkSourceDialog, forkSource, forkSourceError, forkSourceBusy, readForkSource, closeForkSource } = useAIForkPlan({
    snapshotDraft, originImportID, modelKey, localThreadID, selected, originalMode, conversationForkSnapshotID: conversation?.fork_snapshot_id, alive, t,
  })
  useEffect(() => {
    setImagePreview(null)
  }, [activeHistoryID, selected, sharedMode, originalMode])
  const bridgeReady = Boolean(bridge?.device_id && bridge.thread_ids.includes(localThreadID))
  const bridgeFilesEnabled = admin?.profile.role === 0 && overview?.private_knowledge_enabled === true && bridge?.files_enabled === true
  const bridgeFileHint = admin?.profile.role !== 0 ? '只有超管可以发送文件到电脑。' : bridge?.files_enabled === false ? '电脑同步需要更新后才能发送文件。' : '电脑接续暂时只支持文字，请使用网页聊天发送附件。'
  const isSwitchingWeb = Boolean(selected && !sharedMode && !importUnavailable && !activeHistoryID && conversation?.id !== selected)
  const isSwitchingImport = Boolean(activeHistoryID && !importUnavailable && !snapshotDraft && importHistory?.id !== activeHistoryID)
  const isSwitchingFork = Boolean(snapshotDraft && !forkPlan && !forkError)
  const isSwitchingChat = isSwitchingWeb || isSwitchingImport || isSwitchingFork
  const waiting = originalMode ? Boolean(bridge?.jobs.some(job => job.thread_id === localThreadID && job.executor === 'api' && ['queued', 'claimed', 'running'].includes(job.status))) : Boolean(selected && conversation?.id === selected && conversation.messages?.some(message => message.status === 'pending'))
  const attachmentComposer = useAIAttachmentComposer({ restored, selected, localThreadID, originalMode, sharedMode, importUnavailable, bridgeFilesEnabled, bridgeFileHint, sending, waiting, importBusy, alive, setError: setFreshError })
  const { attachments, setAttachments, bridgeAttachments, setBridgeAttachments, setPasteNoticeNames, attachmentBusy, attachmentLock } = attachmentComposer
  cachedDraft.current = { input, selected, projectLinkID, importSelected, originImportID, localContinuation, sharedMode, cloudOriginLinkID, cloudStudyID, contextMode, modelKey, attachments, bridgeAttachments, historyCollapsed: false, readingMode, scrollTop: messagesPane.current?.scrollTop ?? cachedDraft.current?.scrollTop ?? 0, pendingRequest: request.current, pendingBridgeRequest: bridgeRequest.current }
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

  const { readImport } = useAIImportedThread({
    enabled: overview?.private_knowledge_enabled === true, activeHistoryID, localThreadID, importUnavailable,
    snapshotDraft, sending, importBusy, setImportBusy, setImportError, setImportHistory, alive,
    importRequest, olderLoading, attachmentLock, messagesPane, olderScroll,
    onPrepare: resumeUnavailable => {
      clearModelChoice(); setCloudOriginLinkID(''); setCloudStudyID(''); setSharedMode(false); setProjectLinkID('')
      if (!resumeUnavailable) { setAttachments([]); setBridgeAttachments([]); setPasteNoticeNames([]); bridgeRequest.current = null }
      setUnavailableImportID(''); setLocalContinuation(true); setOriginImportID(''); setError('')
    },
    onSelect: (id, cached) => {
      scrollIntent.current = 'bottom'; setSelected(''); setConversation(null); setImportSelected(id)
      if (cached) setImportHistory(cached)
      setContextMode('project'); setImportError(''); request.current = null; historyDialog.current?.close()
    },
  })

  useAIConversationPolling({ selected, sending, originalMode, importUnavailable, modelChoice, request,
    liveStreamConnected, setModelKey, setConversation, cacheConversation, setError, refreshOverview })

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

  function scrollMessages() {
    updateScroll(true)
    const pane = messagesPane.current
    if (pane && sharedMode && scrollIntent.current === 'manual' && pane.scrollTop <= 24 && pane.scrollHeight > pane.clientHeight + 100 && sharedRecord?.next_before && !sharedOlderLoading) { void loadSharedOlder(); return }
    if (!pane || scrollIntent.current !== 'manual' || pane.scrollTop > 24 || pane.scrollHeight <= pane.clientHeight + 100 || !activeHistoryID || importHistory?.id !== activeHistoryID || !importHistory.next_before || olderLoading.current) return
    void readImport(activeHistoryID, importHistory.next_before)
  }

  const hasPendingWebReply = !originalMode && !importUnavailable && Boolean(selected && conversation?.id === selected && conversation.messages?.some(message => message.role === 'assistant' && message.status === 'pending'))
  const liveStream = useAIConversationStream({
    enabled: hasPendingWebReply,
    conversationId: selected,
    onFinalConversation: cacheConversation,
    onFinishedOverview: refreshOverview,
  })
  liveStreamConnected.current = Boolean(hasPendingWebReply && liveStream?.connected && liveStream.conversationId === selected)

  const { attachmentLoaded, updateScroll, jumpToLatest, toggleFocus, toggleReading, viewBridgeOriginal } = useAIWorkspaceReading({
    messagesPane, messageContent, chatProgress, questionField, cachedDraft, routeScroll, scrollIntent,
    lastProgrammaticTop, olderScroll, resumeQuestion, updateLatest, resetLatest, visibleMessages,
    isSwitchingChat, waiting, streamLength: liveStream?.content.length, streamStatus: liveStream?.status,
    originalMode, bridgeJobs: bridge?.jobs, readingMode, setReadingMode, focusMode: layout.focusMode,
    setFocusMode: layout.setFocusMode, isMobile, input, loading, projectLinkID, alive, localThreadID, bridgeFocusFrame,
  })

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
    if (request.current) { setFreshError(t('上次发送结果尚未确认，请先重试或核对后再切换模型。')); return }
    if (originalMode) {
      if (bridgeRequest.current) { setFreshError(t('上次发送结果尚未确认，请先重试或核对后再切换模型。')); return }
      if (bridgeAttachments.length) { setFreshError(t('发送或移除附件后再切换聊天模式。')); return }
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
    if (bridgeAttachments.length) { setFreshError(t('发送或移除附件后再切换聊天模式。')); return }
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
    if ([...content].length > 4000) { setFreshError(t('问题最多 4000 字。')); return }
    if (!originalMode && bridgeAttachments.length) { setFreshError(t('发送或移除附件后再切换聊天模式。')); return }
    if (originalMode) {
      if (attachments.length) { setFreshError(t('电脑接续暂时只支持文字，请使用网页聊天发送附件。')); return }
      if (bridgeAttachments.length > 3) { setFreshError(t('每次最多添加 3 个附件。')); return }
      if (bridgeAttachments.length && !bridgeFilesEnabled) { setFreshError(t(bridgeFileHint)); return }
      if (!bridgeReady) { setFreshError(t(bridgeStatus)); return }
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
        setInput(''); setBridgeAttachments([]); setPasteNoticeNames([]); bridgeRequest.current = null; resetLatest(); scrollIntent.current = 'bottom'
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
      finishEdit(); resetLatest(); scrollIntent.current = 'bottom'; setInput(''); setAttachments([]); setPasteNoticeNames([]); setImportSelected(''); setImportHistory(null); setOriginImportID(importID); setContextMode(mode); cacheConversation(value); setSelected(id); request.current = null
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
      resetLatest(); scrollIntent.current = 'bottom'
      cacheConversation(value)
      await refreshOverview(abort.signal)
    } catch (cause) { if (alive.current && !abort.signal.aborted) setError(errorMessage(cause)) }
    finally { if (alive.current) setSending(false) }
  }

  const { remove, messageAction, beginEdit, cancelEdit, finishEdit, editingId, actionBusy, actionTarget } = useAIConversationActions({
    selected, disabled: sending || waiting || importBusy || attachmentBusy, alive, draft: { input, attachments },
    onDraft: draft => { setInput(draft.input); setAttachments(draft.attachments); requestAnimationFrame(() => questionField.current?.focus({ preventScroll: true })) },
    onUpdated: cacheConversation, onRemoved: id => { conversationCache.current.delete(id); setOverview(current => current ? { ...current, conversations: current.conversations.filter(item => item.id !== id) } : current) },
    onLeave: () => choose(''), onError: setFreshError, refresh: refreshOverview,
  })
  const composerFeedback = sending ? '正在发送，请稍候…' : waiting ? '发送已接受，等待回复。' : request.current || bridgeRequest.current ? '发送结果待确认，请重试或核对。' : ''

  const privateKnowledge = overview?.private_knowledge_enabled === true && contextMode === 'project'
  const modelOptions = overview?.models || [{ id: 'default' as const, name: overview?.model || 'yia-blog', model: overview?.model || '' }]
  const activeModel = modelOptions.find(option => option.id === modelKey)
  const modelAvailable = Boolean(activeModel)
  const modelLabel = activeModel ? aiModelName(activeModel) : t('当前模型未启用')
  const modelPicker = (originalMode || modelOptions.length > 1 || !modelAvailable) && <AIModelPicker value={originalMode ? 'codex' : modelKey} options={modelOptions} label={t('选择模型')} title={t(originalMode ? '选择模型，继承记录并新建聊天。' : '切换模型用于后续消息，保留当前对话和资料。')} unavailableLabel={originalMode ? 'Codex' : t('当前模型未启用')} disabled={importUnavailable || sending || waiting || importBusy || attachmentBusy || modelBusy} onChange={key => { void changeModel(key) }} />
  const showProjectToggle = Boolean(overview?.private_knowledge_enabled && !originalMode)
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

  const bridgePanel = overview?.private_knowledge_enabled && <AIBridgePanel key={`${bridgeScope}:${localThreadID}`} value={bridge} refresh={refreshBridge} jobs={desktopJobs} onViewOriginal={viewBridgeOriginal} onAcknowledge={id => acknowledgeBridge(id, desktopJobs)} onCancelled={acceptBridgeCancellation} actionsBusy={sending || importBusy || attachmentBusy || bridgeUploading} compact={isMobile} />
  const chatTitle = sharedMode ? t('模拟面试') : importUnavailable ? t('本地 Codex 历史') : activeHistoryID ? (importHistory?.id === activeHistoryID ? importHistory.title : imports.find(item => item.id === activeHistoryID)?.title) || t('本地 Codex 历史') : (conversation?.id === selected ? conversation.title : undefined) || (selected ? overview?.conversations.find(item => item.id === selected)?.title : undefined) || t(originImportID ? '继续本地对话' : '新建对话')

  return <AIWorkspaceView
    state={{ focusMode: layout.focusMode, readingMode, loading, loadError, isMobile, isCompactMobile, chatTitle, originalMode,
      adminRole: admin?.profile.role, used: overview?.used || 0, dailyLimit: overview?.daily_limit || 0, selected, importUnavailable,
      waiting, sending, isSwitchingChat, error, importError, forkError, visibleMessages, privateKnowledge,
      localThreadID, modelOptions, retryDisabled: sending || waiting || importBusy || attachmentBusy || !modelAvailable || Boolean(request.current),
      operationDisabled: actionBusy || sending || importBusy || attachmentBusy, webActionsAvailable: !originalMode && !sharedMode,
      webRetryAvailable: !originalMode && !sharedMode && !draftCopy && !importUnavailable && !isSwitchingWeb && Boolean(selected),
      hasPendingWebReply, liveStream, activeHistoryID, sharedMode, showLatest, imagePreview, ready: Boolean(overview) }}
    refs={{ messagesPane, messageContent, chatProgress, lastProgrammaticTop, historyDialog }}
    actions={{ load, toggleFocus, toggleReading, remove, scrollMessages, attachmentLoaded, jumpToLatest,
      onManualScroll: () => { resetLatest(); scrollIntent.current = 'manual' }, markUserScroll, markScrollKey,
      markScrollbarScroll, setImagePreview, retryReply, beginEdit, messageAction }}
    fork={{ forkSourceDialog, forkSource, forkSourceBusy, forkSourceError, closeForkSource, readForkSource }}
    history={renderHistory()} bridgePanel={bridgePanel}
    projectChat={sharedAvailable && projectLinkID ? <AIProjectLinkChat key={`${admin?.token || ''}:${projectLinkID}`} linkId={projectLinkID} adminToken={admin?.token || ''} initialLink={activeProjectLink} readingMode={readingMode} onToggleReading={toggleReading} onContinueCloud={continueInCloud} modelOptions={modelOptions} cloudBusy={modelBusy} cloudError={error} onToggleHistory={isMobile ? () => historyDialog.current?.showModal() : undefined} onToggleFocus={toggleFocus} onDeleted={id => { setProjectLinks(current => current.filter(item => item.link_id !== id)); if (projectLinkID === id) setProjectLinkID('') }} onLink={link => setProjectLinks(current => current.map(item => item.link_id === link.link_id ? link : item))} /> : null}
    leadingMessages={<>{!selected && !sharedMode && !importUnavailable && !activeHistoryID && !conversation?.messages?.length && <AIEmptyState privateKnowledge={privateKnowledge} onPickPrompt={question => { setInput(question); document.getElementById('ai-question')?.focus({ preventScroll: true }) }} />}
              {isSwitchingWeb && !visibleMessages?.length && !error && <p className="ai-waiting" role="status"><LoadingIndicator label={t('正在读取对话…')} /></p>}
              {sharedMode && <AISharedModeBanner sharedLoading={sharedLoading} sharedRecord={sharedRecord} sharedOlderLoading={sharedOlderLoading} sharedError={sharedError} hasVisibleMessages={Boolean(visibleMessages?.length)} onLoadOlder={() => { void loadSharedOlder() }} onRetry={retryShared} />}
              {localThreadID && <AILocalThreadBanner importUnavailable={importUnavailable} importUnavailableHint={importUnavailableHint} originalMode={originalMode} draftCopy={draftCopy} snapshotDraft={snapshotDraft} forkPlan={forkPlan} forkError={forkError} forkNotes={forkNotes} forkNotesDisabled={sending || Boolean(request.current)} canViewForkSource={Boolean(forkPlan || conversation?.fork_snapshot_id)} activeHistoryID={activeHistoryID} importHistory={importHistory} visibleMessageCount={visibleMessages?.length || 0} extraMessageCount={extraMessageCount} importBusy={importBusy} sending={sending} selected={selected} hasAttachments={attachments.length > 0} bridgeStatus={bridgeStatus} importError={importError} onForkNotesChange={setForkNotes} onRetryFork={retryFork} onReadForkSource={() => { void readForkSource() }} onLoadOlderImport={(id, before) => { void readImport(id, before) }} onContinueImport={continueImport} onContinueOriginal={continueOriginal} />}</>}
    studyStatus={(cloudStudyID || conversation?.study_id) && cloudOriginLinkID && <AIStudyStatus originLinkId={cloudOriginLinkID} studyId={cloudStudyID || conversation?.study_id || ''} adminToken={admin?.token || ''} modelLabel={modelLabel} refreshKey={conversation?.update_at + ':' + visibleMessages?.map(item => item.status).join(',')} unsent={Boolean(input.trim() || attachments.length || request.current)} />}
    queueRecords={<AIBridgeQueueRecords key={`${bridgeScope}:${localThreadID}`} jobs={desktopJobs} newestFirst onCancel={acceptBridgeCancellation} refresh={refreshBridge} busy={sending || importBusy || attachmentBusy || bridgeUploading} />}
    bridgeStatus={!importUnavailable && originalMode && (pendingDesktopJobs.length > 0 || latestDesktopProblem) && <AIBridgeLiveStatusBar bridge={bridge} pendingDesktopJobs={pendingDesktopJobs} latestDesktopProblem={latestDesktopProblem} onDetails={() => { const dialog = document.getElementById('ai-bridge-dialog'); if (dialog instanceof HTMLDialogElement) dialog.showModal() }} />}
    composer={<AIWorkspaceComposer
              attachmentComposer={attachmentComposer} readingMode={readingMode} sending={sending} waiting={waiting}
              importBusy={importBusy} importUnavailable={importUnavailable} originalMode={originalMode}
              bridgeFilesEnabled={bridgeFilesEnabled} bridgeFileHint={bridgeFileHint} bridgeFilesWaiting={bridgeFilesWaiting}
              bridgeUploading={bridgeUploading} composerFeedback={composerFeedback} composerStatusText={composerStatusText}
              composerFallbackLabel={composerFallbackLabel} editingId={editingId} cancelEdit={cancelEdit}
              input={input} setInput={setInput} importSelected={importSelected} localThreadID={localThreadID}
              questionField={questionField} onSubmit={event => { void send(event) }}
              onContinueImport={continueImport} onOpenResources={() => setResourcesOpen(true)} setFreshError={setFreshError}
              setImagePreview={setImagePreview} showProjectToggle={showProjectToggle} modelPicker={modelPicker} modelBusy={modelBusy}
              sendDisabled={(actionBusy && actionTarget === selected) || (snapshotDraft && !forkPlan) || importUnavailable || sending || waiting || importBusy || attachmentBusy || (!originalMode && !modelAvailable) || (Boolean(activeHistoryID) && importHistory?.id !== activeHistoryID) || (originalMode && !bridgeReady) || (!input.trim() && !attachments.length && !bridgeAttachments.length) || modelBusy}
              error={error} errorKey={`${selected}:${activeHistoryID}:${errorVersion}:${error}`}
            />}
    resources={overview?.private_knowledge_enabled && resourcesOpen && <AIProjectResourcesDialog open={resourcesOpen} overview={overview} mode={contextMode} messages={visibleMessages || []} conversationId={selected} originLinkId={cloudOriginLinkID || conversation?.origin_link_id || ''} studyId={cloudStudyID || conversation?.study_id || ''} adminToken={admin?.token || ''} disabled={sending || waiting || importBusy || originalMode || Boolean(projectLinkID)} onModeChange={changeContext} onRefresh={refreshOverview} onClose={() => setResourcesOpen(false)} />}
  />
}
