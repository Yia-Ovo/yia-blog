import type { AIBridgeCancelResult, AIBridgeJob } from '../api/ai'

const statuses = new Set(['queued', 'claimed', 'running', 'completed', 'failed', 'uncertain', 'cancelled'])
/** 只接受完整逐条回执，不能把部分响应或未知状态当作取消成功。 */
export function validateBridgeCancellation(value: AIBridgeCancelResult, thread: string, ids: string[]): void {
  const fail = () => { throw new Error('服务响应格式不正确，请稍后重试。') }
  if (!value || !Array.isArray(value.jobs) || !Array.isArray(value.cancelled_ids) || !Array.isArray(value.not_cancelled)) return fail()
  const requested = new Set(ids), covered = [...value.cancelled_ids, ...value.not_cancelled.map(item => item?.id)]
  if (new Set(covered).size !== ids.length || covered.length !== ids.length || covered.some(id => !requested.has(id))) return fail()
  if (new Set(value.jobs.map(job => job?.id)).size !== value.jobs.length) return fail()
  for (const job of value.jobs) if (!job || !requested.has(job.id) || job.thread_id !== thread || !statuses.has(job.status) || typeof job.content !== 'string' || !Number.isFinite(Date.parse(job.updated_at))) return fail()
  for (const id of value.cancelled_ids) if (!value.jobs.some(job => job.id === id && job.status === 'cancelled')) return fail()
  for (const item of value.not_cancelled) {
    if (!item || typeof item.id !== 'string') return fail()
    const job = value.jobs.find(job => job.id === item.id)
    if (item.reason === 'not_found') {
      if (job || item.status !== 'missing') return fail()
    } else {
      if (!job || job.status !== item.status) return fail()
      if (item.reason === 'not_queued') {
        if (!['completed', 'failed', 'uncertain'].includes(item.status)) return fail()
      } else if (!['claimed', 'running'].includes(item.reason) || item.status !== item.reason) return fail()
    }
  }
}

/** 服务端确认的取消状态优先；其它回执只合并较新的状态，不回退已完成记录。 */
export function mergeBridgeCancellation(jobs: AIBridgeJob[], result: AIBridgeCancelResult): AIBridgeJob[] {
  const incoming = new Map(result.jobs.map(job => [job.id, job]))
  return jobs.map(job => {
    const next = incoming.get(job.id)
    if (!next || next.thread_id !== job.thread_id) return job
    if (next.status !== 'cancelled' && (Date.parse(next.updated_at) < Date.parse(job.updated_at) || ['completed', 'failed', 'uncertain', 'cancelled'].includes(job.status))) return job
    return { ...job, ...next, attachments: next.attachments || job.attachments }
  })
}
