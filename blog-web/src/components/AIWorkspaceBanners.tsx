import '../i18n/aiWorkspace'
import { useCallback, useEffect, useRef, useState } from 'react'
import type { AIBridge, AIBridgeJob, AIForkPlan, AIImportedThread, AISharedView } from '../api/ai'
import { useI18n } from '../i18n'
import useAIDrawerDismiss from '../hooks/useAIDrawerDismiss'

interface SharedBannerProps {
  sharedLoading: boolean
  sharedRecord: AISharedView | null
  sharedOlderLoading: boolean
  sharedError: string
  hasVisibleMessages: boolean
  onLoadOlder: () => void
  onRetry: () => void
}

export function AISharedModeBanner({
  sharedLoading,
  sharedRecord,
  sharedOlderLoading,
  sharedError,
  hasVisibleMessages,
  onLoadOlder,
  onRetry,
}: SharedBannerProps) {
  const { t } = useI18n()
  return <div className="ai-import-banner">
    <p>{t('在哪聊由哪端回答，三端只同步消息和进度。')}</p>
    {sharedLoading && <p className="small-help" role="status">{t('正在读取三端共享记录…')}</p>}
    {sharedRecord && <small>{t('已显示 {shown} / {total} 条消息', { shown: sharedRecord.messages.length, total: sharedRecord.total })}</small>}
    {sharedRecord?.next_before ? <button type="button" className="ai-tool-button" disabled={sharedOlderLoading} onClick={onLoadOlder}>{t(sharedOlderLoading ? '正在读取对话…' : '加载更早消息')}</button> : null}
    {!sharedLoading && !sharedError && sharedRecord && !hasVisibleMessages && <p className="small-help">{t('三端共享记录暂无消息。')}</p>}
    {sharedError && <><p className="form-error" role="alert">{t(sharedError)}</p><button type="button" className="ai-tool-button" onClick={onRetry}>{t('重新加载')}</button></>}
  </div>
}

interface LocalBannerProps {
  importUnavailable: boolean
  importUnavailableHint: string
  originalMode: boolean
  draftCopy: boolean
  snapshotDraft: boolean
  forkPlan: AIForkPlan | null
  forkError: string
  forkNotes: string
  forkNotesDisabled: boolean
  canViewForkSource: boolean
  activeHistoryID: string
  importHistory: AIImportedThread | null
  visibleMessageCount: number
  extraMessageCount: number
  importBusy: boolean
  sending: boolean
  selected: string
  hasAttachments: boolean
  bridgeStatus: string
  importError: string
  onForkNotesChange: (value: string) => void
  onRetryFork: () => void
  onReadForkSource: () => void
  onLoadOlderImport: (id: string, before: number) => void
  onContinueImport: () => void
  onContinueOriginal: () => void
}

export function AILocalThreadBanner({
  importUnavailable,
  importUnavailableHint,
  originalMode,
  draftCopy,
  snapshotDraft,
  forkPlan,
  forkError,
  forkNotes,
  forkNotesDisabled,
  canViewForkSource,
  activeHistoryID,
  importHistory,
  visibleMessageCount,
  extraMessageCount,
  importBusy,
  sending,
  selected,
  hasAttachments,
  bridgeStatus,
  importError,
  onForkNotesChange,
  onRetryFork,
  onReadForkSource,
  onLoadOlderImport,
  onContinueImport,
  onContinueOriginal,
}: LocalBannerProps) {
  const { t } = useI18n()
  return <div className="ai-import-banner">
    {importUnavailable ? <p className="form-error" role="alert">{t(importUnavailableHint)}</p> : <>
      <p>{t(originalMode ? 'Codex 原聊天 · 在线电脑接续，离线服务器回复' : '网页副本 · 不会同步到 Codex 原聊天')}</p>
      {draftCopy && !snapshotDraft && <p className="small-help">{t('新聊天将继承最近 20 条文字记录，每条最多 4000 字；首次发送后保存，完整历史仍可在原聊天查看。')}</p>}
      {snapshotDraft && <div className="ai-fork-plan">
        <p className="small-help">{forkPlan ? t('固定快照 · 已纳入 {shown} / {total} 条文字', { shown: forkPlan.messages.length, total: forkPlan.total_messages }) : t('正在准备历史快照…')}</p>
        {forkError && <><p className="form-error" role="alert">{forkError}</p><button type="button" onClick={onRetryFork}>{t('重新加载')}</button></>}
        <p className="small-help">{t('保留完整问答，不从句中截断；未纳入的内容可查原文或补充接续说明。')}</p>
        <details><summary>{t('接续说明（可选）')}</summary><label htmlFor="ai-fork-notes">{t('填写已确认的目标、约束和待办，最多 2000 字。')}</label><textarea id="ai-fork-notes" rows={3} maxLength={2000} value={forkNotes} disabled={forkNotesDisabled} onChange={event => onForkNotesChange(event.target.value)} /></details>
      </div>}
      {canViewForkSource && <button type="button" className="ai-tool-button" onClick={onReadForkSource}>{t('查看固定原文')}</button>}
      {activeHistoryID && importHistory?.id === activeHistoryID && <>
        <small>{t('已显示 {shown} / {total} 条消息', { shown: visibleMessageCount, total: importHistory.total_messages + extraMessageCount })}</small>
        {!draftCopy && importHistory.next_before > 0 && <button type="button" className="ai-tool-button" disabled={importBusy} onClick={() => onLoadOlderImport(activeHistoryID, importHistory.next_before)}>{t('加载更早消息')}</button>}
      </>}
      {originalMode
        ? <button type="button" className="ai-tool-button" disabled={importBusy || sending || (!selected && !importHistory)} onClick={onContinueImport}>{t(selected ? '查看网页副本' : '新建网页副本')}</button>
        : <button type="button" className="ai-tool-button" disabled={importBusy || sending || hasAttachments} onClick={onContinueOriginal}>{t('在 Codex 原聊天继续')}</button>}
      {originalMode && <p className="small-help">{t(bridgeStatus)}</p>}
      {activeHistoryID && !importHistory && !importError && <p className="small-help">{t('正在读取对话…')}</p>}
      {activeHistoryID && importError && <p className="form-error" role="alert">{importError}</p>}
    </>}
  </div>
}

export function AIBridgeLiveStatusBar({
  bridge,
  pendingDesktopJobs,
  latestDesktopProblem,
  onDetails,
}: {
  bridge: AIBridge | null
  pendingDesktopJobs: AIBridgeJob[]
  latestDesktopProblem: AIBridgeJob | null
  onDetails?: () => void
}) {
  const { t } = useI18n()
  const [collapsed, setCollapsed] = useState(false)
  const noticeRef = useRef<HTMLDivElement>(null), tuck = useAIDrawerDismiss(noticeRef)
  const collapse = useCallback(() => { tuck(); setCollapsed(true) }, [tuck])
  const currentJob = pendingDesktopJobs[pendingDesktopJobs.length - 1]
  const pendingID = currentJob?.id || ''
  const problemKey = latestDesktopProblem ? `${latestDesktopProblem.id}:${latestDesktopProblem.status}` : ''
  const previousNotice = useRef({ pendingID, problemKey })
  useEffect(() => {
    const newProblem = !!problemKey && problemKey !== previousNotice.current.problemKey
    if (pendingID !== previousNotice.current.pendingID || newProblem) setCollapsed(false)
    previousNotice.current = { pendingID, problemKey }
    if (currentJob || !latestDesktopProblem) return
    const timer = window.setTimeout(collapse, 30000)
    return () => window.clearTimeout(timer)
  }, [pendingID, problemKey, collapse])
  // 手动收起隐藏整条提示，任务记录仍可从手机顶栏打开。
  if (collapsed) return null
  return <div ref={noticeRef} className={`ai-bridge-live-status${!currentJob && latestDesktopProblem ? ' ai-bridge-live-status-error' : ''}`} role="status">
    {currentJob ? (() => {
      const label = currentJob.status === 'running' ? 'Codex 正在本机处理，请稍候…' : currentJob.status === 'claimed' ? '电脑已领取，正在准备原聊天与附件…' : bridge?.online ? '已入队，等待电脑 Codex 领取…' : '电脑桥接当前离线，已排队等待重连…'
      return <><strong>{t(label)}</strong>{currentJob.message && <span>{currentJob.message}</span>}</>
    })() : latestDesktopProblem && <>
      <strong>{t(latestDesktopProblem.status === 'uncertain' ? '上次 Codex 任务状态待本机核对' : '上次 Codex 任务未完成')}</strong>
      {latestDesktopProblem.message && <span>{latestDesktopProblem.message}</span>}
    </>}
    {currentJob && latestDesktopProblem && <span className="ai-bridge-problem-hint">{t(latestDesktopProblem.status === 'uncertain' ? '上次 Codex 任务状态待本机核对' : '上次 Codex 任务未完成')}</span>}
    <div className="ai-bridge-status-actions">
      {onDetails && <button type="button" className="ai-tool-button" onClick={onDetails}>{t('查看任务详情')}</button>}
      <button type="button" className="ai-tool-button" aria-expanded="true" onClick={collapse}>{t('收起提示（保留状态）')}</button>
    </div>
  </div>
}
