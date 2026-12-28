import { useI18n } from '../i18n'

/** 会话标题只展示当前上下文，网站导航使用页面已有入口。 */
export default function AIWorkspaceNavigation({ title }: { title: string }) {
  const { t } = useI18n()
  return <div className="ai-workspace-navigation" data-tooltip={title}>
      <small>Yia. / {t('AI 助手')}</small>
      <strong>{title}</strong>
    </div>
}
