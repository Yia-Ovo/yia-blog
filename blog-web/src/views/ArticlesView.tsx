import '../i18n/account'
import { useI18n } from '../i18n'
import { useCallback, useEffect, useState } from 'react'
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { articleApi } from '../api'
import { errorMessage } from '../api/http'
import type { Identity, ManagedArticle } from '../api/types'
import { useMutation } from '../hooks/useMutation'
import { useResource } from '../hooks/useResource'
import { articleStatuses, formatDate, positiveNumber } from '../lib/article'
import { notify } from '../stores/notice'
import WorkspaceNav from '../components/WorkspaceNav'
import StatePanel from '../components/StatePanel'
import Pagination from '../components/Pagination'
import UiIcon from '../components/UiIcon'
import { useSessions } from '../hooks/useSessions'
import { hasAdminPermission } from '../lib/adminPermissions'
import { getSessions } from '../stores/session'

export default function ArticlesView({ identity }: { identity: Identity }) {
  const { t } = useI18n()
  const adminSession = useSessions().admin
  const adminProfile = adminSession?.profile
  const canRead = identity === 'user' || hasAdminPermission(adminProfile, 'article.read') && adminProfile?.article_scope === 'all'
  const canWrite = identity === 'user' || hasAdminPermission(adminProfile, 'article.write') && adminProfile?.article_scope === 'all'
  // 管理员身份或资源范围变化时，旧列表和旧写结果立即失效。
  const articleAccess = identity === 'admin' ? `${adminSession?.token || ''}:${adminProfile?.id || 0}:${adminProfile?.role ?? -1}:${adminProfile?.article_scope || 'none'}:${canRead}:${canWrite}` : 'user'
  const [params] = useSearchParams()
  const location = useLocation()
  const navigate = useNavigate()
  const title = params.get('q') || ''
  const [search, setSearch] = useState(title)
  const status = params.get('status')
  const selected = ['0', '1', '2'].includes(status || '') ? Number(status) : undefined
  const page = positiveNumber(params.get('page'))
  const base = identity === 'admin' ? '/admin/articles' : '/me/articles'
  const newPath = identity === 'admin' ? '/admin/articles/new' : '/write/new'
  const editPath = (id: number) => identity === 'admin' ? `/admin/articles/${id}/edit` : `/write/${id}`
  useEffect(() => { setSearch(title) }, [title])
  const articles = useResource(useCallback((signal) => canRead ? articleApi.managedList(identity, { page_num: page, page_size: 10, status: selected, title }, signal) : Promise.resolve(null), [identity, page, selected, title, articleAccess, canRead]), { keepPreviousKey: articleAccess })
  const { busy, run } = useMutation(`${location.key}:${articleAccess}`)

  function canEdit() {
    return canWrite
  }

  function go(nextPage = 1, nextStatus: number | null | undefined = selected) {
    const query = new URLSearchParams()
    if (nextPage > 1) query.set('page', String(nextPage))
    if (nextStatus !== null && nextStatus !== undefined) query.set('status', String(nextStatus))
    if (search.trim()) query.set('q', search.trim())
    void navigate({ pathname: base, search: query.toString() })
  }

  function remove(article: ManagedArticle) {
    const authorized = () => {
      if (identity === 'user') return true
      const current = getSessions().admin
      return current?.token === adminSession?.token && current?.profile.id === adminProfile?.id && current?.profile.article_scope === adminProfile?.article_scope && hasAdminPermission(current?.profile, 'article.write')
    }
    if (busy || !canEdit() || !authorized() || !window.confirm(t('确认删除《{title}》？删除后将不再展示。', { title: article.title })) || !authorized()) return
    void run(() => articleApi.remove(identity, article.id), () => {
      if (!authorized()) return
      notify('文章已删除。')
      if (articles.data?.list.length === 1 && page > 1) go(page - 1)
      else articles.reload()
    }, (cause) => { if (authorized()) notify(errorMessage(cause), 'error') })
  }

  if (!canRead) return <div className="container workspace-page"><WorkspaceNav identity={identity} /><StatePanel kind="empty" title={t('当前账号没有此操作权限')} /></div>

  return <div className="container workspace-page"><WorkspaceNav identity={identity} />
    <section className="workspace-panel">
      <div className="panel-heading"><div><h2>{t(identity === 'admin' ? '所有文章' : '我的文章')}{articles.data && <span className="count-label">{t('{count} 篇', { count: articles.data.total })}</span>}</h2><p>{t('在这里继续草稿，或管理已经发布的记录。')}</p></div>{canWrite && <Link className="button primary small" to={newPath}><UiIcon name="plus" size={18} />{t('新建文章')}</Link>}</div>
      <div className="table-toolbar">
        <div className="filter-row"><button disabled={busy} className={selected === undefined ? 'selected' : ''} aria-pressed={selected === undefined} onClick={() => go(1, null)}>{t('全部')}</button>{articleStatuses.map((label, value) => <button key={value} disabled={busy} className={selected === value ? 'selected' : ''} aria-pressed={selected === value} onClick={() => go(1, value)}>{t(label)}</button>)}</div>
        <form className="search-box compact" onSubmit={(event) => { event.preventDefault(); if (!busy) go() }}><UiIcon name="search" size={17} /><label className="sr-only" htmlFor="managed-search">{t('搜索管理文章标题')}</label><input id="managed-search" value={search} onChange={(event) => setSearch(event.target.value)} disabled={busy} type="search" placeholder={t('搜索标题…')} maxLength={128} /><button disabled={busy}>{t('搜索')}</button></form>
      </div>
      {articles.pending ? <StatePanel kind="loading" />
        : articles.error ? <StatePanel kind="error" message={articles.error} onRetry={articles.reload} />
        : !articles.data?.list.length ? <StatePanel kind="empty" title={t('这里还没有文章')} message={t('可以换个筛选条件，也可以从一篇新草稿开始。')}>{canWrite && <Link className="button secondary small" to={newPath}>{t('写一篇文章')}</Link>}</StatePanel>
        : <div className="table-wrap" data-updating={articles.updating ? 'true' : undefined} aria-busy={articles.loading || undefined}><table className="data-table"><thead><tr><th>{t('文章')}</th><th>{t('状态')}</th><th className="date-column">{t('最后更新')}</th><th className="align-right">{t('操作')}</th></tr></thead><tbody>
          {articles.data.list.map((article) => <tr key={article.id}>
            <td>{canEdit() ? <Link className="table-title" to={editPath(article.id)}>{article.title}</Link> : <strong className="table-title">{article.title}</strong>}<p className="table-excerpt">{article.summary || t('暂未填写摘要')}</p></td>
            <td><span className={`status-pill status-${article.status}`}>{t(articleStatuses[article.status])}</span></td><td className="date-column muted">{formatDate(article.update_at)}</td>
            <td><div className="row-actions">{canEdit() && <Link to={editPath(article.id)} className="link-button">{t('编辑')}</Link>}{article.status === 1 && <Link to={`/articles/${article.id}`} className="icon-button" aria-label={t('阅读文章：{title}', { title: article.title })}><UiIcon name="eye" size={17} /></Link>}{canEdit() && <button className="icon-button danger-text" disabled={busy} aria-label={t('删除文章：{title}', { title: article.title })} onClick={() => remove(article)}><UiIcon name="trash" size={17} /></button>}</div></td>
          </tr>)}
        </tbody></table></div>}
      {articles.data && <Pagination page={articles.data.pageNum} pages={articles.data.pages} busy={articles.loading || busy} onChange={(next) => go(next)} />}
    </section>
  </div>
}
