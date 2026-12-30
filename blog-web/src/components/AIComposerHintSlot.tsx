import { useLayoutEffect, useState, type ReactNode } from 'react'
import AITransientNotice from './AITransientNotice'

interface Props {
  hint: ReactNode
  shortcut?: boolean
  hintRole?: 'status'
  notice?: string
  noticeKey?: string
}

/** 错误提示与发送快捷键共用固定高度的一行，避免提示出现或收起时顶动输入区。 */
export default function AIComposerHintSlot({ hint, shortcut, hintRole, notice, noticeKey }: Props) {
  const [dismissedKey, setDismissedKey] = useState<string | null>(null)
  const key = noticeKey || notice || ''
  useLayoutEffect(() => { if (!notice) setDismissedKey(null) }, [notice])
  const showNotice = Boolean(notice) && dismissedKey !== key
  return <div className="ai-composer-hint-slot">
    <p className={`ai-composer-hint ${shortcut ? 'ai-composer-shortcut' : 'ai-composer-primary-hint'}`} role={hintRole} hidden={showNotice || !hint}>{hint}</p>
    {notice && <AITransientNotice key={key} message={notice} onDismissed={() => setDismissedKey(key)} />}
  </div>
}
