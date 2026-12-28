import '../i18n/ai'
import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import type { AIModelKey, AIModelOption } from '../api/ai'
import { aiProjectLinkApi, createProjectInput, subscribeProjectLinkEvents, type ProjectApproval, type ProjectDetail, type ProjectEvent, type ProjectHandoff, type ProjectInput, type ProjectLink, type TriggerReason } from '../api/aiProjectLink'
import { errorMessage } from '../api/http'
import { useI18n } from '../i18n'
import { useAIWorkspaceLayout } from './AIWorkspaceLayoutContext'
import useMediaQuery from '../hooks/useMediaQuery'
import AIWorkspaceNavigation from './AIWorkspaceNavigation'
import { getElementTopInPane } from '../lib/aiOutline'
import AIChatNavigator from './AIChatNavigator'
import AIAnswerContent from './AIAnswerContent'
import AIMessageActions from './AIMessageActions'
import UiIcon from './UiIcon'
import './ai-project-link.css'
import useAILatestButton from '../hooks/useAILatestButton'
import { aiStudyId, isAIStudySaveKeyword } from '../lib/aiStudy'
import useAIProjectInputDraft, { clearProjectInputDrafts } from '../hooks/useAIProjectInputDraft'
import AIStudyStatus from './AIStudyStatus'
import AIActionHint from './AIActionHint'
import AIModelPicker from './AIModelPicker'
import AIAnswerStyleToggle from './AIAnswerStyleToggle'

const ENGINE_LABELS: Record<ProjectLink['engine'], string> = { sol: 'Sol', cc: 'CC', neon: 'Neon' }
const PROJECT_DETAIL_CACHE_MAX = 20
let cachedTokenScope = ''
const projectDetailCache = new Map<string, ProjectDetail>()

function syncProjectCacheScope(token: string) {
  if (!token || cachedTokenScope !== token) {
    projectDetailCache.clear()
    cachedTokenScope = token
  }
}

function readCachedProjectDetail(token: string, linkId: string): ProjectDetail | null {
  syncProjectCacheScope(token)
  if (!token || !linkId) return null
  return projectDetailCache.get(linkId) ?? null
}

function writeCachedProjectDetail(token: string, detail: ProjectDetail) {
  syncProjectCacheScope(token)
  if (!token || !detail.link.link_id) return
  projectDetailCache.delete(detail.link.link_id)
  projectDetailCache.set(detail.link.link_id, detail)
  if (projectDetailCache.size > PROJECT_DETAIL_CACHE_MAX) {
    const oldest = projectDetailCache.keys().next().value
    if (oldest) projectDetailCache.delete(oldest)
  }
}

export function clearProjectDetailCache() {
  projectDetailCache.clear()
  cachedTokenScope = ''
  clearProjectInputDrafts()
}

export function projectLinkEngineLabel(engine: ProjectLink['engine']): string {
  return ENGINE_LABELS[engine] || engine
}

export function projectLinkStateLabel(link: ProjectLink): string {
  if (!link.enabled) return '已关闭'
  return link.online ? '在线' : '离线'
}

export interface AIProjectLinkChatProps {
  linkId: string
  adminToken?: string
  initialLink?: ProjectLink | null
  readingMode?: boolean
  onToggleReading?: () => void
  onContinueCloud?: (draft?: string, model?: AIModelKey) => void | Promise<void>
  modelOptions?: AIModelOption[]
  cloudBusy?: boolean
  cloudError?: string
  onToggleHistory?: () => void
  onToggleFocus?: () => void
  onDeleted?: (linkId: string) => void
  onLink?: (link: ProjectLink) => void
}

export default function AIProjectLinkChat({ linkId, adminToken = '', initialLink, readingMode = false, onToggleReading, onContinueCloud, modelOptions = [], cloudBusy = false, cloudError = '', onToggleHistory, onToggleFocus, onDeleted, onLink }: AIProjectLinkChatProps) {
  const { t } = useI18n()
  const [detail, setDetail] = useState<ProjectDetail | null>(() => readCachedProjectDetail(adminToken, linkId))
  const [approvals, setApprovals] = useState<Record<string, ProjectApproval>>({})
  const [streams, setStreams] = useState<Record<string, string>>({})
  const [tools, setTools] = useState<ProjectEvent[]>([])
  const [handoff, setHandoff] = useState<Partial<ProjectHandoff> | null>(null)
  const [controlsOpen, setControlsOpen] = useState(false)
  const layout = useAIWorkspaceLayout()
  const isMobile = useMediaQuery('(max-width: 760px)')
  const navigationSlot = useRef<HTMLDivElement>(null)
  const { content, setContent, pending } = useAIProjectInputDraft(adminToken, linkId)
  const [error, setError] = useState('')
  const [streamError, setStreamError] = useState('')
  const [connected, setConnected] = useState(false)
  const [busy, setBusy] = useState(false)
  const [clock, setClock] = useState(Date.now())
  const [retry, setRetry] = useState(0)
  const [reason, setReason] = useState<TriggerReason>('user_manual')
  const [target, setTarget] = useState('')
  const operationLock = useRef(false)
  const abort = useRef<AbortController | null>(null)
  const revision = useRef(0)
  const epoch = useRef(0)
  const composing = useRef(false)
  const scrollIntent = useRef<'bottom' | 'pin-question' | 'manual'>('bottom')
  const lastProgrammaticTop = useRef<number | null>(null)
  const messagesPane = useRef<HTMLDivElement>(null)
  const { showLatest, resetLatest, updateLatest, markUserScroll, markScrollKey, markScrollbarScroll } = useAILatestButton(messagesPane, linkId + ':' + adminToken)
  const messageContent = useRef<HTMLDivElement>(null)
  const chatProgress = useRef<HTMLDivElement>(null)
  const questionField = useRef<HTMLTextAreaElement>(null)
  const onLinkRef = useRef(onLink); onLinkRef.current = onLink

  useEffect(() => { if (detail) { writeCachedProjectDetail(adminToken, detail); onLinkRef.current?.(detail.link) } }, [detail, adminToken])

  const refresh = async (signal: AbortSignal) => {
    const version = ++revision.current
    try {
      const result = await aiProjectLinkApi.detail(linkId, signal)
      if (signal.aborted || version !== revision.current || result.link.link_id !== linkId || result.link.switch_epoch < epoch.current) return
      epoch.current = result.link.switch_epoch
      setDetail(current => ({
        ...result,
        link: current && Date.parse(current.link.updated_at) > Date.parse(result.link.updated_at) ? current.link : result.link,
        inputs: result.inputs.map(input => {
          const previous = current?.inputs.find(item => item.request_id === input.request_id)
          return previous?.reviewed_at && !input.reviewed_at ? { ...input, reviewed_at: previous.reviewed_at } : input
        }),
      }))
      setHandoff(current => {
        const latest = [...result.handoffs].sort((a, b) => Date.parse(b.updated_at) - Date.parse(a.updated_at))[0]
        if (!latest) return current
        return current?.updated_at && Date.parse(current.updated_at) > Date.parse(latest.updated_at) ? current : latest
      })
    } catch (cause) { if (!signal.aborted && version === revision.current) setError(errorMessage(cause)) }
  }

  useEffect(() => {
    const controller = new AbortController(); abort.current = controller
    setConnected(false); setStreamError('')
    void refresh(controller.signal)
    void subscribeProjectLinkEvents(linkId, {
      snapshot: snapshot => {
        if (controller.signal.aborted) return
        if (snapshot.link.switch_epoch < epoch.current) return
        epoch.current = snapshot.link.switch_epoch
        setConnected(true)
        setDetail(current => current ? { ...current, link: snapshot.link } : current)
        setApprovals(current => {
          const next = { ...current }
          for (const approval of Object.values(next)) if (approval.status === 'pending' && !snapshot.pending_approvals.some(item => item.approval_id === approval.approval_id)) next[approval.approval_id] = { ...approval, status: 'expired' }
          for (const approval of snapshot.pending_approvals) if (next[approval.approval_id]?.status !== 'resolved') next[approval.approval_id] = approval
          return next
        })
      },
      event: event => {
        if (controller.signal.aborted || event.switch_epoch < epoch.current) return
        epoch.current = event.switch_epoch
        if (event.type === 'stream_delta' && event.request_id) setStreams(current => ({ ...current, [event.request_id!]: ((current[event.request_id!] || '') + (event.delta || '')).slice(-120000) }))
        if (event.type === 'tool_event') setTools(current => [...current.slice(-99), event])
        if (event.type === 'approval_request' && event.approval_id) setApprovals(current => {
          if (current[event.approval_id!]?.status === 'resolved') return current
          return { ...current, [event.approval_id!]: { approval_id: event.approval_id!, request_id: event.request_id || '', link_id: linkId, switch_epoch: event.switch_epoch, tool_name: event.tool_name || '', tool_summary: event.tool_summary || '', status: 'pending', created_at: event.ts, expires_at: event.expires_at || '' } }
        })
        if (event.type === 'approval_resolved' && event.approval_id) setApprovals(current => ({
          ...current, [event.approval_id!]: { ...current[event.approval_id!], approval_id: event.approval_id!, request_id: event.request_id || '', link_id: linkId, switch_epoch: event.switch_epoch, tool_name: current[event.approval_id!]?.tool_name || '', tool_summary: current[event.approval_id!]?.tool_summary || '', created_at: current[event.approval_id!]?.created_at || event.ts, expires_at: event.expires_at || '', status: event.decision ? 'resolved' : 'expired', decision: event.decision, reason: event.reason },
        }))
        if (event.type === 'handoff_stage') setHandoff(current => ({ ...current, handoff_id: event.handoff_id, stage: event.stage, to_session_id: event.to_session_id, updated_at: event.ts }))
        if (event.type === 'writer_state') setDetail(current => {
          if (!current) return current
          const link = { ...current.link, writer_state: event.writer_state || current.link.writer_state, switch_epoch: event.switch_epoch }
          return { ...current, link }
        })
        if (['writer_state', 'handoff_stage', 'input_queued'].includes(event.type)) void refresh(controller.signal)
      },
    }, controller.signal).then(() => { if (!controller.signal.aborted) setConnected(false) }).catch(cause => {
      if (!controller.signal.aborted) { setConnected(false); setStreamError(errorMessage(cause)) }
    })
    const timer = window.setInterval(() => { setClock(Date.now()) }, 1000)
    const poll = window.setInterval(() => { void refresh(controller.signal) }, 5000)
    return () => { controller.abort(); revision.current++; window.clearInterval(timer); window.clearInterval(poll) }
  }, [linkId, retry])

  const act = async (operation: (signal: AbortSignal) => Promise<void>) => {
    const controller = abort.current
    if (!controller || controller.signal.aborted || operationLock.current) return
    operationLock.current = true; setBusy(true); setError(''); revision.current++
    try { await operation(controller.signal) }
    catch (cause) { if (!controller.signal.aborted) setError(errorMessage(cause)) }
    finally { operationLock.current = false; if (!controller.signal.aborted) setBusy(false) }
  }

  const mergeInput = (input: ProjectInput) => { revision.current++; setDetail(current => current ? { ...current, inputs: [...current.inputs.filter(item => item.request_id !== input.request_id), input] } : current) }
  const activeLink = detail?.link || initialLink || null
  const engineLabel = activeLink ? projectLinkEngineLabel(activeLink.engine) : ''
  const sortedInputs = detail ? [...detail.inputs].sort((a, b) => a.sequence - b.sequence) : []
  const unresolved = sortedInputs.filter(item => item.status === 'uncertain' && !item.reviewed_at)
  const activeHandoff = handoff?.stage === 'awaiting_stop_ack' || handoff?.stage === 'waiting_sol'
  const canSend = !!detail?.link.enabled && !unresolved.length && !activeHandoff && !busy
  const approvalList = Object.values(approvals)
  const hasPendingApproval = approvalList.some(item => item.status === 'pending')
  const orphanStreams = Object.entries(streams).filter(([id]) => !sortedInputs.some(item => item.request_id === id))

  const setPaneScrollTop = (pane: HTMLDivElement, nextTop: number) => {
    pane.scrollTop = nextTop
    lastProgrammaticTop.current = Math.round(pane.scrollTop)
  }

  const updateScroll = (fromUserScroll = false) => {
    const pane = messagesPane.current
    if (!pane) return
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

  const jumpToLatest = () => {
    resetLatest()
    scrollIntent.current = 'bottom'
    const pane = messagesPane.current
    if (!pane) return
    if (pane.scrollTo) pane.scrollTo({ top: pane.scrollHeight, behavior: window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' })
    else pane.scrollTop = pane.scrollHeight
  }

  useLayoutEffect(() => {
    const pane = messagesPane.current
    if (!pane) return
    if (scrollIntent.current === 'pin-question') {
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
  }, [sortedInputs.length, Object.values(streams).join('').length, approvalList.length, tools.length, readingMode])

  useLayoutEffect(() => {
    const field = questionField.current
    if (readingMode) { field?.blur(); return }
    if (!field) return
    field.style.height = 'auto'
    field.style.height = `${field.scrollHeight}px`
  }, [content, readingMode])

  const send = (event?: FormEvent) => {
    event?.preventDefault()
    if (!canSend || !content.trim()) return
    if (!pending.current && isAIStudySaveKeyword(content) && onContinueCloud) { onContinueCloud(content); return }
    if (!pending.current && !detail?.link.online) { setError(t('电脑离线，输入已保留；请使用“云端继续刷题”。')); return }
    if (!pending.current) pending.current = createProjectInput(linkId, content)
    resetLatest(); scrollIntent.current = 'pin-question'
    void act(async signal => {
      const input = await aiProjectLinkApi.send(pending.current!, signal)
      if (signal.aborted) return
      mergeInput(input); pending.current = null; setContent('')
    })
  }

  const decide = (approval: ProjectApproval, decision: 'allow' | 'deny') => {
    if (!connected || !detail?.link.enabled || approval.status !== 'pending' || !(Date.parse(approval.expires_at) > Date.now()) || approval.switch_epoch !== epoch.current) return
    void act(async signal => {
      const result = await aiProjectLinkApi.approval(linkId, approval.approval_id, decision, signal)
      if (!signal.aborted) setApprovals(current => ({ ...current, [result.approval_id]: result }))
    })
  }

  const removeClosedLink = () => {
    if (!detail || detail.link.enabled || unresolved.length > 0 || busy) return
    if (!window.confirm(t('删除此已关闭的项目互通记录？'))) return
    void act(async signal => {
      await aiProjectLinkApi.delete(linkId, signal)
      if (!signal.aborted) { projectDetailCache.delete(linkId); onDeleted?.(linkId) }
    })
  }

  const statusText = (status: ProjectInput['status']) => ({
    queued: '等待电脑领取',
    claimed: '电脑已领取',
    running: '正在回复…',
    completed: '已完成',
    failed: '未完成',
    cancelled: '已取消',
    uncertain: '结果待核对',
    stale_archived: '旧版本迟到归档',
  }[status] || status)

  return <div className="ai-chat ai-project-link-chat" aria-label={t('项目互通详情')}>
    <div className="ai-chat-toolbar">
      {onToggleHistory && <button type="button" className="icon-button ai-mobile-history-trigger" aria-label={t('历史对话')} data-tooltip={t('历史对话')} aria-haspopup="dialog" onClick={onToggleHistory}><UiIcon name="clock" size={18} /></button>}
      <h2 className="sr-only">{activeLink ? activeLink.workspace_label : t('项目双端互通')}</h2><AIWorkspaceNavigation title={activeLink ? activeLink.workspace_label : t('项目双端互通')} />
      {activeLink && <span className={`ai-quota${activeLink.enabled && activeLink.online ? ' ai-history-link-online' : ''}`}>
        {engineLabel} · {t(projectLinkStateLabel(activeLink))}
      </span>}
      <div ref={navigationSlot} className="ai-chat-navigation-slot" />
      <AIAnswerStyleToggle />
      <button type="button" className="icon-button ai-focus-toggle" aria-label={t(layout.focusMode ? '退出专注' : '进入专注')} data-tooltip={t(layout.focusMode ? '退出专注' : '进入专注')} onClick={onToggleFocus || (() => layout.setFocusMode(!layout.focusMode))}><svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.5"><path d="M4 8V4h4m8 0h4v4M4 16v4h4m8 0h4v-4" /></svg></button>
      <button type="button" className="ai-tool-button ai-project-controls-toggle" data-tooltip={t('会话控制')} aria-expanded={controlsOpen} aria-controls="project-link-controls" onClick={() => setControlsOpen(current => !current)}>
        <UiIcon name="code" size={15} /><span>{t('会话控制')}</span>
      </button>
      {detail && !detail.link.enabled && <button type="button" className="icon-button" aria-label={t('删除此记录')} data-tooltip={t('删除此记录')} disabled={busy || unresolved.length > 0} onClick={removeClosedLink}>
        <UiIcon name="trash" size={16} />
      </button>}
      {onToggleReading && <button type="button" className="ai-tool-button ai-reading-toggle" aria-label={t(readingMode ? '继续提问' : '专注阅读')} data-tooltip={t(readingMode ? '继续提问' : '专注阅读')} aria-pressed={readingMode} aria-controls="project-link-composer" onClick={onToggleReading}>
        <UiIcon name="book" size={16} />
      </button>}
    </div>

    {controlsOpen && <section id="project-link-controls" className="ai-project-link-drawer" aria-label={t('会话控制')}>
      {isMobile && layout.focusMode && <button type="button" className="ai-tool-button" onClick={() => { setControlsOpen(false); if (onToggleFocus) onToggleFocus(); else layout.setFocusMode(false) }}>{t('退出专注')}</button>}
      {detail ? <>
        {onContinueCloud && <AIStudyStatus originLinkId={linkId} studyId={aiStudyId(detail.link.project_id)} adminToken={adminToken} unsent={Boolean(content)} disabled={busy || Boolean(pending.current) || cloudBusy} onContinue={() => onContinueCloud(content)} />}
        <div className="ai-project-link-drawer-row">
          <div>
            <strong>{detail.link.workspace_label}</strong>
            <small>{detail.link.project_id} · {engineLabel} · {t(detail.link.writer_state)} · {t(detail.link.enabled ? '互通已开启' : '互通已关闭')} · {t('执行版本')} {detail.link.switch_epoch} · <code>{detail.link.workspace_id} · {linkId}</code></small>
          </div>
          <div className="ai-project-link-actions">
            <button type="button" disabled={busy} onClick={() => setRetry(value => value + 1)}>{t('重新连接实时流')}</button>
            {detail.link.enabled ? <button type="button" disabled={busy} onClick={() => { void act(async signal => {
              const link = await aiProjectLinkApi.disable(linkId, signal)
              if (!signal.aborted) { revision.current++; setDetail(current => current ? { ...current, link } : current) }
            }) }}>{t('关闭互通')}</button> : <button type="button" disabled={busy || unresolved.length > 0} onClick={removeClosedLink}>{t('删除此记录')}</button>}
          </div>
        </div>

        <div className="ai-project-link-drawer-grid">
          <div className="ai-project-link-card">
            <h3>{t('Sol 接力')}</h3>
            {handoff?.stage && <p role="status">{t(handoff.stage)}{handoff.to_session_id && <> · {handoff.to_session_id}</>}</p>}
            {detail.link.engine !== 'sol' && detail.link.allow_sol_fallback && detail.link.enabled ? <>
              <label>{t('接力原因')}<select value={reason} onChange={event => setReason(event.target.value as TriggerReason)}>{(['user_manual', 'engine_unavailable', 'explicit_failure', 'uncertain_resolved'] as const).map(value => <option key={value} value={value}>{t(value)}</option>)}</select></label>
              <label>{t('目标 Sol 会话（可选）')}<input value={target} maxLength={128} onChange={event => setTarget(event.target.value)} /></label>
              <button type="button" disabled={busy || activeHandoff || unresolved.length > 0 || (!!target && (target.length < 8 || !/^[a-zA-Z0-9_-]+$/.test(target)))} onClick={() => { void act(async signal => {
                const result = await aiProjectLinkApi.handoff(linkId, reason, target, signal)
                if (!signal.aborted) setHandoff(current => current?.updated_at && Date.parse(current.updated_at) > Date.parse(result.updated_at) ? current : result)
              }) }}>{t('转由 Sol 接力')}</button>
            </> : <p className="small-help">{t(detail.link.engine === 'sol' ? '当前已由 Sol 执行。' : '当前绑定未开启 Sol 接力或互通已关闭。')}</p>}
          </div>

          {detail.latest_ledger && <div className="ai-project-link-card" aria-label={t('SessionLedger 摘要')}>
            <h3>{t('SessionLedger 摘要')}</h3>
            <p>{t('分支')} {detail.latest_ledger.git_branch || '—'} · HEAD {detail.latest_ledger.git_head?.slice(0, 8) || '—'}</p>
            <p>{t('逻辑锚点')} {detail.latest_ledger.transcript_anchor || '—'}</p>
            {detail.latest_ledger.verified_commands?.map((command, index) => <p key={index}><code>{command.command}</code> · {t('退出码')} {command.exit_code} · {command.summary}</p>)}
            {!!detail.latest_ledger.user_decisions?.length && <><h4>{t('用户原话决策')}</h4>{detail.latest_ledger.user_decisions.map((decision, index) => <p key={index}>{decision}</p>)}</>}
            {detail.latest_ledger.unfinished_items?.map((item, index) => <p key={index}>{item}</p>)}
            {detail.latest_ledger.uncertain_items?.map((item, index) => <p key={index}>{item}</p>)}
          </div>}
        </div>
      </> : <p className="small-help">{t('正在读取项目…')}</p>}
    </section>}

    <div className="ai-message-area">
      <div ref={chatProgress} className="ai-chat-progress" hidden aria-hidden="true" />
      <div ref={messagesPane} className="ai-messages" tabIndex={0} aria-label={t('聊天记录')} onScroll={() => updateScroll(true)} onWheel={markUserScroll} onTouchMove={markUserScroll} onKeyDown={markScrollKey} onPointerDown={markScrollbarScroll} onPointerMove={markScrollbarScroll} aria-live="polite" aria-relevant="additions text">
        <div ref={messageContent} className="ai-message-content">
          {!detail && !error && <p className="ai-waiting" role="status">{t('正在读取项目…')}</p>}

          {detail && !sortedInputs.length && !orphanStreams.length && !approvalList.length && <div className="ai-empty">
            <div className="ai-empty-mark" aria-hidden="true">Y<span>.</span></div>
            <p className="eyebrow">{detail.link.project_id.toUpperCase()} · {engineLabel}</p>
            <h2>{detail.link.workspace_label}</h2>
            <p>{t(detail.link.enabled ? '电脑实时互通已就绪，直接在下方输入指令即可同步到本机对话。' : '互通已关闭，历史保留，不能发送新输入。')}</p>
          </div>}

          {sortedInputs.map(item => {
            const answerText = item.answer || streams[item.request_id] || ''
            const waitingReply = !answerText && ['queued', 'claimed', 'running'].includes(item.status)
            const displayMessage = item.message && !(item.status === 'completed' && item.message.trim().toLowerCase() === 'ok') ? item.message : ''
            return <div key={item.request_id} className="ai-project-link-turn">
              <article className="ai-message ai-message-user">
                <span className="ai-message-label">{t(item.source === 'mobile' ? '手机' : '电脑终端')} · #{item.sequence}</span>
                <p>{item.content}</p>
              </article>
              {(answerText || waitingReply || displayMessage || item.status === 'failed' || item.status === 'uncertain' || item.status === 'stale_archived') && <article className="ai-message ai-message-assistant">
                <span className="ai-message-label">
                  <span className="ai-author-mark" aria-hidden="true">Y.</span>
                  {engineLabel} · {t(statusText(item.status))} · {t('执行版本')} {item.switch_epoch}
                </span>
                {waitingReply && <p className="ai-waiting" role="status">{t(item.status === 'queued' ? '等待电脑领取…' : '正在实时回答…')}</p>}
                {answerText && <AIAnswerContent source={answerText} />}
                {displayMessage && <p className={item.status === 'failed' || item.status === 'uncertain' ? 'form-error' : 'small-help'}>{displayMessage}</p>}
                {answerText && !['queued', 'claimed', 'running'].includes(item.status) && <AIMessageActions copyText={answerText} />}
              </article>}
            </div>
          })}

          {orphanStreams.map(([id, text]) => <article className="ai-message ai-message-assistant" key={id}>
            <span className="ai-message-label"><span className="ai-author-mark" aria-hidden="true">Y.</span>{engineLabel} · {t('正在实时回答…')}</span>
            <AIAnswerContent source={text} />
          </article>)}

          {!!tools.length && <details className="ai-project-link-tools">
            <summary>{t('工具执行动态（{count}）', { count: tools.length })}</summary>
            <ul>{tools.map((tool, index) => <li key={index}><strong>{tool.tool_name}</strong><span>{tool.tool_summary}</span></li>)}</ul>
          </details>}

          {(!connected && (hasPendingApproval || streamError)) && <div className="ai-project-link-stream-banner" role="status">
            <span>{t(hasPendingApproval ? '实时连接不可用，审批已暂停。' : streamError || '实时连接已断开。')}</span>
            <button type="button" disabled={busy} onClick={() => setRetry(value => value + 1)}>{t('重新连接实时流')}</button>
          </div>}

          {approvalList.map(approval => {
            const remaining = Math.max(0, Math.ceil((Date.parse(approval.expires_at) - Math.max(clock, Date.now())) / 1000))
            const available = connected && !!detail?.link.enabled && !busy && approval.status === 'pending' && remaining > 0 && approval.switch_epoch === epoch.current
            return <article className="ai-project-link-card ai-project-link-approval" key={approval.approval_id} aria-label={t('远程工具审批')}>
              <header><strong>{t('远程工具审批')} · {approval.tool_name}</strong><small>{t(approval.status === 'resolved' ? approval.decision === 'allow' ? '已允许' : '已拒绝' : !remaining || approval.status === 'expired' ? '已过期，默认拒绝' : '剩余 {seconds} 秒', { seconds: remaining })}</small></header>
              <p>{approval.tool_summary}</p>
              <div className="ai-project-link-actions">
                <button type="button" disabled={!available} onClick={() => decide(approval, 'allow')}>{t('允许（Allow）')}</button>
                <button type="button" disabled={!available} onClick={() => decide(approval, 'deny')}>{t('拒绝（Deny）')}</button>
              </div>
            </article>
          })}
        </div>
      </div>
      <AIChatNavigator
        paneRef={messagesPane}
        mobileToolbarRef={navigationSlot}
        contentRef={messageContent}
        programmaticTopRef={lastProgrammaticTop}
        contentKey={`${linkId}:${sortedInputs.map(item => `${item.request_id}:${item.status}:${item.answer?.length || 0}`).join('|')}:${Object.entries(streams).map(([k, v]) => `${k}:${v.length}`).join('|')}`}
        streaming={sortedInputs.some(item => item.status === 'running') || orphanStreams.length > 0}
        showLatest={showLatest}
        onJumpLatest={jumpToLatest}
        onManualScroll={() => { resetLatest(); scrollIntent.current = 'manual' }}
      />
    </div>

    {unresolved.length > 0 && <div className="ai-project-link-warning ai-project-link-warning-dock" role="alert">
      <strong>{t('执行结果待核对，发送已暂停。')}</strong>
      <p>{t('请先在电脑核对结果；确认后仅解除门禁，不会重放任务。')}</p>
      {unresolved.map(item => <div key={item.request_id} className="ai-project-link-warning-item">
        <p>{item.content}</p>
        <button type="button" disabled={busy} onClick={() => { void act(async signal => {
          const input = await aiProjectLinkApi.review(linkId, item.request_id, signal); if (!signal.aborted) mergeInput(input)
        }) }}>{t('已核对（不重放）')}</button>
      </div>)}
    </div>}

    {detail && detail.link.enabled && !detail.link.online && onContinueCloud && <div className="ai-project-link-offline-bar" role="status">
      <span>{t('电脑当前离线，可在云端继续同项目训练。')}</span>
      <button type="button" disabled={busy || Boolean(pending.current) || cloudBusy} onClick={() => onContinueCloud(content)}>{t('云端继续刷题')}</button>
    </div>}

    {detail && !detail.link.enabled && <div className="ai-project-link-offline-bar" role="status">
      <span>{t('互通已关闭，可删除此记录或切到云端模型继续。')}</span>
      <div className="ai-project-link-actions">
        <button type="button" disabled={busy || unresolved.length > 0} onClick={removeClosedLink}>{t('删除此记录')}</button>
        {onContinueCloud && <button type="button" disabled={busy || Boolean(pending.current) || cloudBusy} onClick={() => onContinueCloud(content)}>{t('云端继续刷题')}</button>}
      </div>
    </div>}

    <form id="project-link-composer" className="ai-composer" hidden={readingMode} onSubmit={send} aria-busy={busy || cloudBusy}>
      <div className="ai-input-box">
        <label className="sr-only" htmlFor="project-link-input">{t('向项目发送输入')}</label>
        <div className="ai-input-row"><span className="ai-input-prompt" aria-hidden="true">&gt;</span><textarea ref={questionField} id="project-link-input" value={content} rows={1} maxLength={4000} placeholder={t(detail?.link.enabled ? '输入指令，同步到本机对话…' : '互通已关闭，历史保留')} disabled={!canSend || !!pending.current || cloudBusy} onChange={event => setContent(event.target.value)} onCompositionStart={() => { composing.current = true }} onCompositionEnd={() => { composing.current = false }} onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !composing.current && !event.nativeEvent.isComposing && event.keyCode !== 229) { event.preventDefault(); event.currentTarget.form?.requestSubmit() } }} /></div>
        <div className="ai-input-actions">
          <span className="ai-project-link-composer-meta">
            {activeLink ? `${engineLabel} · ${t(activeLink.enabled ? (activeLink.online ? '互通在线' : '互通离线') : '互通已关闭')}` : t('项目双端互通')}
            {connected && activeLink?.enabled ? ` · ${t('实时流已连接')}` : ''}
          </span>
          {onContinueCloud && modelOptions.length > 0 && <AIModelPicker value="" options={modelOptions} label={t('选择云端模型')} title={t('选择云端模型继续，保留原聊天和训练记录。')} unavailableLabel={t('云端模型')} disabled={busy || cloudBusy || Boolean(pending.current)} onChange={key => { void onContinueCloud(content, key) }} />}
          <AIActionHint label={t(pending.current ? '重试原输入' : '发送项目输入')}><button type="submit" className="ai-send" aria-label={t(pending.current ? '重试原输入' : '发送项目输入')} disabled={!canSend || !content.trim() || cloudBusy}>
            <UiIcon name="up" size={19} />
          </button></AIActionHint>
        </div>
      </div>
      {pending.current && <p className="ai-composer-hint">{t('上次发送结果尚未确认，重试将保留原请求编号与正文。')}</p>}
      {detail && !detail.link.enabled && <p className="ai-composer-hint">{t('互通已关闭，历史保留，不能发送新输入。')}</p>}
      {!pending.current && detail?.link.enabled && <p className="ai-composer-hint ai-composer-shortcut">{t('回车发送，Shift + 回车换行。')}</p>}
      {cloudBusy && <p className="ai-composer-hint" role="status">{t('正在打开云端聊天…')}</p>}
      {(cloudError || error) && <p className="form-error" role="alert">{cloudError || error}</p>}
    </form>
  </div>
}
