import { useEffect, useRef, useState } from 'react'
import { aiApi, type AIBridgeCancelResult, type AIBridgeJob } from '../api/ai'
import { errorMessage } from '../api/http'
import { validateBridgeCancellation } from '../lib/aiBridgeCancellation'
import { useI18n } from '../i18n'
import '../i18n/aiWorkspace'
import LoadingIndicator from './LoadingIndicator'
import './ai-queue-records.css'

interface Props {
  jobs: AIBridgeJob[]; className?: string; compact?: boolean; busy?: boolean; newestFirst?: boolean
  onCancel?: (result: AIBridgeCancelResult) => void; refresh?: () => Promise<void>
  onView?: (job: AIBridgeJob) => void
}
export default function AIBridgeQueueRecords({ jobs, className = 'ai-bridge-pending', compact = false, busy = false, newestFirst = false, onCancel, refresh, onView }: Props) {
  const { t } = useI18n()
  const pending = jobs.filter(job => job.executor !== 'api' && ['queued', 'claimed', 'running'].includes(job.status))
  if (newestFirst) pending.reverse()
  const cancelled = jobs.filter(job => job.executor !== 'api' && job.status === 'cancelled').reverse()
  const queued = pending.filter(job => job.status === 'queued')
  const [selected, setSelected] = useState(new Set<string>()), [working, setWorking] = useState(false), [feedback, setFeedback] = useState('')
  const request = useRef<AbortController | null>(null), alive = useRef(false)
  const currentJobs = useRef(jobs); currentJobs.current = jobs
  useEffect(() => { alive.current = true; return () => { alive.current = false; request.current?.abort() } }, [])
  const eligible = queued.map(job => job.id).join('|')
  useEffect(() => { const ids = new Set(queued.map(job => job.id)); setSelected(current => new Set([...current].filter(id => ids.has(id)))) }, [eligible])
  function select(id: string) { setSelected(current => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next }) }
  async function cancel(ids: string[]) {
    if (!onCancel || !ids.length || busy || request.current) return
    const requested = currentJobs.current.filter(job => ids.includes(job.id))
    if (requested.length !== ids.length) return
    const controller = new AbortController(); request.current = controller; setWorking(true); setFeedback('')
    let cancelledCount = 0, refusedCount = 0
    try {
      // 每条原会话单独绑定，批量选择不能越过原会话去取消其它任务。
      const groups = new Map<string, string[]>()
      for (const job of requested) groups.set(job.thread_id, [...(groups.get(job.thread_id) || []), job.id])
      for (const [thread, group] of groups) {
        // 服务端单次上限20条，分批确认后逐批保留回执，避免全选大量记录时整批失败。
        for (let offset = 0; offset < group.length; offset += 20) {
          const batch = group.slice(offset, offset + 20)
          const result = await aiApi.cancelBridge(thread, batch, controller.signal)
          if (!alive.current || controller.signal.aborted) return
          validateBridgeCancellation(result, thread, batch)
          onCancel(result); cancelledCount += result.cancelled_ids.length; refusedCount += result.not_cancelled.length
        }
      }
      if (!alive.current || controller.signal.aborted) return
      setSelected(new Set())
      setFeedback(t(refusedCount ? '已取消 {cancelled} 条，{refused} 条未取消，请查看当前状态。' : '已取消 {cancelled} 条排队记录，原文和附件保留。', { cancelled: cancelledCount, refused: refusedCount }))
      try { await refresh?.() } catch { /* 已确认取消的回执不因后续读取失败回退。 */ }
    } catch (cause) {
      if (alive.current && !controller.signal.aborted) setFeedback(t('取消结果未完全确认，请刷新记录核对。') + ' ' + t(errorMessage(cause)))
    } finally { if (request.current === controller) { request.current = null; if (alive.current) setWorking(false) } }
  }
  if (!pending.length && !cancelled.length && !feedback) return null
  const disabled = busy || working
  return <section className="ai-queue-records">
    {!!pending.length && <details className={className} open={compact}>
      <summary>{t('待电脑处理记录（{count}）', { count: pending.length })}</summary>
      {!!queued.length && onCancel && <div className="ai-queue-toolbar">
        <label><input type="checkbox" checked={queued.length > 0 && queued.every(job => selected.has(job.id))} disabled={disabled} onChange={() => setSelected(current => queued.every(job => current.has(job.id)) ? new Set() : new Set(queued.map(job => job.id)))} />{t('全选排队记录')}</label>
        <button type="button" className="ai-tool-button" disabled={disabled || !selected.size} onClick={() => { void cancel([...selected]) }}>{working ? <LoadingIndicator label={t('正在取消排队…')} /> : t('取消所选（{count}）', { count: selected.size })}</button>
      </div>}
      <ol>{pending.map((job, index) => <li key={job.id} data-queue-job={job.id}>
        <div className="ai-queue-row-heading">{onCancel && job.status === 'queued' && <label className="ai-queue-select"><input type="checkbox" aria-label={t('选择排队记录 {index}', { index: index + 1 })} checked={selected.has(job.id)} disabled={disabled} onChange={() => select(job.id)} /></label>}<p>{job.content}</p></div>
        {!!job.attachments?.length && <p>{job.attachments.map(file => file.name).join(' · ')}</p>}
        <small>{t(job.status === 'queued' ? '等待电脑处理' : job.status === 'claimed' ? '电脑已领取' : '电脑正在回答')}</small>
        {job.status !== 'queued' && <p className="small-help">{t(job.status === 'claimed' ? '电脑已领取，不能取消排队。' : '电脑正在执行，不能取消排队。')}</p>}
        {job.message && <p className="ai-bridge-diagnostic">{job.message}</p>}
        <div className="ai-bridge-review-actions">
          {onCancel && <button type="button" className="ai-tool-button" disabled={disabled || job.status !== 'queued'} data-tooltip={job.status !== 'queued' ? t('任务已领取或执行，无法取消排队。') : undefined} onClick={() => { void cancel([job.id]) }}>{t('取消排队')}</button>}
          {onView && <button type="button" className="ai-tool-button" disabled={disabled} onClick={() => onView(job)}>{t('查看原聊天')}</button>}
        </div>
      </li>)}</ol>
    </details>}
    {!!cancelled.length && <details className="ai-bridge-history ai-queue-cancelled"><summary>{t('已取消排队记录（{count}）', { count: cancelled.length })}</summary><ol>{cancelled.map(job => <li key={job.id}><p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(file => file.name).join(' · ')}</p>}<small>{t('已取消排队，原记录保留。')}</small></li>)}</ol></details>}
    {feedback && <p className="ai-queue-feedback" role="status">{feedback}</p>}
  </section>
}
