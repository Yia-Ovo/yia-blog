import HomeUpdates from '../components/HomeUpdates'
import TrafficMonitorPanel from '../components/TrafficMonitorPanel'
import { useSessions } from '../hooks/useSessions'
import { useI18n } from '../i18n'

export default function DashboardView() {
  const { t } = useI18n()
  const { admin } = useSessions()
  return <div className="container workspace-page dashboard-page">
    <header className="workspace-heading"><div><p className="eyebrow">YIA / UPDATES</p><h1>{t('数据看板')}</h1></div></header>
    <HomeUpdates />
    {admin && <TrafficMonitorPanel key={admin.token} />}
  </div>
}
