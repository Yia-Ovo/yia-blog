import HomeUpdates from '../components/HomeUpdates'
import { useI18n } from '../i18n'

export default function DashboardView() {
  const { t } = useI18n()
  return <div className="container workspace-page dashboard-page dashboard-workspace-page">
    <header className="workspace-heading"><div><p className="eyebrow">YIA / UPDATES</p><h1 id="dashboard-title">{t('数据看板')}</h1></div></header>
    <div className="dashboard-content" role="region" aria-labelledby="dashboard-title" tabIndex={0}><HomeUpdates /></div>
  </div>
}
