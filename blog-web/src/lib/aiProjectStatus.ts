import type { ProjectInput } from '../api/aiProjectLink'

export const projectInputStatusText = (status: ProjectInput['status']) => ({
    queued: '等待电脑领取',
    claimed: '电脑已领取',
    running: '正在回复…',
    completed: '已完成',
    failed: '未完成',
    cancelled: '已取消',
    uncertain: '结果待核对',
    stale_archived: '旧版本迟到归档',
  }[status] || status)
