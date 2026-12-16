import '../i18n/account-management'
import './workspace-nav.css'
import { useI18n } from '../i18n'
import { NavLink, useLocation } from 'react-router-dom'
import type { Identity } from '../api/types'
import { useSessions } from '../hooks/useSessions'
import UiIcon from './UiIcon'
import { hasAdminPermission } from '../lib/adminPermissions'

export default function WorkspaceNav({ identity }: { identity: Identity }) {
  const { t } = useI18n()
  const sessions = useSessions()
  const location = useLocation()
  const accounts = identity === 'admin' && ['/admin/users', '/admin/admins'].includes(location.pathname.replace(/\/+$/, ''))
  const profile = sessions.admin?.profile
  const manageAccounts = identity === 'admin' && (hasAdminPermission(profile, 'users.read') || hasAdminPermission(profile, 'admins.read'))
  return <>
    <div className="workspace-heading">
      <div><p className="eyebrow">{identity === 'admin' ? 'CONTENT STUDIO' : 'MY WRITING SPACE'}</p><h1>{identity === 'admin' ? t(accounts ? '账号管理' : "内容管理") : t("我的创作空间")}<span className="accent-dot">.</span></h1></div>
      <p className="muted">{identity === 'admin' ? t(accounts ? '管理账号与登录权限。' : "整理文章，也照顾每一次交流。") : t("让零散的想法，慢慢长成文章。")}</p>
    </div>
    <nav className={`workspace-tabs${identity === 'admin' ? ' workspace-tabs-admin' : ''}${manageAccounts ? ' workspace-tabs-accounts' : ''}`} aria-label={t("创作导航")}>
      {(identity === 'user' || hasAdminPermission(profile, 'article.read')) && <NavLink to={identity === 'admin' ? '/admin/articles' : '/me/articles'}><UiIcon name="book" size={17} />{identity === 'admin' ? t("文章管理") : t("我的文章")}</NavLink>}
      {identity === 'admin' && hasAdminPermission(profile, 'comment.review') && <NavLink to="/admin/comments"><UiIcon name="comment" size={17} />{t("评论审核")}</NavLink>}
      {identity === 'admin' && hasAdminPermission(profile, 'category.manage') && <NavLink to="/admin/categories"><UiIcon name="folder" size={17} />{t("分类管理")}</NavLink>}
      {identity === 'admin' && hasAdminPermission(profile, 'users.read') && <NavLink to="/admin/users"><UiIcon name="user" size={17} />{t('用户管理')}</NavLink>}
      {identity === 'admin' && hasAdminPermission(profile, 'admins.read') && <NavLink to="/admin/admins"><UiIcon name="user" size={17} />{t('管理员管理')}</NavLink>}
    </nav>
  </>
}
