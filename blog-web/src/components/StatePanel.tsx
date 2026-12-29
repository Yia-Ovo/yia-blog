import { useI18n } from '../i18n'
import type { ReactNode } from 'react'
import UiIcon from './UiIcon'
import LoadingIndicator from './LoadingIndicator'

interface Props {
  kind: 'loading' | 'error' | 'empty'
  title?: string
  message?: string
  onRetry?: () => void
  children?: ReactNode
}

export default function StatePanel({ kind, title, message, onRetry, children }: Props) {
  const { t } = useI18n()
  return <div className="state-panel" role={kind === 'error' ? 'alert' : 'status'} aria-busy={kind === 'loading'}>
    <span className={`state-icon${kind === 'loading' ? ' state-icon-loading' : ''}`}>{kind === 'loading' ? <LoadingIndicator size="large" /> : <UiIcon name={kind === 'error' ? 'code' : 'book'} size={28} />}</span>
    <h3>{t(title || (kind === 'loading' ? '正在加载…' : kind === 'error' ? '这次没能加载出来' : '这里还没有内容'))}</h3>
    {message && <p>{t(message)}</p>}
    {kind === 'error' && onRetry && <button className="button secondary small" type="button" onClick={onRetry}>{t("重新加载")}</button>}
    {children}
  </div>
}
