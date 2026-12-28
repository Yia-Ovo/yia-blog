import { useI18n } from '../i18n'

/** 手机保留显式退出专注入口，阅读模式由原书本控件直接切回。 */
export function AIWorkspaceFocusActions({ mobile, focusMode, onExit }: {
  mobile: boolean; focusMode: boolean; onExit: () => void
}) {
  const { t } = useI18n()
  if (!mobile || !focusMode) return null
  return <div className="ai-focus-actions">
    <button type="button" className="ai-tool-button ai-mobile-focus-exit" data-tooltip={t('退出专注')} onClick={onExit}>{t('退出专注')}</button>
  </div>
}

/** 会话标题只展示当前上下文，网站导航使用页面已有入口。 */
export default function AIWorkspaceNavigation({ title }: { title: string }) {
  const { t } = useI18n()
  return <div className="ai-workspace-navigation" data-tooltip={title}>
      <small>Yia. / {t('AI 助手')}</small>
      <strong>{title}</strong>
    </div>
}
