import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { aiApi } from '../api/ai'
import type { AIAttachment, AIBridge, AIContextMode, AIConversation, AIImportedThread, AIModelKey, AIOverview, AISyncImport } from '../api/ai'
import { errorMessage } from '../api/http'
import UiIcon from '../components/UiIcon'
import StatePanel from '../components/StatePanel'
import AICodePanel from './AICodePanel'
import AIBridgePanel from './AIBridgePanel'
import AIBridgeAttachmentDraft from '../components/AIBridgeAttachmentDraft'
import AIBridgeMessageAttachments from '../components/AIBridgeMessageAttachments'
import { useSessions } from '../hooks/useSessions'
import { useI18n } from '../i18n'
import { renderMarkdown } from '../lib/markdown'
import { AI_FILE_ACCEPT, attachmentImage, prepareAttachment } from '../lib/aiAttachments'
import { prepareBridgeAttachment, verifyBridgeAttachment, type AIBridgeAttachmentDraft as BridgeFileDraft } from '../lib/aiBridgeAttachments'
import { mergeOriginalBridgeMessages } from '../lib/aiBridgeMessages'
import './ai.css'

function renderAnswer(source: string) {
  const template = document.createElement('template')
  template.innerHTML = renderMarkdown(source)
  // 模型生成的图片链接不能自动向外部站点发送含私有上下文的请求。
  template.content.querySelectorAll('img').forEach(image => image.remove())
  return template.innerHTML
}

export default function AIView() {
  const { admin } = useSessions()
  return admin ? <AIWorkspace key={admin.token} /> : null
}

function AIWorkspace() {
  const { t } = useI18n()
  const { admin } = useSessions()
  const [overview, setOverview] = useState<AIOverview | null>(null)
  const [conversation, setConversation] = useState<AIConversation | null>(null)
  const [selected, setSelected] = useState('')
  const [input, setInput] = useState('')
  const [attachments, setAttachments] = useState<AIAttachment[]>([])
  const [bridgeAttachments, setBridgeAttachments] = useState<BridgeFileDraft[]>([])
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
  const [memory, setMemory] = useState('')
  const [memorySaved, setMemorySaved] = useState(false)
  const [memoryBusy, setMemoryBusy] = useState(false)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const [loadError, setLoadError] = useState('')
  const [loading, setLoading] = useState(true)
  const [imports, setImports] = useState<AIImportedThread[]>([])
  const [importSelected, setImportSelected] = useState('')
  const [importHistory, setImportHistory] = useState<AIImportedThread | null>(null)
  const [originImportID, setOriginImportID] = useState('')
  const [importBusy, setImportBusy] = useState(false)
  const [importError, setImportError] = useState('')
  const [bridge, setBridge] = useState<AIBridge | null>(null)
  const [bridgeReadFailed, setBridgeReadFailed] = useState(false)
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
  const importFile = useRef<HTMLInputElement>(null)
  const importRequest = useRef<AbortController | null>(null)
  const memoryDialog = useRef<HTMLDialogElement>(null)
  const codeDialog = useRef<HTMLDialogElement>(null)
  const [codeOpen, setCodeOpen] = useState(false)
  const historyDialog = useRef<HTMLDialogElement>(null)
  const alive = useRef(true)
  const activeRequest = useRef<AbortController | null>(null)
  const bottom = useRef<HTMLDivElement>(null)
  const messagesPane = useRef<HTMLDivElement>(null)
  const composing = useRef(false)
  const request = useRef<{ id: string; conversation: string; content: string; contextMode: AIContextMode; modelKey: AIModelKey; importID: string; attachments: AIAttachment[] } | null>(null)
  const localThreadID = importSelected || originImportID
  const originalMode = localContinuation && Boolean(localThreadID)
  const activeHistoryID = originalMode ? localThreadID : importSelected
  const bridgeReady = Boolean(bridge?.device_id && bridge.thread_ids.includes(localThreadID))
  const bridgeFilesEnabled = admin?.profile.role === 0 && overview?.private_knowledge_enabled === true && bridge?.files_enabled === true
  const bridgeFileHint = admin?.profile.role !== 0 ? '只有超管可以发送文件到电脑。' : bridge?.files_enabled === false ? '电脑同步需要更新后才能发送文件。' : '电脑接续暂时只支持文字，请使用网页聊天发送附件。'
  const bridgeFilesWaiting = bridgeAttachments.length > 0 || Boolean(bridge?.jobs.some(job => job.thread_id === localThreadID && job.attachments?.length && ['queued', 'claimed', 'running'].includes(job.status)))
  const bridgeStatus = bridgeReadFailed ? '暂时无法读取电脑连接，请稍后重试。' : !bridge?.device_id ? '请先连接电脑，消息才能发送到 Codex 原聊天。' : !bridgeReady ? '这段原聊天尚未由电脑同步，请等待同步完成。' : bridge.online ? '消息将交给电脑里的 Codex，可按需求修改项目。' : bridgeFilesWaiting ? '电脑离线，带附件的消息将排队等待电脑处理。' : '电脑离线，将由服务器回复，使用最近同步的项目资料。'
  const waiting = originalMode ? Boolean(bridge?.jobs.some(job => job.thread_id === localThreadID && job.executor === 'api' && ['queued', 'claimed', 'running'].includes(job.status))) : (conversation?.messages?.some(message => message.status === 'pending') || false)
  const desktopJobs = originalMode ? bridge?.jobs.filter(job => job.thread_id === localThreadID && !('executor' in job && job.executor === 'api')) || [] : []
  const pendingDesktopJobs = desktopJobs.filter(job => ['queued', 'claimed', 'running'].includes(job.status)).reverse()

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
    try {
      const value = await aiApi.overview(signal)
      if (signal?.aborted || !alive.current) return
      setOverview(value); setMemory(value.memory)
    } catch (cause) { if (!signal?.aborted && alive.current) setLoadError(errorMessage(cause)) }
    finally { if (!signal?.aborted && alive.current) setLoading(false) }
  }, [])

  useEffect(() => {
    alive.current = true
    const abort = new AbortController(); void load(abort.signal)
    return () => { alive.current = false; abort.abort(); activeRequest.current?.abort(); importRequest.current?.abort() }
  }, [load])

  useEffect(() => {
    if (!overview?.private_knowledge_enabled) { setImports([]); setImportSelected(''); setImportHistory(null); return }
    const abort = new AbortController()
    void aiApi.imports(abort.signal).then(value => { if (!abort.signal.aborted) setImports(value) }).catch(cause => { if (!abort.signal.aborted) setImportError(errorMessage(cause)) })
    return () => abort.abort()
  }, [overview?.private_knowledge_enabled])

  const refreshBridge = useCallback(async () => {
    const value = await aiApi.bridge()
    if (alive.current) { setBridge(value); setBridgeReadFailed(false) }
  }, [])

  useEffect(() => {
    if (!overview?.private_knowledge_enabled) { setBridge(null); setLocalContinuation(false); return }
    const abort = new AbortController(); let timer: ReturnType<typeof setTimeout>
    async function poll() {
      // 目录与电脑能力分别更新，一侧失败不丢弃另一侧已经返回的结果。
      await Promise.allSettled([
        aiApi.bridge(abort.signal).then(device => {
          if (!abort.signal.aborted) { setBridge(device); setBridgeReadFailed(false) }
        }, () => {
          if (!abort.signal.aborted) { setBridge(current => current ? { ...current, online: false } : null); setBridgeReadFailed(true) }
        }),
        aiApi.imports(abort.signal).then(histories => {
          if (!abort.signal.aborted) setImports(histories)
        }, cause => {
          if (!abort.signal.aborted) setImportError(errorMessage(cause))
        }),
      ])
      if (!abort.signal.aborted) timer = setTimeout(() => { void poll() }, 5000)
    }
    void poll()
    return () => { abort.abort(); clearTimeout(timer) }
  }, [overview?.private_knowledge_enabled])

  useEffect(() => {
    if (!activeHistoryID || importBusy) return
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
  }, [activeHistoryID, importBusy])

  async function readImport(id: string, before = 0) {
    if (sending || importBusy || olderLoading.current || attachmentLock.current || !overview?.private_knowledge_enabled) return
    if (before) olderLoading.current = true
    if (!before) { setAttachments([]); setBridgeAttachments([]); setLocalContinuation(true); setOriginImportID(''); setError(''); bridgeRequest.current = null }
    importRequest.current?.abort()
    const abort = new AbortController(); importRequest.current = abort
    setImportBusy(true); setImportError('')
    if (!before) { followLatest.current = true; setSelected(''); setConversation(null); setImportSelected(id); setImportHistory(null); setContextMode('project'); setMemory(overview?.project_memory || ''); request.current = null; historyDialog.current?.close() }
    try {
      const value = await aiApi.imported(id, before, abort.signal)
      if (!alive.current || abort.signal.aborted) return
      if (before && messagesPane.current) olderScroll.current = { height: messagesPane.current.scrollHeight, top: messagesPane.current.scrollTop }
      setImportHistory(current => before && current?.id === id ? { ...value, messages: [...(value.messages || []), ...(current.messages || [])] } : value)
    } catch (cause) { if (alive.current && !abort.signal.aborted) setImportError(errorMessage(cause)) }
    finally { olderLoading.current = false; if (alive.current && !abort.signal.aborted) setImportBusy(false) }
  }

  async function uploadImports(file?: File) {
    if (!file || importBusy || !overview?.private_knowledge_enabled) return
    setImportBusy(true); setImportError('')
    const abort = new AbortController(); importRequest.current = abort
    try {
      if (file.size > 50 * 1024 * 1024) throw new Error(t('同步文件过大，请分批导出。'))
      const data: unknown = JSON.parse(await file.text())
      const bundle = data as { version?: number; threads?: AISyncImport[] }
      if (!bundle || bundle.version !== 1 || !Array.isArray(bundle.threads) || !bundle.threads.length || bundle.threads.length > 200) throw new Error(t('请选择本地同步工具导出的 JSON 文件。'))
      for (const thread of bundle.threads) {
        if (!alive.current || abort.signal.aborted) return
        await aiApi.syncImport(thread, abort.signal)
      }
      const values = await aiApi.imports(abort.signal)
      if (alive.current && !abort.signal.aborted) setImports(values)
    } catch (cause) { if (alive.current && !abort.signal.aborted) setImportError(errorMessage(cause)) }
    finally { if (alive.current && !abort.signal.aborted) setImportBusy(false); if (importFile.current) importFile.current.value = '' }
  }

  useEffect(() => {
    if (!selected || originalMode) { setConversation(null); return }
    const abort = new AbortController(); let timer: ReturnType<typeof setTimeout> | undefined
    async function poll() {
      try {
        const value = await aiApi.conversation(selected, abort.signal)
        if (abort.signal.aborted) return
        setConversation(value); setModelKey(value.model_key || 'default'); setError('')
        if (value.messages?.some(message => message.status === 'pending')) timer = setTimeout(() => { void poll() }, 2000)
        else {
          const latest = await aiApi.overview(abort.signal)
          if (!abort.signal.aborted) setOverview(latest)
        }
      } catch (cause) { if (!abort.signal.aborted) { setError(errorMessage(cause)); timer = setTimeout(() => { void poll() }, 5000) } }
    }
    void poll()
    return () => { abort.abort(); if (timer) clearTimeout(timer) }
  }, [selected, sending, originalMode])

  const visibleMessages = useMemo(() => {
    const history = activeHistoryID ? importHistory?.id === activeHistoryID ? importHistory.messages : undefined : conversation?.messages
    if (!originalMode) return history
    return mergeOriginalBridgeMessages(history, bridge?.jobs.filter(job => job.thread_id === localThreadID) || [], acceptedBridgeRequests.current)
  }, [activeHistoryID, importHistory, conversation?.messages, originalMode, bridge?.jobs, localThreadID])
  const extraMessageCount = originalMode ? Math.max(0, (visibleMessages?.length || 0) - (importHistory?.messages?.length || 0)) : 0

  function attachmentLoaded() {
    if (followLatest.current && messagesPane.current) messagesPane.current.scrollTop = messagesPane.current.scrollHeight
    updateScroll()
  }

  function updateScroll() {
    const pane = messagesPane.current
    if (!pane) return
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
    if (!pane || followLatest.current || pane.scrollTop > 24 || pane.scrollHeight <= pane.clientHeight + 100 || !activeHistoryID || importHistory?.id !== activeHistoryID || !importHistory.next_before || olderLoading.current) return
    void readImport(activeHistoryID, importHistory.next_before)
  }

  function toggleReading() {
    const pane = messagesPane.current
    if (pane && !followLatest.current) olderScroll.current = { height: pane.scrollHeight, top: pane.scrollTop }
    resumeQuestion.current = readingMode
    setReadingMode(current => !current)
  }

  useLayoutEffect(() => {
    const pane = messagesPane.current
    if (!pane) return
    if (olderScroll.current) {
      pane.scrollTop = olderScroll.current.top + pane.scrollHeight - olderScroll.current.height
      olderScroll.current = null
    } else if (!visibleMessages?.length) pane.scrollTop = 0
    else if (followLatest.current) pane.scrollTop = pane.scrollHeight
    updateScroll()
  }, [visibleMessages, waiting, originalMode ? bridge?.jobs : null, readingMode])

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
    return () => observer.disconnect()
  }, [loading])

  function choose(id: string) { if (sending || importBusy || attachmentLock.current) return; setAttachments([]); setBridgeAttachments([]); followLatest.current = true; const item = overview?.conversations.find(value => value.id === id); const mode = item?.context_mode || contextMode; if (item) setModelKey(item.model_key || 'default'); setImportSelected(''); setImportHistory(null); setOriginImportID(item?.origin_import_id || ''); setLocalContinuation(Boolean(item?.origin_import_id)); setContextMode(mode); setMemory(mode === 'project' ? overview?.project_memory || '' : overview?.memory || ''); setSelected(id); setConversation(null); setError(''); setImportError(''); historyDialog.current?.close(); request.current = null; bridgeRequest.current = null }

  function changeModel(key: AIModelKey) {
    if (originalMode || sending || waiting || importBusy || attachmentLock.current || key === modelKey) return
    // 模型与会话固定绑定；切换后保留输入、附件和当前资料模式，开始新的网页对话。
    setSelected(''); setConversation(null); request.current = null; setModelKey(key)
    setImportSelected(''); setImportHistory(null); setOriginImportID(''); setLocalContinuation(false)
    bridgeRequest.current = null; setError(''); setImportError(''); followLatest.current = true
  }

  function startInterview() {
    if (sending || waiting || importBusy || attachmentLock.current || input.trim() || attachments.length || bridgeAttachments.length) return
    changeContext('project')
    setInput(t('请根据 yia-blog 源码和面试资料进行 Go 后端模拟面试。每次只问一道题，等我回答后指出正确点与遗漏，结合文件和函数解释，再追问。先从项目请求流程开始；资料不足时明确说明，不要假设我已掌握。'))
    questionField.current?.focus()
  }

  function continueImport() {
    if (!localThreadID || importBusy || sending || attachmentLock.current) return
    if (bridgeAttachments.length) { setError(t('发送或移除附件后再切换聊天模式。')); return }
    setAttachments([])
    setOriginImportID(localThreadID); setImportSelected(''); setLocalContinuation(false)
    // 只切换查看路线，保留可能已入队但丢失回执的原聊天请求编号。
    setConversation(null); request.current = null; setContextMode('project')
    setMemory(overview?.project_memory || ''); setError(''); setImportError(''); document.getElementById('ai-question')?.focus()
  }

  function continueOriginal() {
    if (!localThreadID || importBusy || sending || attachmentLock.current || attachments.length) return
    setLocalContinuation(true); request.current = null
    setError(''); setImportError(''); followLatest.current = true; document.getElementById('ai-question')?.focus()
  }

  function changeContext(mode: AIContextMode) {
    if (sending || waiting || importBusy || attachmentLock.current) return
    setAttachments([])
    setBridgeAttachments([])
    // 每段对话使用固定模式，切换后开始新对话，不继承私人历史。
    setSelected(''); setConversation(null); request.current = null; setContextMode(mode)
    setImportSelected(''); setImportHistory(null); setOriginImportID('')
    setLocalContinuation(false); bridgeRequest.current = null; setImportError('')
    setMemory(mode === 'project' ? overview?.project_memory || '' : overview?.memory || '')
    setMemorySaved(false); setError('')
  }

  async function send(event: FormEvent) {
    event.preventDefault()
    const content = input.trim()
    if ((!content && !attachments.length && !bridgeAttachments.length) || sending || waiting || importBusy || attachmentLock.current || (!originalMode && !modelAvailable) || (activeHistoryID && importHistory?.id !== activeHistoryID)) return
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
          drafts = drafts.map(value => previousRequest.attachmentIds.includes(value.id) ? { id: crypto.randomUUID(), file: value.file } : value)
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
          const uploaded = verifyBridgeAttachment(await aiApi.uploadBridgeAttachment(draft.id, localThreadID, draft.file, abort.signal), draft)
          if (!alive.current || abort.signal.aborted) return
          setBridgeAttachments(current => current.map(value => value.id === draft.id ? { ...value, uploaded } : value))
        }
        setBridgeUploading(false)
        if (!alive.current || abort.signal.aborted) return
        const job = await aiApi.sendBridge(pendingRequest.id, localThreadID, content, abort.signal, attachmentIds)
        if (!alive.current || abort.signal.aborted) return
        if (attachmentIds.length) acceptedBridgeRequests.current.add(job.id)
        setBridge(current => current ? { ...current, jobs: [...current.jobs.filter(value => value.id !== job.id), job] } : current)
        setInput(''); setBridgeAttachments([]); bridgeRequest.current = null; followLatest.current = true
        // 任务已接受；状态刷新失败不能提示发送失败，避免用户重复发送。
        try { await refreshBridge() } catch { if (alive.current) { setBridgeReadFailed(true); setBridge(current => current ? { ...current, online: false } : null) } }
      } catch (cause) { if (alive.current && !abort.signal.aborted) setError(errorMessage(cause)) }
      finally { attachmentLock.current = false; if (alive.current) { setSending(false); setBridgeUploading(false) } }
      return
    }
    setSending(true); setError('')
    const importID = importSelected || originImportID
    const mode = importID ? 'project' : contextMode
    const id = selected || (request.current?.content === content ? request.current.conversation : crypto.randomUUID())
    if (!request.current || request.current.content !== content || request.current.conversation !== id || request.current.contextMode !== mode || request.current.modelKey !== modelKey || request.current.importID !== importID || request.current.attachments !== attachments) request.current = { id: crypto.randomUUID(), conversation: id, content, contextMode: mode, modelKey, importID, attachments }
    const abort = new AbortController(); activeRequest.current = abort
    try {
      const value = await aiApi.send(id, request.current.id, content, abort.signal, mode, importID || undefined, attachments.length ? attachments : undefined, modelKey)
      if (!alive.current) return
      followLatest.current = true; setInput(''); setAttachments([]); setImportSelected(''); setImportHistory(null); setOriginImportID(importID); setContextMode(mode); setConversation(value); setSelected(id); request.current = null
      const latest = await aiApi.overview(abort.signal)
      if (alive.current) setOverview(latest)
    } catch (cause) { if (alive.current && !abort.signal.aborted) setError(errorMessage(cause)) }
    finally { if (alive.current) setSending(false) }
  }

  async function addAttachments(files: FileList | null) {
    if (originalMode && !bridgeFilesEnabled) { setError(t(bridgeFileHint)); return }
    if (!files?.length || sending || waiting || importBusy || attachmentLock.current) return
    if (originalMode) {
      if (bridgeAttachments.length + files.length > 3) { setError(t('每次最多添加 3 个附件。')); return }
      try { const prepared = Array.from(files).map(prepareBridgeAttachment); setBridgeAttachments(current => [...current, ...prepared]); setError('') }
      catch (cause) { setError(t(errorMessage(cause))) }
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

  function selectFiles(camera = false) {
    if (attachmentMenu.current) attachmentMenu.current.open = false
    if (sending || waiting || importBusy || attachmentBusy || attachmentLock.current) { setError(t(attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : '正在回答…')); return }
    if (originalMode && !bridgeFilesEnabled) { setError(t(bridgeFileHint)); return }
    const picker = camera ? cameraFile.current : attachmentFile.current
    if (picker) { picker.value = ''; picker.click() }
  }

  async function saveMemory(value = memory) {
    if (memoryBusy || [...value].length > 4000) return
    setMemoryBusy(true); setMemorySaved(false); setError('')
    try { await aiApi.memory(value, undefined, contextMode); if (alive.current) { setMemory(value); setMemorySaved(true); setOverview(current => current ? { ...current, [contextMode === 'project' ? 'project_memory' : 'memory']: value } : current) } }
    catch (cause) { if (alive.current) setError(errorMessage(cause)) }
    finally { if (alive.current) setMemoryBusy(false) }
  }

  function rememberConclusion() {
    const last = [...(conversation?.messages || [])].reverse().find(message => message.role === 'assistant' && message.status === 'completed')
    if (!last) return
    const value = `${memory.trim()}\n\n${conversation?.title || ''}\n${last.content}`.trim()
    memoryDialog.current?.showModal()
    if ([...value].length > 4000) { setError(t('记忆空间不足，请先整理记忆，或让 AI 总结成更短的结论。')); return }
    void saveMemory(value)
  }

  async function remove() {
    if (!selected || waiting || sending) return
    if (!window.confirm(t('删除此对话？长期记忆会保留。'))) return
    try { await aiApi.remove(selected); if (alive.current) { choose(''); setOverview(await aiApi.overview()) } }
    catch (cause) { if (alive.current) setError(errorMessage(cause)) }
  }

  const lastAnswer = [...(conversation?.messages || [])].reverse().find(message => message.role === 'assistant' && message.status === 'completed')
  const privateKnowledge = overview?.private_knowledge_enabled === true && contextMode === 'project'
  const modelOptions = overview?.models || [{ id: 'default' as const, name: overview?.model || 'yia-blog', model: overview?.model || '' }]
  const activeModel = modelOptions.find(option => option.id === modelKey)
  const modelAvailable = Boolean(activeModel)
  const modelLabel = activeModel?.name || t('当前模型未启用')
  const prompts = privateKnowledge ? [
    { icon: 'book', title: '练习面试', question: '按照资料里的学习进度，继续问我一道面试题。' },
    { icon: 'code', title: '理解项目', question: '结合我的项目，解释 JWT 为什么需要 token_version。' },
    { icon: 'activity', title: '排查问题', question: '帮我分析博客首次访问慢的原因，给出修改方案。' },
  ] as const : [
    { icon: 'book', title: '练习面试', question: '请问我一道 Go 后端面试题，等我回答后再点评。' },
    { icon: 'code', title: '理解代码', question: '解释 JWT 与 token_version 的用途，给出一个简单例子。' },
    { icon: 'activity', title: '排查问题', question: '我会提供遇到的问题，请帮我分析原因和排查步骤。' },
  ] as const
  const history = overview && <>
    <div className="ai-project-card"><span className="ai-project-mark">Y<span>.</span></span><div><strong>{privateKnowledge ? 'yia-blog' : t('通用聊天')}</strong><small>{t(privateKnowledge ? '项目与面试资料' : '独立对话与记忆')}</small></div></div>
    <button type="button" className="ai-new-thread" disabled={sending} onClick={() => choose('')}><UiIcon name="plus" size={17} />{t('新建对话')}</button>
    <p className="ai-rail-label">{t('历史对话')}</p>
    <nav className="ai-conversation-list" aria-label={t('历史对话')}>
      {overview.conversations.map(item => <button type="button" key={item.id} disabled={sending} aria-current={selected === item.id ? 'true' : undefined} onClick={() => choose(item.id)}><UiIcon name="comment" size={15} /><span><strong>{item.title}</strong><small>{new Date(item.update_at).toLocaleDateString()}</small></span></button>)}
      {!overview.conversations.length && <p className="ai-rail-empty">{t('你的对话会保存在这里。')}</p>}
    </nav>
    {overview.private_knowledge_enabled && <div className="ai-import-rail">
      <p className="ai-rail-label">{t('本地 Codex 历史')}</p>
      <button type="button" className="ai-tool-button" disabled={importBusy} onClick={() => importFile.current?.click()}><UiIcon name="folder" size={14} />{t(importBusy ? '正在同步…' : '同步本地历史')}</button>
      <nav className="ai-conversation-list" aria-label={t('本地 Codex 历史')}>{imports.map(item => <button type="button" key={item.id} disabled={sending || importBusy} aria-current={importSelected === item.id ? 'true' : undefined} onClick={() => { void readImport(item.id) }}><UiIcon name="comment" size={15} /><span><strong>{item.title}</strong><small>{new Date(item.updated_at).toLocaleDateString()}</small></span></button>)}</nav>
      <p className="small-help">{t('仅超管可同步和读取；只包含 yia-blog / yia-project。')}</p>
      {importError && <p className="form-error" role="alert">{importError}</p>}
    </div>}
    <div className="ai-rail-footer"><span><i className="ai-status-dot" />{originalMode ? t('Codex 原聊天') : privateKnowledge ? t('已关联 {count} 份资料', { count: overview.knowledge_documents }) : t('通用聊天 · 未关联站主私有资料')}</span><small>{t(originalMode ? '电脑在线时接续原聊天，离线时由服务器回复。' : '对话自动保存，可以跨设备继续。')}</small></div>
  </>

  return <section className="ai-page" data-reading={readingMode ? 'true' : undefined} aria-labelledby="ai-title">
    <header className="ai-heading">
      <div className="ai-heading-title"><button type="button" className="icon-button ai-mobile-history" aria-label={t('历史对话')} onClick={() => historyDialog.current?.showModal()} disabled={!overview}><UiIcon name="clock" size={18} /></button><h1 id="ai-title">{t('AI 助手')}<span className="accent-dot">.</span></h1><span className="ai-model">{originalMode ? t('Codex 原聊天') : modelLabel}</span></div>
      <div className="ai-heading-actions">
        {overview?.private_knowledge_enabled && <AIBridgePanel value={bridge} refresh={refreshBridge} jobs={desktopJobs} />}
        {overview?.private_knowledge_enabled && <button type="button" className="ai-tool-button ai-heading-optional" aria-label={t('代码任务')} onClick={() => { setCodeOpen(true); codeDialog.current?.showModal() }}><UiIcon name="code" size={16} /><span>{t('代码任务')}</span></button>}
        <button type="button" className="ai-tool-button ai-heading-optional" aria-label={t('长期记忆')} disabled={!overview} onClick={() => memoryDialog.current?.showModal()}><UiIcon name="book" size={16} /><span>{t('长期记忆')}</span></button>
        <Link className="ai-tool-button ai-return ai-heading-optional" to="/admin/articles" aria-label={t('返回管理')}><UiIcon name="back" size={16} /><span>{t('返回管理')}</span></Link>
        <details className="ai-mobile-tools" onKeyDown={event => { if (event.key === 'Escape') { event.currentTarget.open = false; event.currentTarget.querySelector('summary')?.focus() } }}>
          <summary aria-label={t('聊天工具')}><UiIcon name="grip" size={18} /></summary>
          <div className="ai-mobile-tool-menu">
            {overview?.private_knowledge_enabled && <button type="button" onClick={event => { event.currentTarget.closest('details')?.removeAttribute('open'); setCodeOpen(true); codeDialog.current?.showModal() }}><UiIcon name="code" size={16} />{t('代码任务')}</button>}
            <button type="button" disabled={!overview} onClick={event => { event.currentTarget.closest('details')?.removeAttribute('open'); memoryDialog.current?.showModal() }}><UiIcon name="book" size={16} />{t('长期记忆')}</button>
            <Link to="/admin/articles" onClick={event => event.currentTarget.closest('details')?.removeAttribute('open')}><UiIcon name="back" size={16} />{t('返回管理')}</Link>
          </div>
        </details>
      </div>
    </header>
      {loading ? <StatePanel kind="loading" title={t('正在读取对话…')} /> : loadError ? <StatePanel kind="error" message={loadError} onRetry={() => { void load() }} /> : overview && <>
        <div className="ai-layout">
          {overview.private_knowledge_enabled && <input ref={importFile} type="file" accept=".json,application/json" hidden aria-label={t('同步本地历史')} onChange={event => { void uploadImports(event.target.files?.[0]) }} />}
          <aside className="ai-sidebar">{history}</aside>
          <div className="ai-chat">
            <div className="ai-context-switch" aria-label={t('对话资料模式')}><button type="button" aria-pressed={contextMode === 'general'} disabled={sending || waiting || importBusy} onClick={() => changeContext('general')}>{t('通用聊天')}</button>{overview.private_knowledge_enabled && <button type="button" aria-pressed={contextMode === 'project'} disabled={sending || waiting || importBusy} onClick={() => changeContext('project')}><UiIcon name="folder" size={14} />{t('项目资料')}</button>}{!originalMode && (modelOptions.length > 1 || !modelAvailable) && <select className="ai-model-select" aria-label={t('选择模型')} title={t('切换模型会新建对话，保留项目记忆。')} value={modelKey} disabled={sending || waiting || importBusy || attachmentBusy} onChange={event => changeModel(event.target.value as AIModelKey)}>{!modelAvailable && <option value={modelKey} disabled>{t('当前模型未启用')}</option>}{modelOptions.map(option => <option key={option.id} value={option.id}>{option.name}</option>)}</select>}{overview.private_knowledge_enabled && !originalMode && <button type="button" className="ai-interview-start" onClick={startInterview} disabled={sending || waiting || importBusy || attachmentBusy || Boolean(input.trim()) || attachments.length > 0 || bridgeAttachments.length > 0}>{t('模拟面试')}</button>}<small>{t(originalMode ? '电脑在线时沿用原聊天；离线使用最近同步的资料。' : privateKnowledge ? '已开启项目资料；切换模式会新建对话。' : '不发送项目资料与项目记忆。')}</small></div>
            <div className="ai-chat-toolbar"><h2>{activeHistoryID ? importHistory?.id === activeHistoryID ? importHistory.title : t('本地 Codex 历史') : conversation?.title || t(originImportID ? '继续本地对话' : '新建对话')}</h2>{!originalMode && <span className="ai-quota">{t('今日 {used} / {limit}', { used: overview.used, limit: overview.daily_limit })}</span>}<button type="button" className="ai-tool-button ai-reading-toggle" aria-pressed={readingMode} aria-controls="ai-composer" onClick={toggleReading}><UiIcon name={readingMode ? 'comment' : 'book'} size={16} />{t(readingMode ? '继续提问' : '专注阅读')}</button>{selected && !originalMode && <button type="button" className="icon-button" aria-label={t('删除对话')} title={t('删除对话')} disabled={waiting || sending} onClick={() => { void remove() }}><UiIcon name="trash" size={16} /></button>}</div>
            <div className="ai-message-area"><div ref={messagesPane} className="ai-messages" onScroll={scrollMessages} aria-live="polite" aria-relevant="additions text">
              {!activeHistoryID && !conversation?.messages?.length && <div className="ai-empty"><div className="ai-empty-mark" aria-hidden="true">Y<span>.</span></div><p className="eyebrow">YIA-BLOG / YOUR WORKSPACE</p><h2>{t('今天想聊什么？')}</h2><p>{t('练一道面试题，或把项目里的一个问题讲清楚。')}</p><div className="ai-prompts">{prompts.map(prompt => <button type="button" key={prompt.title} onClick={() => { setInput(t(prompt.question)); document.getElementById('ai-question')?.focus() }}><UiIcon name={prompt.icon} size={19} /><strong>{t(prompt.title)}</strong><span>{t(prompt.question)}</span><UiIcon name="arrow" size={15} /></button>)}</div></div>}
              {localThreadID && <div className="ai-import-banner">
                <p>{t(originalMode ? 'Codex 原聊天 · 在线电脑接续，离线服务器回复' : '网页副本 · 不会同步到 Codex 原聊天')}</p>
                {activeHistoryID && importHistory?.id === activeHistoryID && <><small>{t('已显示 {shown} / {total} 条消息', { shown: (importHistory.messages?.length || 0) + extraMessageCount, total: importHistory.total_messages + extraMessageCount })}</small>{importHistory.next_before > 0 && <button type="button" className="ai-tool-button" disabled={importBusy} onClick={() => { void readImport(activeHistoryID, importHistory.next_before) }}>{t('加载更早消息')}</button>}</>}
                {originalMode ? <button type="button" className="ai-tool-button" disabled={importBusy || sending || (!selected && !importHistory)} onClick={continueImport}>{t(selected ? '查看网页副本' : '新建网页副本')}</button> : <button type="button" className="ai-tool-button" disabled={importBusy || sending || attachments.length > 0} onClick={continueOriginal}>{t('在 Codex 原聊天继续')}</button>}
                {originalMode && <p className="small-help">{t(bridgeStatus)}</p>}
                {activeHistoryID && !importHistory && !importError && <p className="small-help">{t('正在读取对话…')}</p>}
                {activeHistoryID && importError && <p className="form-error" role="alert">{importError}</p>}
              </div>}
              {visibleMessages?.map(message => <article className={`ai-message ai-message-${message.role}`} key={message.role === 'user' && message.client_request_id ? `bridge-user-${message.client_request_id}` : message.id}>
                <span className="ai-message-label">{message.role === 'assistant' && <span className="ai-author-mark" aria-hidden="true">Y.</span>}{t(message.role === 'user' ? '你' : message.id.startsWith('api-answer-') ? '服务器回复' : 'AI 助手')}</span>
                {!!message.attachments?.length && <div className="ai-message-attachments">{message.attachments.map((a, index) => attachmentImage(a) ? <figure key={index}><button type="button" aria-label={t('查看图片 {name}', { name: a.name })} onClick={() => { setImagePreview(a); imageDialog.current?.showModal() }}><img src={attachmentImage(a)} alt={a.name} loading="lazy" onLoad={attachmentLoaded} /></button><figcaption>{a.name}</figcaption></figure> : <details className="ai-text-attachment" key={index}><summary><UiIcon name="code" size={15} />{a.name}</summary><pre>{a.data}</pre></details>)}</div>}
                {message.status === 'pending' ? <p className="ai-waiting" role="status">{t(privateKnowledge ? '正在结合资料回答，离开页面后仍会继续…' : '正在回答，离开页面后仍会继续…')}</p> : message.role === 'user' || message.status === 'failed' ? <p className={message.status === 'failed' ? 'form-error' : ''}>{message.content}</p> : <div className="reading-content ai-answer" dangerouslySetInnerHTML={{ __html: renderAnswer(message.content) }} />}
                {!!message.bridge_attachments?.length && localThreadID && <AIBridgeMessageAttachments values={message.bridge_attachments} threadID={localThreadID} onLoad={attachmentLoaded} />}
                {!!message.sources?.length && <details className="ai-sources"><summary>{t('参考了 {count} 段资料', { count: message.sources.length })}</summary>{message.sources.map((source, index) => <details key={index}><summary>{source.path}:{source.line}<span>{t('资料更新于')} {new Date(source.updated_at).toLocaleString()}</span></summary><pre>{source.excerpt}</pre></details>)}</details>}
                {!activeHistoryID && message.id === lastAnswer?.id && <button type="button" className="ai-save-conclusion" disabled={waiting || sending || memoryBusy} onClick={rememberConclusion}><UiIcon name="plus" size={14} />{t('保存当前结论')}</button>}
              </article>)}{!!pendingDesktopJobs.length && <details className="ai-bridge-pending"><summary>{t('待电脑处理记录（{count}）', { count: pendingDesktopJobs.length })}</summary><ol>{pendingDesktopJobs.map(job => <li key={job.id}><p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(value => value.name).join(' · ')}</p>}<small>{t(({ queued: '等待电脑处理', claimed: '电脑已领取', running: '电脑正在回答', completed: '已同步原会话', failed: '任务未完成', uncertain: '执行状态待本机核对' } as const)[job.status])}</small>{job.message && <p>{job.message}</p>}</li>)}</ol></details>}<div ref={bottom} />
            </div>{showLatest && <button type="button" className="ai-jump-latest" aria-label={t('跳到最新消息')} title={t('跳到最新消息')} onClick={jumpToLatest}><UiIcon name="up" size={19} /><span>{t('最新消息')}</span></button>}</div>
            <form id="ai-composer" className="ai-composer" onSubmit={event => { void send(event) }} aria-busy={sending || waiting}>
              <div className="ai-input-box"><label className="sr-only" htmlFor="ai-question">{t('向 AI 提问')}</label>
                <input ref={attachmentFile} type="file" multiple accept={originalMode ? undefined : AI_FILE_ACCEPT} hidden aria-label={t('选择附件')} onChange={event => { void addAttachments(event.target.files) }} />
                <input ref={cameraFile} type="file" accept="image/*" capture="environment" hidden aria-label={t('拍照提问')} onChange={event => { void addAttachments(event.target.files) }} />
                {!!attachments.length && <div className="ai-attachment-drafts" aria-label={t('待发送附件')}>{attachments.map((a, index) => <div className="ai-attachment-draft" key={index}>{attachmentImage(a) ? <img src={attachmentImage(a)} alt={a.name} /> : <UiIcon name="code" size={23} />}<span title={a.name}>{a.name}<small>{t(a.media_type === 'text/plain' ? '文字文件' : '图片')}</small></span><button type="button" aria-label={t('移除附件 {name}', { name: a.name })} disabled={sending || waiting || attachmentBusy} onClick={() => setAttachments(current => current.filter((_, i) => i !== index))}><UiIcon name="close" size={14} /></button></div>)}</div>}
                {!!bridgeAttachments.length && <div className="ai-attachment-drafts" aria-label={t('待发送附件')}>{bridgeAttachments.map(value => <AIBridgeAttachmentDraft key={value.id} value={value} disabled={sending || waiting || attachmentBusy} onRemove={() => { if (!sending && !waiting && !importBusy && !attachmentLock.current) setBridgeAttachments(current => current.filter(draft => draft.id !== value.id)) }} />)}</div>}
                <textarea ref={questionField} id="ai-question" value={input} rows={1} maxLength={8000} placeholder={t(importSelected ? '接着这段对话提问…' : '输入问题…')} disabled={sending} onChange={event => setInput(event.target.value)} onCompositionStart={() => { composing.current = true }} onCompositionEnd={() => { composing.current = false }} onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !composing.current && !event.nativeEvent.isComposing && event.keyCode !== 229) { event.preventDefault(); event.currentTarget.form?.requestSubmit() } }} />
                <div className="ai-input-actions"><details ref={attachmentMenu} className="ai-attach-menu" onKeyDown={event => { if (event.key === 'Escape') { event.currentTarget.open = false; event.currentTarget.querySelector('summary')?.focus() } }}>
                  <summary aria-label={t('添加附件')} aria-disabled={sending || waiting || importBusy || attachmentBusy} onClick={event => { if (sending || waiting || importBusy || attachmentBusy || attachmentLock.current) { event.preventDefault(); setError(t(attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : '正在回答…')) } }}><UiIcon name="plus" size={19} /></summary>
                  <div className="ai-attach-options">{originalMode && !bridgeFilesEnabled ? <>
                    <small>{t(bridgeFileHint)}</small>
                    <small>{t('网页副本由网站模型回答，不会同步到 Codex 原聊天。')}</small>
                    <button type="button" disabled={sending || waiting || importBusy || attachmentBusy} onClick={() => { if (attachmentMenu.current) attachmentMenu.current.open = false; continueImport() }}><UiIcon name="comment" size={16} />{t('切换到网页副本')}</button>
                  </> : <><button type="button" onClick={() => selectFiles()}><UiIcon name="folder" size={16} />{t('照片或文件')}</button><button type="button" onClick={() => selectFiles(true)}><UiIcon name="eye" size={16} />{t('拍照提问')}</button><small>{t(originalMode ? '图片、文档与代码 · 最多 3 个，每个 5 MB' : '图片、文字与代码 · 最多 3 个')}</small></>}</div>
                </details><span>{bridgeUploading ? t('正在上传附件…') : attachmentBusy ? t('正在处理附件…') : originalMode ? t('Codex 原聊天') : localThreadID ? t('网页副本 · 项目资料') : modelLabel}</span><button type="submit" className="ai-send" aria-label={t(bridgeUploading ? '正在上传附件…' : sending || waiting ? '正在回答…' : '发送')} title={t(bridgeUploading ? '正在上传附件…' : sending || waiting ? '正在回答…' : '发送')} disabled={sending || waiting || importBusy || attachmentBusy || (!originalMode && !modelAvailable) || (Boolean(activeHistoryID) && importHistory?.id !== activeHistoryID) || (originalMode && !bridgeReady) || (!input.trim() && !attachments.length && !bridgeAttachments.length)}><UiIcon name="up" size={19} /></button></div>
              </div>
              <p className="ai-composer-hint ai-composer-shortcut">{t('回车发送，Shift + 回车换行。')}</p>
              {!!attachments.length && <p className="ai-composer-hint">{t('附件随对话保存，并发送给模型服务。')}</p>}
              {localThreadID && <p className="ai-composer-hint">{t(originalMode ? bridgeFilesWaiting ? '原文件随消息发送到电脑；电脑离线时会排队等待。' : '电脑在线可操作项目；离线 API 只回答，不会修改电脑文件。' : '网页副本由网站模型回答，不会同步到 Codex 原聊天。')}</p>}
              {error && <p className="form-error" role="alert">{error}</p>}
            </form>
          </div>
        </div>
        <dialog ref={historyDialog} className="ai-history-dialog" aria-label={t('历史对话')}><button type="button" className="icon-button ai-dialog-close" aria-label={t('关闭历史对话')} onClick={() => historyDialog.current?.close()}><UiIcon name="close" size={18} /></button>{history}</dialog>
        <dialog ref={imageDialog} className="ai-memory ai-image-preview" aria-label={t('查看附件图片')} onClose={() => setImagePreview(null)}><header><strong>{imagePreview?.name}</strong><button type="button" className="icon-button" aria-label={t('关闭图片')} onClick={() => imageDialog.current?.close()}><UiIcon name="close" size={18} /></button></header>{imagePreview && <img src={attachmentImage(imagePreview)} alt={imagePreview.name} />}</dialog>
        <dialog ref={memoryDialog} className="ai-memory" aria-labelledby="ai-memory-title">
          <header><div><p className="eyebrow">YIA-BLOG / MEMORY</p><h2 id="ai-memory-title">{t('长期记忆与学习进度')}</h2></div><button type="button" className="icon-button" aria-label={t('关闭记忆面板')} onClick={() => memoryDialog.current?.close()}><UiIcon name="close" size={18} /></button></header>
          <p className="small-help">{t('写下你希望持续记住的背景、薄弱点和当前进度。保存后，新对话和其他设备都会使用。')}</p><label className="sr-only" htmlFor="ai-memory">{t('长期记忆')}</label><textarea id="ai-memory" value={memory} rows={8} maxLength={8000} onChange={event => { setMemory(event.target.value); setMemorySaved(false) }} />
          <div className="ai-memory-actions"><span>{[...memory].length} / 4000</span>{memorySaved && <span className="ai-memory-saved" role="status">{t('记忆已保存。')}</span>}<button type="button" className="button primary small" disabled={memoryBusy || [...memory].length > 4000} onClick={() => { void saveMemory() }}>{t(memoryBusy ? '正在保存…' : '保存记忆')}</button></div>
          {error && <p className="form-error" role="alert">{error}</p>}<p className="ai-privacy small-help">{t(privateKnowledge ? '相关资料片段会发送给模型服务。' : '仅发送你的提问、对话和记忆给模型服务。')}</p>
        </dialog>
        {overview.private_knowledge_enabled && <dialog ref={codeDialog} className="ai-memory ai-code-dialog" aria-labelledby="ai-code-title" onClose={() => setCodeOpen(false)}><header><h2 id="ai-code-title">{t('代码任务')}</h2><button type="button" className="icon-button" aria-label={t('关闭代码任务')} onClick={() => codeDialog.current?.close()}><UiIcon name="close" size={18} /></button></header>{codeOpen && <AICodePanel contextMode={contextMode} />}</dialog>}
      </>}
  </section>
}
