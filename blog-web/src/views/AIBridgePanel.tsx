import { useRef, useState } from 'react'
import { aiApi, type AIBridge, type AIBridgePair } from '../api/ai'
import { errorMessage } from '../api/http'
import UiIcon from '../components/UiIcon'
import { useI18n } from '../i18n'

export default function AIBridgePanel({ value, refresh, jobs = [] }: { value: AIBridge | null; refresh: () => Promise<void>; jobs?: AIBridge['jobs'] }) {
  const { t } = useI18n()
  const dialog = useRef<HTMLDialogElement>(null)
  const [pair, setPair] = useState<AIBridgePair | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const completed = jobs.filter(job => job.status === 'completed').slice(-10).reverse()
  const review = jobs.filter(job => job.status === 'failed' || job.status === 'uncertain').reverse()
  async function createPair() {
    setBusy(true); setError(''); setPair(null)
    try { setPair(await aiApi.pairBridge()) }
    catch (cause) { setError(errorMessage(cause)) }
    finally { setBusy(false) }
  }
  async function revoke() {
    setBusy(true); setError('')
    try { await aiApi.revokeBridge(); setPair(null); await refresh() }
    catch (cause) { setError(errorMessage(cause)) }
    finally { setBusy(false) }
  }
  return <>
    <button type="button" className="ai-tool-button ai-bridge-open" aria-haspopup="dialog" aria-controls="ai-bridge-dialog" onClick={() => dialog.current?.showModal()}><UiIcon name="code" size={16} />{t(value?.device_id ? value.online ? '电脑在线' : '电脑离线' : '连接电脑')}{!!review.length && <small className="ai-bridge-review-count">{t('待核对 {count}', { count: review.length })}</small>}</button>
    <dialog ref={dialog} id="ai-bridge-dialog" className="ai-memory ai-bridge-dialog" aria-labelledby="ai-bridge-title" onClose={() => { setPair(null); setError('') }}>
      <header><h2 id="ai-bridge-title">{t('电脑自动同步')}</h2><button type="button" className="icon-button" aria-label={t('关闭电脑连接')} onClick={() => dialog.current?.close()}><UiIcon name="close" size={18} /></button></header>
      <p>{value?.device_id ? `${value.device_name} · ${t(value.online ? '电脑在线' : '电脑离线')}` : t('尚未配对电脑。')}</p>
      {!!review.length && <details className="ai-bridge-review"><summary>{t('待核对记录（{count}）', { count: review.length })}</summary><ol>{review.map(job => <li key={job.id}><p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(value => value.name).join(' · ')}</p>}<small>{t(job.status === 'failed' ? '任务未完成' : '执行状态待本机核对')}</small>{job.message && <p className="ai-bridge-diagnostic">{job.message}</p>}</li>)}</ol></details>}
      {!!completed.length && <details className="ai-bridge-history"><summary>{t('最近同步记录（{count}）', { count: completed.length })}</summary><ol>{completed.map(job => <li key={job.id}><p>{job.content}</p>{!!job.attachments?.length && <p>{job.attachments.map(value => value.name).join(' · ')}</p>}<small>{t('已同步原会话')}</small></li>)}</ol></details>}
      <p className="small-help">{t('仅你的超管账号可连接；电脑在线时接续原聊天，离线时由服务器回复。')}</p>
      <p className="small-help">{t('离线问答保留在网站；电脑恢复后保存记录，并用于后续新问题。')}</p>
      <p className="small-help">{t('在电脑运行项目里的安装脚本，粘贴下方配对码。登录 Windows 后会自动启动。')}</p>
      <pre className="ai-bridge-command">powershell -ExecutionPolicy Bypass -File .\blog-server\tools\codex-sync\install-bridge.ps1</pre>
      <button type="button" className="button primary small" disabled={busy} onClick={() => { void createPair() }}>{t(busy ? '正在处理…' : '生成配对码')}</button>
      {pair && <div className="ai-bridge-pair"><label htmlFor="ai-pair-code">{t('配对码十分钟有效，只能使用一次。')}</label><input id="ai-pair-code" value={pair.code} readOnly onFocus={event => event.currentTarget.select()} /><button type="button" className="ai-tool-button" onClick={() => { void navigator.clipboard.writeText(pair.code).catch(() => setError(t('请选中配对码并复制。'))) }}>{t('复制配对码')}</button></div>}
      {value?.device_id && <button type="button" className="ai-tool-button" disabled={busy} onClick={() => { void revoke() }}>{t('解除电脑配对')}</button>}
      {error && <p className="form-error" role="alert">{error}</p>}
    </dialog>
  </>
}
