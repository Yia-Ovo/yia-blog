import { useCallback, useRef, type Dispatch, type RefObject, type SetStateAction } from 'react'
import type { AIBridge, AIBridgeCancelResult, AIBridgeJob } from '../api/ai'
import { mergeBridgeCancellation } from '../lib/aiBridgeCancellation'

export default function useAIBridgeReceipts(scope: string, reviewed: RefObject<Map<string, string>>, revision: RefObject<number>, readRequest: RefObject<AbortController | null>, setBridge: Dispatch<SetStateAction<AIBridge | null>>) {
  const cancelled = useRef(new Map<string, { job: AIBridgeJob; device: string }>()), identity = useRef(scope)
  if (identity.current !== scope) { identity.current = scope; cancelled.current.clear(); reviewed.current.clear() }
  // 读取合并使用当前缓存；保持引用稳定，设备首次加载不重启轮询或取消手动刷新。
  const preserveBridgeReviews = useCallback((value: AIBridge | null) => {
    if (!value) return null
    const ids = new Set(value.jobs.map(job => job.id))
    for (const id of reviewed.current.keys()) if (!ids.has(id)) reviewed.current.delete(id)
    return { ...value, jobs: value.jobs.map(job => {
      const receipt = cancelled.current.get(job.id)
      const current = receipt?.device === value.device_id && receipt.job.thread_id === job.thread_id ? { ...job, ...receipt.job, attachments: receipt.job.attachments || job.attachments } : job
      return current.reviewed_at || !reviewed.current.has(job.id) ? current : { ...current, reviewed_at: reviewed.current.get(job.id) }
    }) }
  }, [reviewed])
  const acceptBridgeCancellation = useCallback((result: AIBridgeCancelResult) => {
    // 旧账号或旧设备的迟到回执不能重新写入当前身份的缓存。
    if (identity.current !== scope) return
    revision.current++; readRequest.current?.abort()
    setBridge(current => {
      if (!current || identity.current !== scope) return current
      for (const job of result.jobs) if (job.status === 'cancelled') cancelled.current.set(job.id, { job, device: current.device_id })
      while (cancelled.current.size > 200) cancelled.current.delete(cancelled.current.keys().next().value!)
      return preserveBridgeReviews({ ...current, jobs: mergeBridgeCancellation(current.jobs, result) })
    })
  }, [scope, revision, readRequest, setBridge, preserveBridgeReviews])
  return { preserveBridgeReviews, acceptBridgeCancellation }
}
