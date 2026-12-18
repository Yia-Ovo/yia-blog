import '../i18n/ai'
import { useEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import { aiProjectLinkApi, createProjectInput, subscribeProjectLinkEvents } from '../api/aiProjectLink'
import type { ProjectApproval, ProjectDetail, ProjectEvent, ProjectHandoff, ProjectInput, ProjectLink, TriggerReason } from '../api/aiProjectLink'
import { errorMessage } from '../api/http'
import { useSessions } from '../hooks/useSessions'
import { useI18n } from '../i18n'
import UiIcon from './UiIcon'
import './ai-project-link.css'

export default function AIProjectLinkPanel({ privateEnabled, onOpen, onDismiss }: { privateEnabled: boolean; onOpen?: () => void; onDismiss?: () => void }) {
  const { admin } = useSessions()
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const dialog = useRef<HTMLDialogElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const allowed = admin?.profile.role === 0 && privateEnabled
  useEffect(() => { if (!allowed) setOpen(false) }, [allowed, admin?.token])
  useEffect(() => {
    if (open && allowed) dialog.current?.showModal()
    else dialog.current?.close()
  }, [open, allowed])
  const close = () => { setOpen(false); if (onDismiss) onDismiss(); else trigger.current?.focus({ preventScroll: true }) }
  if (!allowed) return null
  return <>
    <button ref={trigger} type="button" className="ai-tool-button" aria-haspopup="dialog" onClick={() => { onOpen?.(); setOpen(true) }}><UiIcon name="folder" size={16} />{t('项目双端互通')}</button>
    {createPortal(<dialog ref={dialog} className="ai-project-link-dialog" aria-labelledby="project-link-title" onCancel={event => { event.preventDefault(); close() }} onClose={() => { if (!dialog.current?.open) close() }}>
      <header><h2 id="project-link-title">{t('项目双端互通')}</h2><button type="button" className="icon-button" aria-label={t('关闭项目互通')} onClick={close}><UiIcon name="close" size={18} /></button></header>
      {open && <ProjectLinks key={admin.token} />}
    </dialog>, document.body)}
  </>
}

function LinkLabel({ link }: { link: ProjectLink }) {
  const { t } = useI18n()
  return <><strong>{link.workspace_label}</strong><small>{link.project_id} · {({ sol: 'Sol', cc: 'CC', neon: 'Neon' })[link.engine]} · {t(link.online ? '在线' : '离线')} · {t(link.writer_state)} · {t('执行版本')} {link.switch_epoch} · {t(link.enabled ? '互通已开启' : '互通已关闭')}</small></>
}

function ProjectLinks() {
  const { t } = useI18n()
  const [links, setLinks] = useState<ProjectLink[]>([])
  const [selected, setSelected] = useState('')
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    const abort = new AbortController()
    setError('')
    void aiProjectLinkApi.list(abort.signal).then(value => {
      if (abort.signal.aborted) return
      setLinks(value.links || []); setSelected(current => value.links.some(link => link.link_id === current) ? current : value.links[0]?.link_id || '')
    }).catch(cause => { if (!abort.signal.aborted) setError(errorMessage(cause)) })
    return () => abort.abort()
  }, [retry])
  return <div className="ai-project-link-layout">
    <nav aria-label={t('项目绑定')}><button type="button" onClick={() => setRetry(value => value + 1)}>{t('刷新绑定')}</button>
      {error && <p role="alert">{t(error)}</p>}
      {links.map(link => <button key={link.link_id} type="button" aria-pressed={selected === link.link_id} onClick={() => setSelected(link.link_id)}><LinkLabel link={link} /></button>)}
      {!links.length && !error && <p>{t('暂无项目绑定，请先在电脑端开启互通。')}</p>}
    </nav>
    {selected && <ProjectLinkSession key={selected} linkId={selected} onLink={link => setLinks(current => current.map(item => item.link_id === link.link_id ? link : item))} />}
  </div>
}

function ProjectLinkSession({ linkId, onLink }: { linkId: string; onLink: (link: ProjectLink) => void }) {
  const { t } = useI18n()
  const [detail, setDetail] = useState<ProjectDetail | null>(null)
  const [approvals, setApprovals] = useState<Record<string, ProjectApproval>>({})
  const [streams, setStreams] = useState<Record<string, string>>({})
  const [tools, setTools] = useState<ProjectEvent[]>([])
  const [handoff, setHandoff] = useState<Partial<ProjectHandoff> | null>(null)
  const [content, setContent] = useState('')
  const [error, setError] = useState('')
  const [streamError, setStreamError] = useState('')
  const [connected, setConnected] = useState(false)
  const [busy, setBusy] = useState(false)
  const [clock, setClock] = useState(Date.now())
  const [retry, setRetry] = useState(0)
  const [reason, setReason] = useState<TriggerReason>('user_manual')
  const [target, setTarget] = useState('')
  const pending = useRef<ReturnType<typeof createProjectInput> | null>(null)
  const operationLock = useRef(false)
  const abort = useRef<AbortController | null>(null)
  const revision = useRef(0)
  const epoch = useRef(0)
  const onLinkRef = useRef(onLink); onLinkRef.current = onLink
  useEffect(() => { if (detail) onLinkRef.current(detail.link) }, [detail?.link])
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
  const unresolved = detail?.inputs.filter(item => item.status === 'uncertain' && !item.reviewed_at) || []
  const activeHandoff = handoff?.stage === 'awaiting_stop_ack' || handoff?.stage === 'waiting_sol'
  const canSend = !!detail?.link.enabled && !unresolved.length && !activeHandoff && !busy
  const send = () => {
    if (!canSend || !content.trim()) return
    if (!pending.current) pending.current = createProjectInput(linkId, content)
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
  return <section className="ai-project-link-session" aria-label={t('项目互通详情')}>
    {detail ? <>
      <div className="ai-project-link-summary"><LinkLabel link={detail.link} /><code>{detail.link.workspace_id} · {linkId}</code>
        <button type="button" disabled={!detail.link.enabled || busy} onClick={() => { void act(async signal => {
          const link = await aiProjectLinkApi.disable(linkId, signal)
          if (!signal.aborted) { revision.current++; setDetail(current => current ? { ...current, link } : current) }
        }) }}>{t('关闭互通')}</button>
      </div>
      {unresolved.length > 0 && <div className="ai-project-link-warning" role="alert"><strong>{t('执行结果待核对，发送已暂停。')}</strong><p>{t('请先在电脑核对结果；确认后仅解除门禁，不会重放任务。')}</p>
        {unresolved.map(item => <div key={item.request_id}><p>{item.content}</p><button type="button" disabled={busy} onClick={() => { void act(async signal => {
          const input = await aiProjectLinkApi.review(linkId, item.request_id, signal); if (!signal.aborted) mergeInput(input)
        }) }}>{t('已核对（不重放）')}</button></div>)}
      </div>}
      <h3>{t('有序时间线')}</h3>
      <ol className="ai-project-link-timeline">{[...detail.inputs].sort((a, b) => a.sequence - b.sequence).map(item => <li key={item.request_id}>
        <small>#{item.sequence} · {t(item.source === 'mobile' ? '手机' : '电脑终端')} · {t(item.status === 'stale_archived' ? '旧版本迟到归档' : item.status)} · {t('执行版本')} {item.switch_epoch}</small>
        <p>{item.content}</p>{(item.answer || streams[item.request_id]) && <pre>{item.answer || streams[item.request_id]}</pre>}{item.message && <p>{item.message}</p>}
      </li>)}</ol>
      {Object.entries(streams).filter(([id]) => !detail.inputs.some(item => item.request_id === id)).map(([id, text]) => <pre key={id}>{text}</pre>)}
      {tools.map((tool, index) => <article className="ai-project-link-card" key={index}><strong>{tool.tool_name}</strong><p>{tool.tool_summary}</p></article>)}
      <h3>{t('远程工具审批')}</h3>
      {!connected && <p role="status">{t('实时连接不可用，审批已暂停。')}</p>}
      {Object.values(approvals).map(approval => {
        const remaining = Math.max(0, Math.ceil((Date.parse(approval.expires_at) - Math.max(clock, Date.now())) / 1000))
        const available = connected && detail.link.enabled && !busy && approval.status === 'pending' && remaining > 0 && approval.switch_epoch === epoch.current
        return <article className="ai-project-link-card" key={approval.approval_id}>
          <strong>{approval.tool_name}</strong><p>{approval.tool_summary}</p>
          <small>{t(approval.status === 'resolved' ? approval.decision === 'allow' ? '已允许' : '已拒绝' : !remaining || approval.status === 'expired' ? '已过期，默认拒绝' : '剩余 {seconds} 秒', { seconds: remaining })}</small>
          <div className="ai-project-link-actions"><button type="button" disabled={!available} onClick={() => decide(approval, 'allow')}>{t('允许（Allow）')}</button><button type="button" disabled={!available} onClick={() => decide(approval, 'deny')}>{t('拒绝（Deny）')}</button></div>
        </article>
      })}
      <h3>{t('Sol 接力')}</h3>
      {handoff?.stage && <p role="status">{t(handoff.stage)}{handoff.to_session_id && <> · {handoff.to_session_id}</>}</p>}
      {detail.link.engine !== 'sol' && detail.link.allow_sol_fallback && detail.link.enabled && <div className="ai-project-link-card">
        <label>{t('接力原因')}<select value={reason} onChange={event => setReason(event.target.value as TriggerReason)}>{(['user_manual', 'engine_unavailable', 'explicit_failure', 'uncertain_resolved'] as const).map(value => <option key={value} value={value}>{t(value)}</option>)}</select></label>
        <label>{t('目标 Sol 会话（可选）')}<input value={target} maxLength={128} onChange={event => setTarget(event.target.value)} /></label>
        <button type="button" disabled={busy || activeHandoff || unresolved.length > 0 || (!!target && (target.length < 8 || !/^[a-zA-Z0-9_-]+$/.test(target)))} onClick={() => { void act(async signal => {
          const result = await aiProjectLinkApi.handoff(linkId, reason, target, signal); if (!signal.aborted) setHandoff(current => current?.updated_at && Date.parse(current.updated_at) > Date.parse(result.updated_at) ? current : result)
        }) }}>{t('转由 Sol 接力')}</button>
      </div>}
      {detail.latest_ledger && <section aria-label={t('SessionLedger 摘要')} className="ai-project-link-card">
        <h3>{t('SessionLedger 摘要')}</h3><p>{t('分支')} {detail.latest_ledger.git_branch || '—'} · HEAD {detail.latest_ledger.git_head?.slice(0, 8) || '—'}</p>
        <p>{t('逻辑锚点')} {detail.latest_ledger.transcript_anchor || '—'}</p>
        {detail.latest_ledger.verified_commands?.map((command, index) => <p key={index}><code>{command.command}</code> · {t('退出码')} {command.exit_code} · {command.summary}</p>)}
        <h4>{t('用户原话决策')}</h4>{detail.latest_ledger.user_decisions?.map((decision, index) => <p key={index}>{decision}</p>)}
        {detail.latest_ledger.unfinished_items?.map((item, index) => <p key={index}>{item}</p>)}
        {detail.latest_ledger.uncertain_items?.map((item, index) => <p key={index}>{item}</p>)}
      </section>}
      <form onSubmit={event => { event.preventDefault(); send() }}>
        <label htmlFor="project-link-input">{t('向项目发送输入')}</label><textarea id="project-link-input" rows={3} value={content} maxLength={4000} disabled={!canSend || !!pending.current} onChange={event => setContent(event.target.value)} />
        {pending.current && <p>{t('上次发送结果尚未确认，重试将保留原请求编号与正文。')}</p>}
        <button type="submit" disabled={!canSend || !content.trim()}>{t(pending.current ? '重试原输入' : '发送项目输入')}</button>
        {!detail.link.enabled && <p>{t('互通已关闭，历史保留，不能发送新输入。')}</p>}
      </form>
    </> : <p>{t('正在读取项目…')}</p>}
    {error && <p role="alert">{t(error)}</p>}
    {streamError && <p role="alert">{t(streamError)}</p>}
    <button type="button" disabled={busy} onClick={() => setRetry(value => value + 1)}>{t('重新连接实时流')}</button>
  </section>
}
