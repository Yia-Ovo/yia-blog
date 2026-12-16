import { useI18n } from '../i18n'
import { useCallback, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { Link, Navigate, useLocation } from 'react-router-dom'
import { authApi } from '../api'
import type { Identity } from '../api/types'
import { useResource } from '../hooks/useResource'
import { useSessions } from '../hooks/useSessions'
import { refreshProfile } from '../stores/session'
import StatePanel from './StatePanel'
import { adminWorkspace, hasAdminPermission } from '../lib/adminPermissions'
import type { AdminPermission } from '../lib/adminPermissions'

export default function RequireSession({ identity, superOnly = false, permission, permissionTitle = '分类维护仅向超级管理员开放', preserveEditor = false, children }: { identity: Identity; superOnly?: boolean; permission?: AdminPermission; permissionTitle?: string; preserveEditor?: boolean; children: ReactNode }) {
  const { t } = useI18n()
  const sessions = useSessions()
  const token = sessions[identity]?.token
  const location = useLocation()
  const [openedIdentity, setOpenedIdentity] = useState<Identity | null>(null)
  const profile = useResource(useCallback((signal) => token ? authApi.profile(identity, signal) : Promise.resolve(null), [identity, token]))

  useEffect(() => {
    if (profile.data && token) {
      refreshProfile(identity, profile.data, token)
      setOpenedIdentity(identity)
    }
  }, [identity, token, profile.data])

  const next = encodeURIComponent(location.pathname + location.search + location.hash)
  const login = `${identity === 'admin' ? '/admin/login' : '/login'}?next=${next}`
  const expiredEditor = !token && preserveEditor && openedIdentity === identity
  if (!token && !expiredEditor) return <Navigate replace to={login} />
  if (!expiredEditor && profile.pending) return <StatePanel kind="loading" title={t("正在打开工作区…")} />
  // 网络故障保留登录态，并允许重试；本地资料不作为管理权限依据。
  if (!expiredEditor && profile.error) return <StatePanel kind="error" message={profile.error} onRetry={profile.reload} />
  // 服务端资料与当前会话都须有效，避免同Token撤权后无权限点页面仍展示旧内容。
  if (!expiredEditor && identity === 'admin' && (profile.data?.status !== 1 || ![0, 1].includes(profile.data?.role ?? -1) || sessions.admin?.profile.status !== 1 || ![0, 1].includes(sessions.admin?.profile.role ?? -1))) return <StatePanel kind="empty" title={t('当前账号没有此操作权限')}><Link className="button secondary small" to={adminWorkspace(profile.data || undefined)}>{t('返回工作区')}</Link></StatePanel>
  if (!expiredEditor && superOnly && (profile.data?.status !== 1 || profile.data?.is_owner !== true)) return <StatePanel kind="empty" title={t(permissionTitle)}><Link className="button secondary small" to={adminWorkspace(profile.data || undefined)}>{t('返回工作区')}</Link></StatePanel>
  if (!expiredEditor && permission && (!hasAdminPermission(profile.data, permission) || !hasAdminPermission(sessions.admin?.profile, permission))) return <StatePanel kind="empty" title={t('当前账号没有此操作权限')}><Link className="button secondary small" to={adminWorkspace(sessions.admin?.profile || profile.data || undefined)}>{t('返回工作区')}</Link></StatePanel>
  // 已打开的编辑器保持同一组件实例，401 后保留用户输入；新的私有页面仍必须登录。
  return <>
    {expiredEditor && <p className="container inline-note" role="alert">{t("登录已失效，当前编辑内容仍保留在页面中。请先复制需要保留的内容，再")}<Link className="text-link" to={login}>{t("重新登录")}</Link>{t("。")}</p>}
    {children}
  </>
}
