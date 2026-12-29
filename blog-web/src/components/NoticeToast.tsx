import { useEffect, useSyncExternalStore } from 'react'
import { useI18n } from '../i18n'
import { getNotice, pauseNotice, requestNoticeDismiss, resumeNotice, subscribeNotice } from '../stores/notice'
import UiIcon from './UiIcon'
import './notice-toast.css'

/** 短提示不移动页面焦点；悬停、键盘阅读和页面隐藏时保留剩余阅读时间。 */
export default function NoticeToast() {
  const { t } = useI18n()
  const notice = useSyncExternalStore(subscribeNotice, getNotice)
  const id = notice?.id
  useEffect(() => {
    if (id === undefined) return
    const visibility = () => { if (document.hidden) pauseNotice(id, 'hidden'); else resumeNotice(id, 'hidden') }
    document.addEventListener('visibilitychange', visibility)
    visibility()
    return () => { document.removeEventListener('visibilitychange', visibility); resumeNotice(id, 'hover'); resumeNotice(id, 'focus'); resumeNotice(id, 'hidden') }
  }, [id])
  if (!notice) return null
  return <div key={notice.id} className={`toast notice-toast ${notice.kind}`} data-state={notice.phase} role={notice.kind === 'error' ? 'alert' : 'status'} aria-atomic="true"
    onPointerEnter={event => { if (event.pointerType === 'mouse') pauseNotice(notice.id, 'hover') }}
    onPointerLeave={event => { if (event.pointerType === 'mouse') resumeNotice(notice.id, 'hover') }}
    onFocusCapture={() => pauseNotice(notice.id, 'focus')}
    onBlurCapture={event => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) resumeNotice(notice.id, 'focus') }}>
    <span className="notice-toast-mark" aria-hidden="true"><UiIcon name={notice.kind === 'success' ? 'check' : 'question'} size={15} /></span>
    <span className="notice-toast-text">{t(notice.text)}</span>
    <button type="button" className="icon-button notice-toast-close" disabled={notice.phase === 'leaving'} aria-label={t('关闭提示')} data-tooltip={t('关闭提示')} onClick={() => requestNoticeDismiss(notice.id)}><UiIcon name="close" size={14} /></button>
  </div>
}
