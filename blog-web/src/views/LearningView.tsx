import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { learningApi, type LearningDocument } from '../api/learning'
import { errorMessage } from '../api/http'
import UiIcon from '../components/UiIcon'
import StatePanel from '../components/StatePanel'
import { useI18n } from '../i18n'
import { useSessions } from '../hooks/useSessions'
import { renderLearningMarkdown } from '../lib/learningMarkdown'
import './learning.css'

export default function LearningView() {
  const { admin } = useSessions()
  return admin ? <LearningWorkspace key={admin.token} /> : null
}

function LearningWorkspace() {
  const { t } = useI18n(); const navigate = useNavigate(); const [params, setParams] = useSearchParams()
  const id = params.get('doc') || ''
  const [catalog, setCatalog] = useState<LearningDocument[]>([])
  const [matches, setMatches] = useState<LearningDocument[] | null>(null)
  const [query, setQuery] = useState(''); const [searching, setSearching] = useState(false)
  const [pending, setPending] = useState(true); const [error, setError] = useState('')
  const [document, setDocument] = useState<LearningDocument | null>(null)
  const [reading, setReading] = useState(false); const [readError, setReadError] = useState('')
  const [percent, setPercent] = useState(0); const [completed, setCompleted] = useState(false)
  const [saveError, setSaveError] = useState(''); const [saving, setSaving] = useState(false)
  const drawer = useRef<HTMLDialogElement>(null); const pane = useRef<HTMLDivElement>(null)
  const searchRequest = useRef<AbortController | null>(null)

  const load = useCallback(async (signal?: AbortSignal) => {
    setPending(true); setError('')
    try { const value = await learningApi.list('', signal); if (!signal?.aborted) setCatalog(value.documents) }
    catch (cause) { if (!signal?.aborted) { setCatalog([]); setDocument(null); setError(errorMessage(cause)) } }
    finally { if (!signal?.aborted) setPending(false) }
  }, [])
  useEffect(() => { const abort = new AbortController(); void load(abort.signal); return () => { abort.abort(); searchRequest.current?.abort() } }, [load])

  useEffect(() => {
    setDocument(null); setReadError(''); setSaveError(''); setPercent(0); setCompleted(false)
    if (!id) { setReading(false); return }
    const abort = new AbortController(); setReading(true)
    void learningApi.document(id, abort.signal).then(value => {
      if (abort.signal.aborted) return
      setDocument(value); setPercent(value.progress?.percent || 0); setCompleted(value.progress?.completed || false)
    }).catch(cause => { if (!abort.signal.aborted) setReadError(errorMessage(cause)) }).finally(() => { if (!abort.signal.aborted) setReading(false) })
    return () => abort.abort()
  }, [id])

  async function search(event: React.FormEvent) {
    event.preventDefault(); searchRequest.current?.abort(); const abort = new AbortController(); searchRequest.current = abort
    setSearching(true); setError('')
    try { const value = await learningApi.list(query, abort.signal); if (!abort.signal.aborted) setMatches(query.trim() ? value.documents : null) }
    catch (cause) { if (!abort.signal.aborted) setError(errorMessage(cause)) }
    finally { if (!abort.signal.aborted) setSearching(false) }
  }

  const select = (next: string) => { setParams({ doc: next }); drawer.current?.close() }
  const html = useMemo(() => document?.format === 'md' ? renderLearningMarkdown(document.content || '', document, catalog) : '', [document, catalog])
  useLayoutEffect(() => {
    if (!document || !pane.current) return
    const element = pane.current
    element.scrollTop = Math.max(0, element.scrollHeight - element.clientHeight) * (document.progress?.percent || 0) / 100
  }, [document?.id, document?.revision, html])

  const position = useRef<{ id: string; revision: string; percent: number; completed: boolean } | null>(null)
  const writer = useRef(false); const alive = useRef(true)
  useEffect(() => { alive.current = true; return () => { alive.current = false } }, [])
  async function flush() {
    if (writer.current || !position.current) return
    writer.current = true; if (alive.current) setSaving(true)
    try {
      while (position.current) {
        const next = position.current; position.current = null
        try {
          await learningApi.progress(next.id, next.revision, next.percent, next.completed)
          if (alive.current) {
            setSaveError('')
            const update = (items: LearningDocument[]) => items.map(item => item.id === next.id ? { ...item, progress: { document_id: next.id, revision: next.revision, percent: next.percent, completed: next.completed, updated_at: new Date().toISOString() } } : item)
            setCatalog(update); setMatches(current => current ? update(current) : null)
          }
        } catch (cause) { if (alive.current) setSaveError(errorMessage(cause)) }
      }
    } finally { writer.current = false; if (alive.current) setSaving(false) }
  }
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  useEffect(() => () => { if (timer.current) clearTimeout(timer.current); void flush() }, [])
  function remember(value: number, done: boolean, immediate = false) {
    if (!document) return
    position.current = { id: document.id, revision: document.revision, percent: value, completed: done }
    if (timer.current) clearTimeout(timer.current)
    if (immediate) void flush(); else timer.current = setTimeout(() => { void flush() }, 1200)
  }
  function onScroll() {
    const element = pane.current; if (!element || !document) return
    const distance = element.scrollHeight - element.clientHeight
    const value = distance <= 0 ? 100 : Math.round(Math.max(0, Math.min(100, element.scrollTop / distance * 100)))
    if (value !== percent) { setPercent(value); remember(value, completed) }
  }
  function ask() {
    if (!document) return
    const selection = window.getSelection()
    const selected = selection?.anchorNode && pane.current?.contains(selection.anchorNode) ? selection.toString().slice(0, 1800) : ''
    const draft = `请结合项目资料讲解「${document.title}」。\n资料路径：${document.path}\n${selected ? `我正在读这段内容：\n${selected}\n请解释这一段并举例。` : '请先概括核心知识，再用一个例子帮助我理解。'}`
    void flush(); navigate('/admin/ai', { state: { learningPrompt: draft } })
  }

  const visible = matches || catalog
  const categories = [...new Set(visible.map(item => item.category))]
  const recent = [...catalog].filter(item => item.progress).sort((a,b) => (b.progress?.updated_at || '').localeCompare(a.progress?.updated_at || ''))[0]
  const catalogView = (mobile = false) => <>
    <div className="learning-catalog-heading"><p className="eyebrow">PRIVATE LIBRARY</p><h2>{t('我的学习目录')}</h2><small>{t('{count} 份资料', { count: catalog.length })}</small></div>
    <form className="learning-search" onSubmit={event => { void search(event) }}><label className="learning-sr-only" htmlFor={mobile ? 'learning-search-mobile' : 'learning-search'}>{t('搜索标题或正文')}</label><input id={mobile ? 'learning-search-mobile' : 'learning-search'} value={query} maxLength={80} placeholder={t('搜索标题或正文')} onChange={event => setQuery(event.target.value)} /><button type="submit" className="icon-button" disabled={searching} aria-label={t('搜索资料')}><UiIcon name="search" size={18} /></button></form>
    <div className="learning-directory">{categories.map(category => <details key={category} open><summary>{category.replace(/^\d+-/, '')}<small>{visible.filter(item => item.category === category).length}</small></summary><nav>{visible.filter(item => item.category === category).map(item => <button type="button" key={item.id} aria-current={id === item.id ? 'page' : undefined} onClick={() => select(item.id)}><UiIcon name={item.format === 'md' ? 'book' : 'code'} size={15} /><span><strong>{item.title}</strong><small>{item.path.split('/').slice(2,-1).join(' / ') || item.format.toUpperCase()}{item.progress ? ` · ${item.progress.completed ? t('已读完') : `${item.progress.percent}%`}` : ''}</small></span></button>)}</nav></details>)}{!pending && !visible.length && <p className="muted">{t(matches ? '没有匹配的资料' : '资料库还没有内容')}</p>}</div>
  </>
  if (pending) return <StatePanel kind="loading" title={t('正在打开学习资料…')} />
  if (error && !catalog.length) return <StatePanel kind="error" title={t('学习资料仅向资料所有者开放')} message={error} onRetry={() => { void load() }} />
  return <section className="learning-workspace">
    <header className="learning-heading"><div><p className="eyebrow">YIA / PRIVATE LIBRARY</p><h1>{t('学习资料')}<span className="accent-dot">.</span></h1></div><div><button type="button" className="icon-button learning-mobile-directory" aria-label={t('打开学习目录')} onClick={() => drawer.current?.showModal()}><UiIcon name="folder" /></button><Link className="text-link" to="/admin/ai">{t('AI 助手')}<UiIcon name="arrow" size={15} /></Link></div></header>
    <div className="learning-layout"><aside className="learning-catalog">{catalogView()}</aside><div className="learning-reader">
      {error && <p className="form-error" role="alert">{error}</p>}
      {reading ? <StatePanel kind="loading" title={t('正在打开资料…')} /> : readError ? <StatePanel kind="error" message={readError} /> : !document ? <div className="learning-welcome"><span className="learning-mark">Y.</span><p className="eyebrow">KEEP CURIOUS. KEEP LEARNING.</p><h2>{t('今天，从哪里开始？')}</h2><p>{t('选择一份资料，慢慢读懂它。')}</p>{recent && <button type="button" className="button primary" onClick={() => select(recent.id)}>{t('继续上次阅读')}<UiIcon name="arrow" size={17} /></button>}<button type="button" className="text-link learning-mobile-directory" onClick={() => drawer.current?.showModal()}>{t('打开学习目录')}</button></div> : <>
        <header className="learning-document-heading"><p className="learning-path">{document.path.replace(/^\.private\//,'')}</p><h2>{document.title}</h2><div><small>{t('更新于')} {new Date(document.updated_at).toLocaleDateString()}</small><button type="button" className="text-link" onClick={ask}>{t('问 AI')}<UiIcon name="question" size={16} /></button></div></header>
        <div ref={pane} className="learning-scroll" onScroll={onScroll} onClick={event => { const target = (event.target as HTMLElement).closest<HTMLAnchorElement>('a[data-learning-id]'); if (target?.dataset.learningId) { event.preventDefault(); select(target.dataset.learningId) } }}>
          {document.format === 'md' ? <article className="reading-content learning-body" dangerouslySetInnerHTML={{ __html: html }} /> : <pre className="learning-code"><code>{document.content}</code></pre>}
        </div>
        <footer className="learning-progress"><span>{saving ? t('正在保存…') : `${t('阅读位置')} ${percent}%`}</span><button type="button" className="text-link" aria-pressed={completed} onClick={() => { const next = !completed; setCompleted(next); remember(percent, next, true) }}><UiIcon name="check" size={16} />{t(completed ? '已读完' : '标记读完')}</button>{saveError && <button type="button" className="text-link" onClick={() => remember(percent, completed, true)}>{t('保存失败，点击重试')}</button>}</footer>
      </>}
    </div></div>
    <dialog ref={drawer} className="learning-drawer"><header><strong>{t('学习资料')}</strong><button type="button" className="icon-button" aria-label={t('关闭学习目录')} onClick={() => drawer.current?.close()}><UiIcon name="close" /></button></header>{catalogView(true)}</dialog>
  </section>
}
