import type { AIBridgeJob, AIMessage } from '../api/ai'

export function mergeOriginalBridgeMessages(history: AIMessage[] | undefined, jobs: AIBridgeJob[], acceptedRequestIDs: ReadonlySet<string> = new Set()): AIMessage[] | undefined {
  if (!history && !jobs.length) return undefined
  const requests = new Set((history || []).filter(message => message.role === 'user').map(message => message.client_request_id).filter(Boolean))
  const desktop = new Map(jobs.filter(job => job.executor !== 'api').map(job => [job.id, job]))
  const messages: AIMessage[] = (history || []).map(message => {
    const job = message.role === 'user' && message.client_request_id ? desktop.get(message.client_request_id) : undefined
    return job?.attachments?.length && !message.bridge_attachments?.length ? { ...message, bridge_attachments: job.attachments } : message
  })
  for (const job of jobs) {
    if (job.executor === 'api') {
      // 离线答复是独立记录，电脑的新快照不能替换它们。
      messages.push({ id: `api-user-${job.id}`, role: 'user', content: job.content, status: 'completed', create_at: job.created_at, sources: [] })
      const status = job.status === 'completed' ? 'completed' : ['failed', 'uncertain', 'cancelled'].includes(job.status) ? 'failed' : 'pending'
      messages.push({ id: `api-answer-${job.id}`, role: 'assistant', content: job.answer || job.message, status, create_at: job.updated_at || job.created_at, sources: [] })
    } else if (job.attachments?.length && !requests.has(job.id)) {
      const acceptedHere = acceptedRequestIDs.has(job.id)
      // 历史终态回执不能绕过原消息关联；仅保留本页刚接受、尚未同步回来的附件。
      if (!acceptedHere && !['queued', 'claimed', 'running'].includes(job.status)) continue
      messages.push({ id: `bridge-user-${job.id}`, client_request_id: job.id, role: 'user', content: job.content, status: 'completed', create_at: job.created_at, sources: [], bridge_attachments: job.attachments })
    }
  }
  return messages.sort((a, b) => (Date.parse(a.create_at) || 0) - (Date.parse(b.create_at) || 0))
}
