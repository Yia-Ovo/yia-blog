import '../i18n/homeUpdates'
import { useCallback, useEffect, useRef, useState } from 'react'
import { trafficApi, type TrafficAdminMetrics } from '../api/traffic'
import { errorMessage } from '../api/http'
import { useI18n } from '../i18n'
import UiIcon from './UiIcon'
import './traffic-monitor.css'

function formatUptime(seconds: number): string {
  if (seconds < 60) return `${seconds}s`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes}m ${seconds % 60}s`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours}h ${minutes % 60}m`
  const days = Math.floor(hours / 24)
  return `${days}d ${hours % 24}h`
}

const statusText: Record<string, string> = {
  healthy: '运行正常',
  degraded: '性能下降',
  overloaded: '高并发限载',
  idle: '运行中',
}

export default function TrafficMonitorPanel() {
  const { t } = useI18n()
  const [data, setData] = useState<TrafficAdminMetrics | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [live, setLive] = useState(true)
  const alive = useRef(true)
  const active = useRef<AbortController | null>(null)

  const refresh = useCallback(async (signal?: AbortSignal) => {
    active.current?.abort()
    const controller = new AbortController()
    active.current = controller
    const onAbort = () => controller.abort()
    signal?.addEventListener('abort', onAbort, { once: true })
    try {
      const value = await trafficApi.adminMetrics(controller.signal)
      if (!alive.current || controller.signal.aborted) return
      setData(value)
      setError('')
    } catch (cause) {
      if (!alive.current || controller.signal.aborted) return
      setError(errorMessage(cause))
    } finally {
      signal?.removeEventListener('abort', onAbort)
      if (active.current === controller) active.current = null
      if (alive.current) setLoading(false)
    }
  }, [])

  const mounted = useRef(false)

  useEffect(() => {
    alive.current = true
    const controller = new AbortController()
    let timer: number | undefined
    const schedule = () => {
      if (timer !== undefined) window.clearTimeout(timer)
      if (!controller.signal.aborted && live && !document.hidden) {
        timer = window.setTimeout(() => { void tick() }, 3000)
      }
    }
    const tick = async () => {
      if (document.hidden) return
      await refresh(controller.signal)
      schedule()
    }
    const onVisibility = () => {
      if (!document.hidden && live) void tick()
      else if (timer !== undefined) { window.clearTimeout(timer); timer = undefined }
    }
    document.addEventListener('visibilitychange', onVisibility)
    // 首次挂载立即拉取一次；之后仅在开启实时轮询时拉取，避免点击「暂停轮询」多发一次请求。
    if (!mounted.current || live) {
      mounted.current = true
      void tick()
    }
    return () => {
      alive.current = false
      document.removeEventListener('visibilitychange', onVisibility)
      controller.abort()
      active.current?.abort()
      if (timer !== undefined) window.clearTimeout(timer)
    }
  }, [live, refresh])

  const timeline = data?.timeline || []
  const maxBar = Math.max(1, ...timeline.map(bucket => bucket.requests))
  const successPercent = data?.summary.success_rate !== null && data?.summary.success_rate !== undefined
    ? `${(data.summary.success_rate * 100).toFixed(2)}%`
    : '—'

  return <section className="workspace-panel traffic-monitor-panel" aria-labelledby="traffic-monitor-title">
    <header className="traffic-monitor-header">
      <div>
        <h2 id="traffic-monitor-title"><UiIcon name="activity" size={18} />{t('实时并发与流量监测')}</h2>
        <p className="traffic-monitor-sub">{t('60 秒滑动时间窗 · 并发舱壁与分片令牌桶防护')}</p>
      </div>
      <div className="traffic-monitor-actions">
        {data && <span className={`traffic-status-pill traffic-status-${data.summary.status}`}>{t(statusText[data.summary.status] || '运行中')}</span>}
        <button type="button" className="button secondary small" aria-pressed={live} onClick={() => setLive(v => !v)}>
          {t(live ? '暂停轮询' : '恢复实时轮询')}
        </button>
        <button type="button" className="button secondary small" onClick={() => { void refresh() }}>
          {t('立即刷新')}
        </button>
      </div>
    </header>

    {loading && !data ? <p className="traffic-monitor-state" role="status">{t('正在读取实时流量指标…')}</p>
      : error && !data ? <div className="traffic-monitor-state" role="alert"><p className="form-error">{error}</p><button type="button" className="button secondary small" onClick={() => { void refresh() }}>{t('重试')}</button></div>
      : data && <>
        {error && <p className="form-error traffic-inline-error" role="alert">{error}</p>}
        <div className="traffic-kpi-grid">
          <article className="traffic-kpi-card">
            <span>{t('实时吞吐 (RPS)')}</span>
            <strong>{data.summary.current_rps.toFixed(2)}</strong>
            <small>{t('近 {sec}s 共 {count} 次请求', { sec: data.summary.window_seconds, count: data.summary.window_requests })}</small>
          </article>
          <article className="traffic-kpi-card">
            <span>{t('在途并发 / 峰值')}</span>
            <strong>{data.summary.in_flight} <small>/ {data.summary.peak_in_flight}</small></strong>
            <small>{t('舱壁上限 {limit}', { limit: data.summary.max_in_flight })}</small>
          </article>
          <article className="traffic-kpi-card">
            <span>{t('延迟分位 (P50 / P95 / P99)')}</span>
            <strong>{data.p50_latency_ms} / {data.p95_latency_ms} / {data.p99_latency_ms} <small>ms</small></strong>
            <small>{t('近 60s 成功率 {rate}', { rate: successPercent })}</small>
          </article>
          <article className="traffic-kpi-card">
            <span>{t('并发防护与异常')}</span>
            <strong>{data.window_limited + data.window_shed} <small>/ {data.window_5xx} 5xx</small></strong>
            <small>{t('累计限流 {limited} · 舱壁拒载 {shed}', { limited: data.total_rate_limited, shed: data.total_shed })}</small>
          </article>
          <article className="traffic-kpi-card">
            <span>{t('Go 并发运行时')}</span>
            <strong>{data.runtime.goroutines} <small>Goroutines</small></strong>
            <small>{t('堆内存 {mb} MB · 运行 {uptime}', { mb: data.runtime.heap_alloc_mb.toFixed(1), uptime: formatUptime(data.summary.uptime_seconds) })}</small>
          </article>
        </div>

        <div className="traffic-chart-block">
          <div className="traffic-block-head">
            <h3>{t('最近 60 秒请求趋势')}</h3>
            <small>{t('累计处理 {total} 次请求', { total: data.total_requests })}</small>
          </div>
          <svg className="traffic-sparkline" viewBox="0 0 600 96" role="img" aria-label={t('最近 60 秒每秒请求数趋势图')}>
            {timeline.map((bucket, idx) => {
              const height = bucket.requests > 0 ? Math.max(4, Math.round((bucket.requests / maxBar) * 84)) : 2
              const x = idx * 10 + 1
              const y = 92 - height
              const cls = bucket.status_5xx > 0 || bucket.shed > 0 ? 'bar-error' : bucket.rate_limited > 0 ? 'bar-warn' : bucket.requests > 0 ? 'bar-active' : 'bar-idle'
              const description = `${bucket.requests} req · 5xx:${bucket.status_5xx} · 429:${bucket.rate_limited + bucket.shed}`
              return <rect key={bucket.epoch_second} x={x} y={y} width={8} height={height} rx={2} className={cls} data-tooltip={description} aria-label={description} />
            })}
          </svg>
        </div>

        {!!data.top_routes.length && <div className="traffic-routes-block">
          <div className="traffic-block-head">
            <h3>{t('热点接口分布')}</h3>
            <small>{t('按归一化路由模板统计，防高基数内存膨胀')}</small>
          </div>
          <div className="traffic-table-wrap">
            <table className="traffic-table">
              <thead>
                <tr>
                  <th>{t('接口')}</th>
                  <th>{t('请求数')}</th>
                  <th>{t('平均延迟')}</th>
                  <th>5xx</th>
                  <th>429</th>
                </tr>
              </thead>
              <tbody>
                {data.top_routes.map(item => <tr key={`${item.method}:${item.route}`}>
                  <td><code>{item.method}</code> <span>{item.route}</span></td>
                  <td>{item.requests}</td>
                  <td>{item.avg_latency_ms.toFixed(1)} ms</td>
                  <td className={item.errors_5xx > 0 ? 'traffic-cell-danger' : undefined}>{item.errors_5xx}</td>
                  <td className={item.rate_limited > 0 ? 'traffic-cell-warn' : undefined}>{item.rate_limited}</td>
                </tr>)}
              </tbody>
            </table>
          </div>
        </div>}
      </>}
  </section>
}
