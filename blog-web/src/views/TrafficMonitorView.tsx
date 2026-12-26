import '../i18n/homeUpdates'
import { Link } from 'react-router-dom'
import HomeUpdates from '../components/HomeUpdates'
import RequireSession from '../components/RequireSession'
import TrafficMonitorPanel from '../components/TrafficMonitorPanel'
import { useSessions } from '../hooks/useSessions'
import { useI18n } from '../i18n'

export default function TrafficMonitorView() {
  const { t } = useI18n()
  const { admin } = useSessions()
  return <div className="container workspace-page dashboard-workspace-page traffic-details-page">
    <header className="workspace-heading"><div><p className="eyebrow">YIA / SERVICE</p><h1 id="traffic-details-title">{t('服务可用性')}</h1></div><Link className="button secondary small" to="/dashboard" data-tooltip={t('返回数据看板')}>{t('返回数据看板')}</Link></header>
    <p className="muted dashboard-description">{t('查看服务运行状态与实时流量。')}</p>
    <div className="dashboard-content" role="region" aria-labelledby="traffic-details-title" tabIndex={0}>
    {admin ? <RequireSession identity="admin" key={admin.token}><TrafficMonitorPanel key={admin.token} /></RequireSession> : <>
      <HomeUpdates availabilityOnly showAvailabilityDetails={false} />
      <section className="workspace-panel traffic-details-login"><p>{t('管理员登录后可查看详细并发、延迟和接口指标。')}</p><Link className="button secondary" to="/admin/login?next=%2Fdashboard%2Ftraffic" data-tooltip={t('登录查看详细指标')}>{t('登录查看详细指标')}</Link></section>
    </>}
    </div>
  </div>
}
