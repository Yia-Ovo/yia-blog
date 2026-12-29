import '../i18n/aiStudy'
import { useI18n } from '../i18n'
import useAIStudySnapshot from '../hooks/useAIStudySnapshot'
import './ai-study.css'

interface Props { originLinkId: string; studyId: string; adminToken: string; modelLabel?: string; refreshKey?: string; unsent?: boolean; onContinue?: () => void; disabled?: boolean }

export default function AIStudyStatus({ originLinkId, studyId, adminToken, modelLabel = 'Sol', refreshKey, unsent, onContinue, disabled }: Props) {
  const { t } = useI18n()
  const { snapshot, loading, error, refresh } = useAIStudySnapshot(originLinkId, studyId, adminToken, refreshKey)
  const ready = Boolean(snapshot && snapshot.revision > 0)
  return <details className="ai-study-status">
    <summary><span className="ai-study-summary">{t('云端训练')} · {modelLabel} · {t(error ? '训练状态读取失败' : loading && !snapshot ? '正在读取训练记忆…' : ready ? '云端记忆已就绪' : '尚无已保存训练')}{unsent ? ` · ${t('草稿未发送')}` : ''}</span></summary>
    <div className="ai-study-content">
      <p>{t('同项目同主题的所有模型共用训练记忆，电脑关机后也可继续。')}</p>
      <p>{t('来源项目')} <code>{originLinkId}</code> · <code>{studyId}</code></p>
      {ready && snapshot && <p>{t('最近同步：{time} · 版本 {revision}', { time: snapshot.updated_at, revision: snapshot.revision })}</p>}
      {!loading && !error && !ready && <p>{t('仅使用已同步到服务器的资料；电脑未上传的私有文件暂不可用。')}</p>}
      {snapshot?.summary && <p>{snapshot.summary}</p>}
      {snapshot?.progress && <p>{snapshot.progress}</p>}
      {snapshot?.pending_question && <p>{t('下一题')}：{snapshot.pending_question}</p>}
      <p>{t('单独发送“长期记忆化”保存当前训练，成功后显示服务器回执。')}</p>
      {unsent && <p role="status">{t('当前草稿尚未发送，未计入云端记忆。')}</p>}
      {error && <p className="form-error" role="alert">{t('训练状态读取失败')}：{error}</p>}
      <div className="ai-study-actions">
        {onContinue && <button type="button" disabled={disabled} onClick={onContinue}>{t('云端继续刷题')}</button>}
        <button type="button" disabled={loading} onClick={refresh}>{t('刷新训练状态')}</button>
      </div>
    </div>
  </details>
}
