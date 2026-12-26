import '../i18n/aiWorkspace'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import type { AIContextMode, AIMessage, AIOverview } from '../api/ai'
import { restorePreviewFocus } from '../lib/aiInteraction'
import { getAIResourceSources, getAIResourceSourceLabel, getAIResourceSourceURL, paginateAIResourceSources } from '../lib/aiResourceSources'
import { useI18n } from '../i18n'
import AIResourceMemoryPanel from './AIResourceMemoryPanel'
import UiIcon from './UiIcon'
import './ai-resources.css'

interface Props {
  open: boolean
  overview: AIOverview
  mode: AIContextMode
  messages: AIMessage[]
  conversationId: string
  disabled: boolean
  originLinkId?: string
  studyId?: string
  adminToken?: string
  onModeChange: (mode: AIContextMode) => void
  onRefresh: () => Promise<void>
  onClose: () => void
}
const sections = [{ id: 'sources', label: '资料' }, { id: 'memory', label: '记忆' }] as const
type ResourcesSection = typeof sections[number]['id']

export default function AIProjectResourcesDialog({ open, overview, mode, messages, disabled, onModeChange, onClose, originLinkId = '', studyId = '', adminToken = '' }: Props) {
  const { t } = useI18n()
  const dialog = useRef<HTMLDialogElement>(null)
  const body = useRef<HTMLDivElement>(null)
  const tabButtons = useRef<(HTMLButtonElement | null)[]>([])
  const scrollPositions = useRef<Record<ResourcesSection, number>>({ sources: 0, memory: 0 })
  const trigger = useRef<HTMLElement | null>(null)
  const opened = useRef(false)
  const [section, setSection] = useState<ResourcesSection>('sources')
  const [sourcePage, setSourcePage] = useState(1)
  const sources = getAIResourceSources(messages)
  const pagination = paginateAIResourceSources(sources, sourcePage, 6)
  useEffect(() => {
    const frame = dialog.current
    if (!open) { if (frame?.open) frame.close(); return }
    trigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setSection('sources'); setSourcePage(1)
    scrollPositions.current = { sources: 0, memory: 0 }
    if (body.current) body.current.scrollTop = 0
    opened.current = true
    frame?.showModal()
    return () => { if (frame?.open) frame.close() }
  }, [open])
  useLayoutEffect(() => { if (body.current) body.current.scrollTop = scrollPositions.current[section] }, [section])
  useEffect(() => { if (sourcePage !== pagination.page) setSourcePage(pagination.page) }, [sourcePage, pagination.page])
  function closed() { if (!opened.current) return; opened.current = false; restorePreviewFocus(dialog.current, trigger.current); trigger.current = null; onClose() }
  function close() { dialog.current?.close(); closed() }
  function changeSection(next: ResourcesSection, focus = false) {
    if (body.current) scrollPositions.current[section] = body.current.scrollTop
    setSection(next)
    if (focus) tabButtons.current[sections.findIndex(item => item.id === next)]?.focus({ preventScroll: true })
  }
  function navigateTabs(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    if (!['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return
    event.preventDefault()
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? sections.length - 1 : (index + (event.key === 'ArrowLeft' || event.key === 'ArrowUp' ? -1 : 1) + sections.length) % sections.length
    changeSection(sections[next]!.id, true)
  }
  function changeSourcePage(next: number) {
    setSourcePage(next)
    scrollPositions.current.sources = 0
    if (body.current) body.current.scrollTop = 0
  }
  return <dialog id="ai-resources-dialog" ref={dialog} className="ai-memory ai-resources-dialog" aria-labelledby="ai-resources-title" onClose={closed} onCancel={closed} onClick={event => {
    if (event.target !== event.currentTarget) return
    const rect = event.currentTarget.getBoundingClientRect()
    if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) close()
  }}>
    <header><h2 id="ai-resources-title">{t('项目资料与记忆')}</h2><button type="button" className="icon-button" aria-label={t('关闭项目资料')} onClick={close}><UiIcon name="close" size={18} /></button></header>
    <div className="ai-resources-tabs" role="tablist" aria-label={t('资料分区')} aria-orientation="horizontal">
      {sections.map((item, index) => <button key={item.id} ref={button => { tabButtons.current[index] = button }} type="button" role="tab" id={`ai-resources-tab-${item.id}`} aria-controls={`ai-resources-panel-${item.id}`} aria-selected={section === item.id} tabIndex={section === item.id ? 0 : -1} onClick={() => changeSection(item.id)} onKeyDown={event => navigateTabs(event, index)}>{t(item.label)}</button>)}
    </div>
    <div ref={body} className="ai-resources-body">
      <section id="ai-resources-panel-sources" className="ai-resources-panel" role="tabpanel" aria-labelledby="ai-resources-tab-sources" hidden={section !== 'sources'} tabIndex={0}>
        <p className="small-help">{t('查看资料不会改变当前会话、草稿或阅读位置。')}</p>
        <p className="ai-resources-count">{t('已关联 {count} 份资料', { count: overview.knowledge_documents })}</p>
        <details className="ai-resources-mode"><summary>{t('后续提问的资料模式')}</summary><p className="small-help">{t('切换问答模式会进入新对话；当前历史保留。')}</p>
          <button type="button" className="ai-tool-button" disabled={disabled} onClick={() => { onModeChange(mode === 'project' ? 'general' : 'project'); close() }}>{t(mode === 'project' ? '开始通用对话' : '开始项目资料对话')}</button>
        </details>
        <h3>{t('当前会话引用 {count} 条资料', { count: pagination.total })}</h3>
        {pagination.items.length ? <ul className="ai-resources-source-list">{pagination.items.map(source => {
          const url = getAIResourceSourceURL(source.path)
          const updated = new Date(source.updated_at)
          return <li key={source.path + ':' + source.line}><details className="ai-resources-source"><summary>{getAIResourceSourceLabel(source)}</summary>
            <div className="ai-resources-source-detail" aria-label={t('资料详情')}>
              {url ? <a href={url} target="_blank" rel="noopener noreferrer" aria-label={t('查看完整来源')}>{source.path}</a> : <code>{source.path}</code>}
              <small>{Number.isFinite(updated.getTime()) ? <>{t('资料更新于')} <time dateTime={source.updated_at}>{updated.toLocaleString()}</time></> : t('资料更新时间未知')}</small>
              {source.excerpt && <pre>{source.excerpt}</pre>}
            </div>
          </details></li>
        })}</ul> : <p className="small-help">{t('当前会话尚未引用具体资料。')}</p>}
        {pagination.pages > 1 && <nav className="ai-resources-pagination" aria-label={t('当前会话引用的资料')}>
          <button type="button" disabled={pagination.page <= 1} onClick={() => changeSourcePage(pagination.page - 1)}>{t('上一页')}</button>
          <span role="status">{t('第 {page} / {pages} 页', { page: pagination.page, pages: pagination.pages })}</span>
          <button type="button" disabled={pagination.page >= pagination.pages} onClick={() => changeSourcePage(pagination.page + 1)}>{t('下一页')}</button>
        </nav>}
      </section>
      <section id="ai-resources-panel-memory" className="ai-resources-panel" role="tabpanel" aria-labelledby="ai-resources-tab-memory" hidden={section !== 'memory'} tabIndex={0}>
        {open && <AIResourceMemoryPanel messages={messages} originLinkId={originLinkId} studyId={studyId} adminToken={adminToken} />}
      </section>
    </div>
  </dialog>
}
