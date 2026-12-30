import type { AIModelKey, AIModelOption, AIOverview } from '../api/ai'
import type { ProjectLink } from '../api/aiProjectLink'
import { useI18n } from '../i18n'
import { aiReplyModelName } from '../lib/aiModels'
import AIHistoryList from './AIHistoryList'
import { projectLinkEngineLabel, projectLinkStateLabel } from './AIProjectLinkPanel'
import UiIcon from './UiIcon'

export interface AIHistoryEntry {
  id: string
  title: string
  updatedAt: string
  source: 'web' | 'codex' | 'link'
  model?: AIModelKey
  link?: ProjectLink
  originLinkId?: string
  originImportId?: string
}

interface Props {
  overview: AIOverview
  privateKnowledge: boolean
  projectLinkID: string
  originalMode: boolean
  localThreadID: string
  selected: string
  sending: boolean
  importBusy: boolean
  attachmentBusy: boolean
  importsLoaded: boolean
  overviewRefreshError: string
  overviewRefreshBusy: boolean
  importError: string
  importDirectoryError: string
  suppressErrors?: boolean
  modelOptions: AIModelOption[]
  entries: AIHistoryEntry[]
  onNewThread: () => void
  onSelectLink: (id: string) => void
  onSelectImport: (id: string) => void
  onSelectWeb: (id: string) => void
  onRefreshOverview: () => void
}

export default function AIHistorySidebarContent({
  overview,
  privateKnowledge,
  projectLinkID,
  originalMode,
  localThreadID,
  selected,
  sending,
  importBusy,
  attachmentBusy,
  importsLoaded,
  overviewRefreshError,
  overviewRefreshBusy,
  importError,
  importDirectoryError,
  suppressErrors = false,
  modelOptions,
  entries,
  onNewThread,
  onSelectLink,
  onSelectImport,
  onSelectWeb,
  onRefreshOverview,
}: Props) {
  const { t } = useI18n()
  const renderEntry = (item: AIHistoryEntry, label?: string, child = false) => <button
        type="button"
        key={`${item.source}:${item.id}`}
        data-history-source={item.source}
        className={[item.source === 'link' && item.link && !item.link.enabled ? 'ai-history-link-closed' : '', child ? 'ai-history-linked-child' : ''].filter(Boolean).join(' ') || undefined}
        data-tooltip={label ? item.title : undefined}
        disabled={sending || importBusy || attachmentBusy}
        aria-current={(item.source === 'link' ? projectLinkID === item.id : item.source === 'codex' ? !projectLinkID && originalMode && localThreadID === item.id : !projectLinkID && !originalMode && selected === item.id) ? 'true' : undefined}
        onClick={() => item.source === 'link' ? onSelectLink(item.id) : item.source === 'codex' ? onSelectImport(item.id) : onSelectWeb(item.id)}
      >
        <UiIcon name={item.source === 'link' ? 'folder' : 'comment'} size={15} />
        <span>
          <strong>{label || item.title}</strong>
          {label && <span className="sr-only">{item.title}</span>}
          <span className="ai-history-meta">
            <span className="ai-history-source">{item.source === 'link' && item.link ? projectLinkEngineLabel(item.link.engine) : item.source === 'codex' ? 'Codex' : t('网页')}</span>
            {item.source === 'link' && item.link && <span className={`ai-history-model${item.link.enabled && item.link.online ? ' ai-history-link-online' : ''}`}>{t(projectLinkStateLabel(item.link))}</span>}
            {item.source === 'web' && item.model && <span className="ai-history-model">{aiReplyModelName(item.model, modelOptions)}</span>}
            <small>{new Date(item.updatedAt).toLocaleDateString()}</small>
          </span>
        </span>
      </button>
  const belongsTo = (child: AIHistoryEntry, parent: AIHistoryEntry) => child.source === 'web' && (parent.source === 'link' ? child.originLinkId === parent.id : parent.source === 'codex' && child.originImportId === parent.id)
  const rendered = new Set<string>()
  const historyRows = entries.map(item => {
    const key = item.source + ':' + item.id
    if (rendered.has(key)) return null
    const parent = item.source === 'web' ? entries.find(candidate => belongsTo(item, candidate)) : item
    const children = parent ? entries.filter(candidate => belongsTo(candidate, parent)) : []
    if (parent && children.length) {
      rendered.add(parent.source + ':' + parent.id)
      children.forEach(child => rendered.add(child.source + ':' + child.id))
      return <section className="ai-history-group" key={parent.source + ':' + parent.id} aria-label={t('关联对话')}>
        <header><strong>{parent.title}</strong><small>{t('关联对话')}</small></header>
        {renderEntry(parent, t('电脑原会话'))}
        {children.map(child => renderEntry(child, t('云端接续'), true))}
      </section>
    }
    rendered.add(key)
    return renderEntry(item)
  })

  return <>
    <div className="ai-project-card"><span className="ai-project-mark">Y<span>.</span></span><div><strong>{privateKnowledge ? 'yia-blog' : t('通用聊天')}</strong><small>{t(privateKnowledge ? '项目与面试资料' : '独立对话')}</small></div></div>
    <button type="button" className="ai-new-thread" disabled={sending} onClick={onNewThread}><UiIcon name="plus" size={17} />{t('新建对话')}</button>
    <p className="ai-rail-label">{t('历史对话')}</p>
    <AIHistoryList label={t('历史对话')}>
      {historyRows}
      {!entries.length && <p className="ai-rail-empty">{t(!importsLoaded && overview.conversations.some(item => item.origin_import_id) ? '本地会话目录同步中…' : '你的对话会保存在这里。')}</p>}
    </AIHistoryList>
    {!suppressErrors && overviewRefreshError && <div className="ai-overview-error"><p className="form-error" role="alert">{t('对话列表暂时无法刷新，已发送的消息已保留。')}</p><button type="button" className="ai-tool-button" disabled={overviewRefreshBusy || sending} onClick={onRefreshOverview}>{t('重新加载')}</button></div>}
    {!suppressErrors && overview.private_knowledge_enabled && (importError || importDirectoryError) && <p className="form-error" role="alert">{importError || importDirectoryError}</p>}
    <div className="ai-rail-footer"><span><i className="ai-status-dot" />{projectLinkID ? t('项目实时互通') : originalMode ? t('Codex 原聊天') : privateKnowledge ? t('已关联 {count} 份资料', { count: overview.knowledge_documents }) : t('通用聊天 · 未关联站主私有资料')}</span><small>{t(projectLinkID ? '指令同步到本机对话，按有序队列实时回流。' : originalMode ? '电脑在线时接续原聊天，离线时由服务器回复。' : '对话自动保存，可以跨设备继续。')}</small></div>
  </>
}
