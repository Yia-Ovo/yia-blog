import { useI18n } from '../i18n'
import type useAIForkPlan from '../hooks/useAIForkPlan'
import UiIcon from './UiIcon'

type Props = Pick<ReturnType<typeof useAIForkPlan>, 'forkSourceDialog' | 'forkSource' | 'forkSourceBusy' | 'forkSourceError' | 'closeForkSource' | 'readForkSource'>
export default function AIForkSourceDialog({ forkSourceDialog, forkSource, forkSourceBusy, forkSourceError, closeForkSource, readForkSource }: Props) {
  const { t } = useI18n()
  return <dialog ref={forkSourceDialog} className="ai-memory ai-fork-source" aria-label={t('查看固定原文')}>
      <button type="button" className="icon-button" aria-label={t('关闭')} onClick={closeForkSource}><UiIcon name="close" size={18} /></button>
      <h2>{forkSource?.title || t('查看固定原文')}</h2>
      {forkSourceBusy && <p>{t('正在读取对话…')}</p>}
      {forkSourceError && <p className="form-error" role="alert">{forkSourceError}</p>}
      {forkSource?.next_before ? <button type="button" disabled={forkSourceBusy} onClick={() => { void readForkSource(forkSource.next_before) }}>{t('加载更早消息')}</button> : null}
      {forkSource?.messages?.map(message => <article key={message.id}><small>{t(message.role === 'user' ? '你' : 'AI 助手')}</small><p>{message.content}</p></article>)}
    </dialog>
}
