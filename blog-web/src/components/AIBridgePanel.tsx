import '../i18n/aiWorkspace'
import { useEffect, useRef, useState } from 'react'
import { aiApi, type AIBridge, type AIBridgeJob, type AIBridgePair } from '../api/ai'
import { errorMessage } from '../api/http'
import UiIcon from './UiIcon'
import { useI18n } from '../i18n'

interface AIBridgePanelProps {
  value: AIBridge | null
  refresh: () => Promise<void>
  jobs?: AIBridge['jobs']
  onViewOriginal: (threadID: string) => boolean | Promise<boolean>
  onAcknowledge: (id: string) => Promise<void>
  actionsBusy?: boolean
  compact?: boolean
}

export default function AIBridgePanel({ value, refresh, jobs = [], onViewOriginal, onAcknowledge, actionsBusy = false, compact = false }: AIBridgePanelProps) {
  const { t } = useI18n()
  const dialog = useRef<HTMLDialogElement>(null)
  const paired = Boolean(value?.device_id)
  const [setupOpen, setSetupOpen] = useState(!paired)
  const [pair, setPair] = useState<AIBridgePair | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const alive = useRef(true)
  const currentJobs = useRef(jobs)
  currentJobs.current = jobs
  const actionRequest = useRef<{ id: string; kind: 'view' | 'review' } | null>(null)
  const [action, setAction] = useState<{ id: string; kind: 'view' | 'review' } | null>(null)
  const [actionError, setActionError] = useState<{ id: string; message: string } | null>(null)
  useEffect(() => { setSetupOpen(!paired) }, [paired])
  useEffect(() => {
    alive.current = true
    return () => { alive.current = false; actionRequest.current = null }
  }, [])
  const pending = jobs.filter(job => job.executor !== 'api' && ['queued', 'claimed', 'running'].includes(job.status))
  const completed = jobs.filter(job => job.executor !== 'api' && job.status === 'completed').slice(-10).reverse()
  const needsReview = (job: AIBridgeJob) => job.executor !== 'api' && (job.status === 'failed' || job.status === 'uncertain')
  const review = jobs.filter(job => needsReview(job) && !job.reviewed_at).reverse()
  const reviewed = jobs.filter(job => needsReview(job) && job.reviewed_at).reverse()
  async function runAction(job: AIBridgeJob, kind: 'view' | 'review') {
    if (busy || actionsBusy || actionRequest.current || (kind === 'review' && (!needsReview(job) || job.reviewed_at))) return
    const request = { id: job.id, kind }
    actionRequest.current = request; setAction(request); setActionError(null)
    const current = () => alive.current && actionRequest.current === request
    try {
      if (kind === 'view') {
        const accepted = await onViewOriginal(job.thread_id)
        if (!current()) return
        if (accepted) dialog.current?.close()
        else setActionError({ id: job.id, message: t('暂时无法查看原聊天，请稍后重试。') })
      } else {
        await onAcknowledge(job.id)
        // 只由父层的服务器回执更新 reviewed_at，不改任务状态或本地伪装成功。
        if (current() && dialog.current?.open) dialog.current.querySelector<HTMLButtonElement>('header button')?.focus({ preventScroll: true })
      }
    } catch (cause) {
      if (current() && currentJobs.current.some(value => value.id === job.id && value.thread_id === job.thread_id)) setActionError({ id: job.id, message: t(errorMessage(cause)) })
    } finally {
      if (current()) { actionRequest.current = null; setAction(null) }
    }
  }
  function reviewRow(job: AIBridgeJob, allowReview: boolean) {
    const disabled = busy || actionsBusy || Boolean(action)
    return <li key={job.id} aria-busy={action?.id === job.id}>
      <p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(value => value.name).join(' · ')}</p>}
      <small>{t(job.status === 'failed' ? '任务未完成' : '执行状态待本机核对')}</small>
      {job.message && <p className="ai-bridge-diagnostic">{job.message}</p>}
      <div className="ai-bridge-review-actions">
        <button type="button" className="ai-tool-button" disabled={disabled} onClick={() => { void runAction(job, 'view') }}>{t(action?.id === job.id && action.kind === 'view' ? '正在读取对话…' : '查看原聊天')}</button>
        {allowReview && <button type="button" className="ai-tool-button" disabled={disabled} onClick={() => { void runAction(job, 'review') }}>{t(action?.id === job.id && action.kind === 'review' ? '正在处理…' : '已核对，收起提醒')}</button>}
      </div>
      {actionError?.id === job.id && <p className="form-error" role="alert">{actionError.message}</p>}
    </li>
  }
  async function createPair() {
    if (busy || actionRequest.current) return
    setBusy(true); setError(''); setPair(null)
    try { const value = await aiApi.pairBridge(); if (alive.current) setPair(value) }
    catch (cause) { if (alive.current) setError(errorMessage(cause)) }
    finally { if (alive.current) setBusy(false) }
  }
  async function revoke() {
    if (busy || actionRequest.current) return
    setBusy(true); setError('')
    try { await aiApi.revokeBridge(); if (!alive.current) return; setPair(null); await refresh() }
    catch (cause) { if (alive.current) setError(errorMessage(cause)) }
    finally { if (alive.current) setBusy(false) }
  }
  return <>
    <button type="button" className={compact ? 'icon-button ai-bridge-open ai-bridge-open-compact' : 'ai-tool-button ai-bridge-open'} aria-label={compact ? t('查看任务详情') : undefined} data-tooltip={compact ? t('查看任务详情') : undefined} aria-haspopup="dialog" aria-controls="ai-bridge-dialog" onClick={() => dialog.current?.showModal()}><UiIcon name="code" size={16} /><span className={compact ? 'sr-only' : undefined}>{t(value?.device_id ? value.online ? '电脑在线' : '电脑离线' : '连接电脑')}</span>{compact ? !!(pending.length + review.length) && <small className="ai-bridge-review-count">{pending.length + review.length}</small> : !!review.length && <small className="ai-bridge-review-count">{t('待核对 {count}', { count: review.length })}</small>}</button>
    <dialog ref={dialog} id="ai-bridge-dialog" className="ai-memory ai-bridge-dialog" aria-labelledby="ai-bridge-title" onClose={() => { setPair(null); setError(''); setSetupOpen(!paired) }}>
      <header><h2 id="ai-bridge-title">{t('电脑自动同步')}</h2><button type="button" className="icon-button" aria-label={t('关闭电脑连接')} onClick={() => dialog.current?.close()}><UiIcon name="close" size={18} /></button></header>
      <p>{value?.device_id ? `${value.device_name} · ${t(value.online ? '电脑在线' : '电脑离线')}` : t('尚未配对电脑。')}</p>
      {value?.device_id && !pending.length && !review.length && !reviewed.length && !completed.length && <p className="small-help">{t('当前没有待核对或近期同步记录。')}</p>}
      {!!(review.length || reviewed.length) && <p className="small-help">{t('仅收起提醒，原记录保留，不会重新执行。')}</p>}
      {!!pending.length && <details className="ai-bridge-pending-records" open={compact}><summary>{t('待电脑处理记录（{count}）', { count: pending.length })}</summary><ol>{pending.map(job => <li key={job.id}>
        <p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(value => value.name).join(' · ')}</p>}
        <small>{t(job.status === 'running' ? '电脑正在回答' : job.status === 'claimed' ? '电脑已领取' : '等待电脑处理')}</small>
        {job.message && <p className="ai-bridge-diagnostic">{job.message}</p>}
        <div className="ai-bridge-review-actions"><button type="button" className="ai-tool-button" disabled={busy || actionsBusy || Boolean(action)} onClick={() => { void runAction(job, 'view') }}>{t(action?.id === job.id && action.kind === 'view' ? '正在读取对话…' : '查看原聊天')}</button></div>
        {actionError?.id === job.id && <p className="form-error" role="alert">{actionError.message}</p>}
      </li>)}</ol></details>}
      {!!review.length && <details className="ai-bridge-review" open={compact}><summary>{t('待核对记录（{count}）', { count: review.length })}</summary><ol>{review.map(job => reviewRow(job, true))}</ol></details>}
      {!!reviewed.length && <details className="ai-bridge-review ai-bridge-reviewed"><summary>{t('已核对记录（{count}）', { count: reviewed.length })}</summary><ol>{reviewed.map(job => reviewRow(job, false))}</ol></details>}
      {!!completed.length && <details className="ai-bridge-history"><summary>{t('最近同步记录（{count}）', { count: completed.length })}</summary><ol>{completed.map(job => <li key={job.id}><p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(value => value.name).join(' · ')}</p>}<small>{t('已同步原会话')}</small></li>)}</ol></details>}
      <details className="ai-bridge-setup" open={setupOpen} onToggle={event => setSetupOpen(event.currentTarget.open)}>
        <summary>{t('设备配对与管理')}</summary>
        {value?.device_id && <p className="small-help">{t('电脑在线表示连接正常，任务处理结果以记录状态为准。')}</p>}
        <p className="small-help">{t('仅你的超管账号可连接；电脑在线时接续原聊天，离线时由服务器回复。')}</p>
        <p className="small-help">{t('离线问答保留在网站；电脑恢复后保存记录，并用于后续新问题。')}</p>
        <p className="small-help">{t('在电脑运行项目里的安装脚本，粘贴下方配对码。登录 Windows 后会自动启动。')}</p>
        <pre className="ai-bridge-command">powershell -ExecutionPolicy Bypass -File .\blog-server\tools\codex-sync\install-bridge.ps1</pre>
        <div className="ai-bridge-setup-actions">
          <button type="button" className="button primary small" disabled={busy || Boolean(action)} onClick={() => { void createPair() }}>{t(busy ? '正在处理…' : '生成配对码')}</button>
          {value?.device_id && <button type="button" className="ai-tool-button" disabled={busy || Boolean(action)} onClick={() => { void revoke() }}>{t('解除电脑配对')}</button>}
        </div>
        {pair && <div className="ai-bridge-pair"><label htmlFor="ai-pair-code">{t('配对码十分钟有效，只能使用一次。')}</label><input id="ai-pair-code" value={pair.code} readOnly onFocus={event => event.currentTarget.select()} /><button type="button" className="ai-tool-button" onClick={() => { void navigator.clipboard.writeText(pair.code).catch(() => setError(t('请选中配对码并复制。'))) }}>{t('复制配对码')}</button></div>}
      </details>
      {error && <p className="form-error" role="alert">{error}</p>}
    </dialog>
  </>
}
