import { useCallback, useEffect, useRef, useState } from 'react'
import { useI18n } from '../i18n'
import UiIcon from './UiIcon'
import useAIDrawerDismiss from '../hooks/useAIDrawerDismiss'

/** 只收起短提示，保留父层失败状态、请求编号和未发送草稿。 */
export default function AITransientNotice({ message, onDismissed }: { message: string; onDismissed?: () => void }) {
  const { t } = useI18n()
  const [visible, setVisible] = useState(true)
  const node = useRef<HTMLDivElement>(null)
  const tuck = useAIDrawerDismiss(node)
  const dismissing = useRef(false)
  const dismissed = useRef(onDismissed)
  dismissed.current = onDismissed
  const dismiss = useCallback(() => {
    if (dismissing.current) return
    dismissing.current = true
    tuck(() => dismissed.current?.())
    setVisible(false)
  }, [tuck])
  useEffect(() => { const timer = window.setTimeout(dismiss, 5000); return () => window.clearTimeout(timer) }, [dismiss])
  if (!visible) return null
  return <div ref={node} className="form-error ai-transient-notice" role="alert"><span className="ai-composer-notice-text" data-tooltip={message}>{message}</span><button type="button" className="icon-button" aria-label={t('关闭提示')} data-tooltip={t('关闭提示')} onClick={dismiss}><UiIcon name="close" size={12} /></button></div>
}
