import '../i18n/news'
import { useSearchParams } from 'react-router-dom'
import { newsArticleLink, newsSourceLinks, type NewsItem, type NewsTopic, type NewsViewMode, type NewsFamily, type NewsCategory } from '../api/news'
import { useNewsFeed } from '../hooks/useNewsFeed'
import { discoveryGuide } from '../lib/newsDiscovery'
import { useI18n } from '../i18n'
import { positiveNumber } from '../lib/article'
import Pagination from '../components/Pagination'
import StatePanel from '../components/StatePanel'
import UiIcon from '../components/UiIcon'
import NewsSourceMenu from '../components/NewsSourceMenu'
import './news.css'

export default function NewsView() {
  const { t, locale } = useI18n()
  const [params, setParams] = useSearchParams()
  const mode: NewsViewMode = params.get('view') === 'projects' ? 'projects' : params.get('view') === 'all' || (!params.has('view') && (params.has('topic') || params.has('page'))) ? 'all' : 'focus'
  const topic = params.get('topic') || ''
  const selected: NewsTopic = mode !== 'focus' && ['go', 'ai', 'engineering'].includes(topic) ? topic as NewsTopic : ''
  const family: NewsFamily = mode === 'focus' && ['claude', 'openai', 'google', 'open-source', 'bytedance', 'black-forest'].includes(params.get('family') || '') ? params.get('family') as NewsFamily : ''
  const category: NewsCategory = mode === 'projects' ? params.get('category') === 'new-project' ? 'new-project' : '' : mode === 'focus' && ['text', 'image', 'video', 'audio', 'tool', 'tutorial'].includes(params.get('category') || '') ? params.get('category') as NewsCategory : ''
  const page = Math.min(positiveNumber(params.get('page')), 1000)
  const news = useNewsFeed(selected, page, mode, family, category)
  const topicLabel = (value: NewsTopic) => value === '' ? t('全部') : value === 'go' ? 'Go' : value === 'ai' ? 'AI' : t('工程实践')
  const kindLabel = (kind: string) => t(kind === 'project' ? 'GitHub 项目' : kind === 'tool' ? '工具新玩法' : kind === 'tutorial' ? '教程与实测' : '模型新动态')
  const categoryLabel = (value: NewsCategory) => t(value === 'text' ? '文本与推理' : value === 'image' ? '图像生成' : value === 'video' ? '视频生成' : value === 'audio' ? '语音与音乐' : value === 'tool' ? '工具与应用' : value === 'tutorial' ? '教程与实践' : '全部 AI')
  const familyLabel = (value: NewsFamily) => value === '' ? t('所有来源') : value === 'claude' ? 'Claude' : value === 'openai' ? 'OpenAI' : value === 'google' ? 'Google' : value === 'bytedance' ? 'ByteDance Seed' : value === 'black-forest' ? 'FLUX' : t('开源社区')
  const date = (value: string | null, withTime = false) => !value || !Number.isFinite(Date.parse(value)) ? '—' : new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', ...(withTime ? { hour: '2-digit', minute: '2-digit' } as const : {}) }).format(new Date(value))
  function go(nextTopic = selected, nextPage = 1) {
    const query = new URLSearchParams()
    if (params.has('view') || mode !== 'all') query.set('view', mode)
    if (family && mode === 'focus') query.set('family', family)
    if (category) query.set('category', category)
    if (nextTopic) query.set('topic', nextTopic)
    if (nextPage > 1) query.set('page', String(nextPage))
    setParams(query)
  }
  function switchMode(next: NewsViewMode) { setParams({ view: next }) }
  function switchFamily(value: NewsFamily) { const query = new URLSearchParams({ view: 'focus' }); if (value) query.set('family', value); if (category) query.set('category', category); setParams(query) }
  function switchCategory(value: NewsCategory) { const query = new URLSearchParams({ view: 'focus' }); if (family) query.set('family', family); if (value) query.set('category', value); setParams(query) }
  function projectFilter(value: '' | 'ai' | 'go' | 'new-project') { setParams(value === 'new-project' ? { view: 'projects', category: value } : value ? { view: 'projects', topic: value } : { view: 'projects' }) }
  const sources = news.data?.sources || []
  const stale = sources.filter(source => source.stale)
  const list = news.data?.list || []
  function story(item: NewsItem, featured = false, index = 0) {
    const source = sources.find(value => value.id === item.source_id)
    const link = newsArticleLink(item)
    const video = source?.format === 'video'
    const project = item.kind === 'project' && item.project
    const note = discoveryGuide(item, locale)
    const title = mode !== 'all' ? note.title : item.title
    const summary = mode !== 'all' ? note.summary : item.summary
    return <article className={`news-item ${mode === 'focus' ? `news-story story-${note.kind}` : ''} ${featured ? `news-feature feature-${index}` : ''}`} key={item.id}>
      {featured && <div className={`news-story-art art-${note.kind}`} aria-hidden="true"><span>{note.product}</span><UiIcon name={note.kind === 'tutorial' ? 'play' : note.kind === 'tool' ? 'code' : 'sun'} size={index === 0 ? 64 : 42} /><small>{kindLabel(note.kind)}</small></div>}
      <div className="news-story-body">
        <div className="news-item-meta"><span>{project ? kindLabel('project') : mode === 'focus' ? kindLabel(note.kind) : topicLabel(item.topic)}</span><span>{source?.name || item.source_id}</span>{video && <span className="news-format"><UiIcon name="play" size={12} />{t('视频')}</span>}{!project && <time dateTime={item.published_at}>{date(item.published_at)}</time>}</div>
        <h2>{link ? <a href={link} target="_blank" rel="noopener noreferrer">{title}<UiIcon name="arrow" size={18} /></a> : title}</h2>
        {summary && <p className="news-story-summary">{summary}</p>}
        {project && <div className="news-project-stats"><span>{t('累计 Star')} · {new Intl.NumberFormat(locale).format(project.stars)}</span>{project.language && <span>{project.language}</span>}<span>{t('仓库更新')} · {date(item.published_at)}</span></div>}
        {mode !== 'all' && note.why && <p className="news-story-why"><span>{t('为什么值得看')}</span>{note.why}</p>}
        <div className="news-story-bottom">{link && <a className="text-link" href={link} target="_blank" rel="noopener noreferrer">{t(project ? '查看仓库' : video ? '观看视频' : '阅读原文')}<UiIcon name={video ? 'play' : 'arrow'} size={14} /></a>}{project && link && <a className="text-link" href={`${link}/releases`} target="_blank" rel="noopener noreferrer">{t('版本发布')}<UiIcon name="arrow" size={14} /></a>}{mode !== 'all' && note.hasNote && <details className="news-original"><summary>{t(project ? '原始说明' : '原文标题')}</summary><p>{item.title}</p><p>{item.summary}</p></details>}</div>
      </div>
    </article>
  }
  return <div className={`container workspace-page news-page ${mode === 'focus' ? 'news-discovery' : ''}`}>
    <header className="workspace-heading news-heading"><div><p className="eyebrow"><UiIcon name="activity" size={16} />{t('保持好奇，试点新东西')}</p><h1>{t('AI 发现')}<span className="accent-dot">.</span></h1></div><p className="news-heading-note muted">{t('模型更新、工具玩法，还有能跟着做的实践。')}</p></header>
    <div className="news-toolbar"><div className="news-mode-tabs" aria-label={t('选择阅读方式')}><button className={mode === 'focus' ? 'selected' : ''} aria-pressed={mode === 'focus'} onClick={() => switchMode('focus')}>{mode === 'focus' && <UiIcon name="check" size={13} />}{t('精选发现')}</button><button className={mode === 'projects' ? 'selected' : ''} aria-pressed={mode === 'projects'} onClick={() => switchMode('projects')}>{mode === 'projects' && <UiIcon name="check" size={13} />}{t('GitHub 发现')}</button><button className={mode === 'all' ? 'selected' : ''} aria-pressed={mode === 'all'} onClick={() => switchMode('all')}>{mode === 'all' && <UiIcon name="check" size={13} />}{t('全部动态')}</button></div><span className="news-update">{news.error && news.data ? t('刷新失败，显示已有内容') : news.data?.refreshing ? t('正在检查更新…') : news.data?.checked_at ? t('更新检查 {time}', { time: date(news.data.checked_at, true) }) : t('每小时自动更新')}</span><button className="icon-button" aria-label={t('刷新资讯列表')} data-tooltip={t('刷新资讯列表')} disabled={news.loading} onClick={news.reload}><UiIcon name="activity" size={17} /></button></div>
    <section className="workspace-panel news-content-panel" data-updating={news.updating ? 'true' : undefined} aria-busy={news.loading || undefined} aria-label={t('技术资讯')}>
    {mode === 'focus' && <div className="news-discovery-filters"><div className="filter-row news-category-filters" aria-label={t('内容分类')}>{(['', 'text', 'image', 'video', 'audio', 'tool', 'tutorial'] as const).map(value => <button key={value} className={category === value ? 'selected' : ''} aria-pressed={category === value} onClick={() => switchCategory(value)}>{categoryLabel(value)}</button>)}</div><div className="news-source-select"><span>{t('资讯方向')}</span><NewsSourceMenu value={family} label={t('资讯方向')} options={(['', 'claude', 'openai', 'google', 'bytedance', 'black-forest', 'open-source'] as const).map(value => ({ value, label: familyLabel(value) }))} onChange={switchFamily} /></div></div>}
    {mode === 'projects' && <><div className="filter-row news-topic-filters" aria-label={t('项目方向')}>{(['', 'ai', 'go', 'new-project'] as const).map(value => <button key={value} className={(value === 'new-project' ? category === value : category === '' && selected === value) ? 'selected' : ''} aria-pressed={value === 'new-project' ? category === value : category === '' && selected === value} onClick={() => projectFilter(value)}>{value === 'new-project' ? t('新项目') : value === '' ? t('综合') : value === 'ai' ? 'AI' : 'Go'}</button>)}</div><p className="news-project-note">{t('近 30 天活跃项目按累计 Star 排序；新项目收录近 90 天创建的 AI 仓库。')}</p></>}
    {mode === 'all' && <div className="filter-row news-topic-filters" aria-label={t('资讯主题')}>{(['', 'go', 'ai', 'engineering'] as const).map(value => <button key={value} className={selected === value ? 'selected' : ''} aria-pressed={selected === value} onClick={() => go(value)}>{topicLabel(value)}</button>)}</div>}
    {news.pending ? <StatePanel kind="loading" /> : news.error && !news.data ? <StatePanel kind="error" message={news.error} onRetry={news.reload} /> : !list.length ? <StatePanel kind="empty" title={t(news.data?.refreshing ? '正在获取官方更新' : '暂时没有资讯')} message={t(news.data?.refreshing ? '首批内容准备中，稍后刷新列表。' : '可以换个主题，或稍后再来看看。')}><button className="button secondary small" onClick={news.reload}>{t('刷新资讯列表')}</button></StatePanel>
      : <div className="news-list-stage" data-updating={news.updating ? 'true' : undefined}>{mode === 'focus' ? <><div className="news-section-heading"><h2>{t(page === 1 ? '这几条，值得先看看' : '继续发现')}</h2><span>{t('模型 · 工具 · 实践')}</span></div><section className="news-feature-grid" aria-label={t('精选发现')}>{list.slice(0, 3).map((item, index) => story(item, true, index))}</section>{list.length > 3 && <><div className="news-section-heading"><h2>{t('还有这些新动向')}</h2><span>{t('从一个想法开始尝试')}</span></div><section className="news-discovery-grid">{list.slice(3).map(item => story(item))}</section></>}</>
      : mode === 'projects' ? <section className="news-project-grid" aria-label={t('GitHub 发现')}>{list.map(item => story(item))}</section> : <section className="news-list" aria-label={t('技术资讯')}>{list.map(item => story(item))}</section>}</div>}
    {news.data && <Pagination page={news.data.page} pages={news.data.pages} busy={news.loading} onChange={next => go(selected, next)} />}
    <details className="news-sources"><summary>{t('内容来源')}<span>{sources.length ? t('{count} 个来源', { count: sources.length }) : t('每小时自动更新')}{stale.length > 0 && ` · ${t('部分来源暂未更新')}`}</span></summary><p>{t('中文导读依据官方标题与公开说明，完整信息请看原文。')}</p><ul>{sources.map(source => <li key={source.id}>{Object.hasOwn(newsSourceLinks, source.id) ? <a href={newsSourceLinks[source.id]} target="_blank" rel="noopener noreferrer">{source.name}<UiIcon name="arrow" size={14} /></a> : <span>{source.name}</span>}<span>{source.stale ? t(source.last_success ? '更新暂不可用，保留上次内容' : '暂未获取到内容') : t('已更新')}{source.last_success && ` · ${date(source.last_success, true)}`}</span></li>)}</ul></details>
    </section>
    <p className="news-footnote">{t('精选按本栏关注方向整理；原文观点和模型能力以官方说明为准。')}</p>
  </div>
}
