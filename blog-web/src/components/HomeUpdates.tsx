import '../i18n/homeUpdates'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { trafficApi, type TrafficPublicSummary } from '../api/traffic'
import { useI18n } from '../i18n'
import useScrollActivity from '../hooks/useScrollActivity'
import { announcementOverview, announcements, type AnnouncementStatus } from '../lib/announcements'
import UiIcon from './UiIcon'
import './home-updates.css'

const announcementLimit = 20
const announcementStatuses = [
  { value: 'default', label: '待处理' },
  { value: 'progress', label: '进行中' },
  { value: 'success', label: '成功' },
  { value: 'warning', label: '警告' },
  { value: 'error', label: '异常' },
] as const
const statusLabel = (value: AnnouncementStatus) => announcementStatuses.find((status) => status.value === value)!.label
const shortDate = (date: string) => date.slice(5).replace('-', '.')

function formatShortUptime(seconds: number): string {
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}h ${minutes % 60}m`
  return `${Math.floor(hours / 24)}d ${hours % 24}h`
}

const availabilityBadge: Record<string, { label: string; tone: string }> = {
  healthy: { label: '运行正常', tone: 'healthy' },
  idle: { label: '运行中', tone: 'idle' },
  degraded: { label: '性能下降', tone: 'degraded' },
  overloaded: { label: '高并发限载', tone: 'overloaded' },
}

export default function HomeUpdates({ availabilityOnly = false, showAvailabilityDetails = true }: { availabilityOnly?: boolean; showAvailabilityDetails?: boolean } = {}) {
  const { t } = useI18n()
  const announcementScroll = useScrollActivity<HTMLDivElement>()
  const [summary, setSummary] = useState<TrafficPublicSummary | null>(null)
  const [summaryFailed, setSummaryFailed] = useState(false)
  const alive = useRef(true)
  const active = useRef<AbortController | null>(null)

  const loadSummary = useCallback(async (signal?: AbortSignal) => {
    active.current?.abort()
    const controller = new AbortController()
    active.current = controller
    const onAbort = () => controller.abort()
    signal?.addEventListener('abort', onAbort, { once: true })
    try {
      const value = await trafficApi.summary(controller.signal)
      if (!alive.current || controller.signal.aborted) return
      setSummary(value)
      setSummaryFailed(false)
    } catch {
      if (!alive.current || controller.signal.aborted) return
      setSummaryFailed(true)
    } finally {
      signal?.removeEventListener('abort', onAbort)
      if (active.current === controller) active.current = null
    }
  }, [])

  useEffect(() => {
    alive.current = true
    const controller = new AbortController()
    let timer: number | undefined
    const schedule = () => {
      if (timer !== undefined) window.clearTimeout(timer)
      if (!controller.signal.aborted && !document.hidden) {
        timer = window.setTimeout(() => { void tick() }, 10000)
      }
    }
    const tick = async () => {
      if (document.hidden) return
      await loadSummary(controller.signal)
      schedule()
    }
    const onVisibility = () => {
      if (!document.hidden) void tick()
      else if (timer !== undefined) { window.clearTimeout(timer); timer = undefined }
    }
    document.addEventListener('visibilitychange', onVisibility)
    void tick()
    return () => {
      alive.current = false
      document.removeEventListener('visibilitychange', onVisibility)
      controller.abort()
      active.current?.abort()
      if (timer !== undefined) window.clearTimeout(timer)
    }
  }, [loadSummary])

  const badge = summary && !summaryFailed ? (availabilityBadge[summary.status] || availabilityBadge.idle)! : null
  const successPercent = summary?.success_rate !== null && summary?.success_rate !== undefined
    ? `${(summary.success_rate * 100).toFixed(2)}%`
    : '—'

  return <section className={availabilityOnly ? undefined : 'home-updates'} aria-labelledby={availabilityOnly ? undefined : 'updates-title'}>
    {!availabilityOnly && <div className="home-updates-heading"><h2 id="updates-title">{t('小站动态')}</h2><p>{t('新的进展，也在这里记录。')}</p><span aria-hidden="true" /></div>}
    <div className={availabilityOnly ? undefined : 'home-updates-grid'}>
      {!availabilityOnly && <section className="home-update-card announcement-card" aria-labelledby="announcement-title">
        <header className="home-update-header">
          <div className="announcement-header-title"><h3 id="announcement-title"><UiIcon name="bell" size={17} />{t('系统公告')}</h3><span className="home-update-label">{t('最多显示 {count} 条', { count: announcementLimit })}</span></div>
          <ul className="announcement-status-legend" aria-label={t('公告状态说明')}>{announcementStatuses.map((status) => <li key={status.value} data-announcement-status={status.value}><span className="announcement-dot" aria-hidden="true" />{t(status.label)}</li>)}</ul>
        </header>
        <div ref={announcementScroll} className="announcement-body scrollbar-on-scroll" role="region" aria-labelledby="announcement-title" tabIndex={0}>
          <div className="announcement-overview">
            <div className="announcement-date"><time dateTime={announcementOverview.date}>{shortDate(announcementOverview.date)} <span>{announcementOverview.date.slice(0, 4)}</span></time><span className="announcement-stage" data-announcement-status={announcementOverview.status}>{t(statusLabel(announcementOverview.status))}</span></div>
            <h4>{t(announcementOverview.title)}</h4>
            <p>{t(announcementOverview.description)}</p>
          </div>
          <ol className="announcement-plans">
            {announcements.slice(0, announcementLimit).map((item) => <li key={`${item.date}-${item.title}`} data-announcement-status={item.status}><span className="announcement-dot" aria-hidden="true" /><div className="announcement-entry"><strong>{item.href ? <a className="text-link" href={item.href}>{t(item.title)}</a> : t(item.title)}</strong><p>{t(item.description)}</p><time dateTime={item.date}>{shortDate(item.date)} · {t(statusLabel(item.status))}</time></div></li>)}
          </ol>
        </div>
        <footer className="home-update-footer">{t('动态公告功能未完成，当前展示维护者确认的公告。')}</footer>
      </section>}

      {!availabilityOnly && <section className="home-update-card faq-card" aria-labelledby="faq-title">
        <header className="home-update-header"><h3 id="faq-title"><UiIcon name="question" size={17} />{t('常见问答')}</h3><span className="home-update-label unfinished-label">{t('未完成')}</span></header>
        <div className="faq-placeholder">
          <p>{t('正在整理小站的使用说明。')}</p>
          <ul>{['阅读与分类', '账号与评论', '写作与发布'].map((topic) => <li key={topic}><span>{t(topic)}</span><span className="faq-pending">{t('待整理')}</span></li>)}</ul>
        </div>
        <footer className="home-update-footer">{t('问答内容整理完成后开放。')}</footer>
      </section>}

      <section className="home-update-card availability-card" aria-labelledby="availability-title" style={{ position: 'relative' }}>
        {showAvailabilityDetails && <Link className="availability-details-link" to="/dashboard/traffic" aria-label={t('查看服务可用性详情')} data-tooltip={t('查看服务可用性详情')} style={{ position: 'absolute', inset: 0, zIndex: 1, borderRadius: 'inherit', outlineOffset: -4 }}><span className="sr-only">{t('查看服务可用性详情')}</span></Link>}
        <header className="home-update-header">
          <h3 id="availability-title"><UiIcon name="activity" size={17} />{t('服务可用性')}</h3>
          {badge
            ? <span className={`home-update-label availability-badge-${badge.tone}`}>{t(badge.label)}</span>
            : <span className="home-update-label unfinished-label">{t(summaryFailed ? '连接异常' : '读取中')}</span>}
        </header>
        {summary && !summaryFailed ? <div className="availability-metrics">
          <div className="availability-highlight">
            <strong>{successPercent}</strong>
            <span>{t(summary.window_requests > 0 ? '近 60 秒请求成功率' : '运行中 · 暂无近期流量')}</span>
          </div>
          <dl className="availability-stat-list">
            <div><dt>{t('实时吞吐')}</dt><dd>{summary.current_rps.toFixed(2)} req/s</dd></div>
            <div><dt>{t('P95 延迟')}</dt><dd>{summary.window_requests > 0 ? `${summary.p95_latency_ms} ms` : '—'}</dd></div>
            <div><dt>{t('在途并发')}</dt><dd>{summary.in_flight} / {summary.max_in_flight}</dd></div>
            <div><dt>{t('峰值并发')}</dt><dd>{summary.peak_in_flight}</dd></div>
            <div><dt>{t('连续运行')}</dt><dd>{formatShortUptime(summary.uptime_seconds)}</dd></div>
          </dl>
        </div> : <div className="availability-placeholder">
          <span className="availability-illustration" aria-hidden="true"><UiIcon name="activity" size={40} /><span /></span>
          <h4>{t(summaryFailed ? '暂无法读取监控数据' : '正在连接实时监控')}</h4>
          <p>{t(summaryFailed ? '实时流量接口暂时不可达，稍后可重试。' : '正在获取服务运行状态与并发指标。')}</p>
          {summaryFailed && <button type="button" className="button small" style={{ position: 'relative', zIndex: 2 }} onClick={() => { void loadSummary() }}>{t('重试')}</button>}
        </div>}
        <footer className="home-update-footer">{t(summaryFailed ? '实时流量接口暂时不可达，稍后可重试。' : summary ? '实时采集最近 60 秒流量样本，每 10 秒自动更新。' : '监控接入后开放。')}{showAvailabilityDetails && <span aria-hidden="true" style={{ display: 'block', marginTop: 8, color: 'var(--accent-strong)' }}>{t('查看服务可用性详情')} →</span>}</footer>
      </section>
    </div>
  </section>
}
