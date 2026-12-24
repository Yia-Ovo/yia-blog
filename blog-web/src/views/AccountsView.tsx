import '../i18n/account-management'
import './account-management.css'
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { accountsApi } from '../api/accounts'
import { authApi } from '../api'
import type { ManagedAdmin, ManagedUser } from '../api/accounts'
import { errorMessage } from '../api/http'
import type { Page, Profile } from '../api/types'
import Avatar from '../components/Avatar'
import Pagination from '../components/Pagination'
import StatePanel from '../components/StatePanel'
import UiIcon from '../components/UiIcon'
import WorkspaceNav from '../components/WorkspaceNav'
import { useMutation } from '../hooks/useMutation'
import useMediaQuery from '../hooks/useMediaQuery'
import { useResource } from '../hooks/useResource'
import { useSessions } from '../hooks/useSessions'
import { useI18n } from '../i18n'
import { formatDate } from '../lib/article'
import { getSessions, refreshProfile } from '../stores/session'
import { adminWorkspace, hasAdminPermission } from '../lib/adminPermissions'
import type { AdminPermission } from '../lib/adminPermissions'

type AccountKind = 'users' | 'admins'
type Account = ManagedUser | ManagedAdmin
const passwordValid = (value: string) => value.length >= 6 && value.length <= 20 && /[a-zA-Z]/.test(value) && /[0-9]/.test(value)
const roleLabels = { 0: '超级管理员', 1: '普通管理员' } as const
const roleLabel = (role: number) => roleLabels[role as keyof typeof roleLabels] || '未知角色'

export default function AccountsView({ kind }: { kind: AccountKind }) {
  const { t } = useI18n()
  const session = useSessions().admin
  const token = session?.token
  const profile = useResource(useCallback(signal => token ? authApi.profile('admin', signal) : Promise.resolve(null), [token]))
  useEffect(() => { if (profile.data && token) refreshProfile('admin', profile.data, token) }, [profile.data, token])
  // 只采用本次服务端资料；旧标签页缓存的角色或权限不能打开管理列表。
  const permission = kind === 'admins' ? 'admins.read' : 'users.read'
  const allowed = profile.data?.id === session?.profile.id && hasAdminPermission(profile.data, permission) && hasAdminPermission(session?.profile, permission)
  if (!token || profile.pending || profile.error || !allowed || !profile.data) return <div className="container workspace-page account-management-page"><WorkspaceNav identity="admin" /><section className="workspace-panel">
    {token && profile.pending ? <StatePanel kind="loading" /> : token && profile.error ? <StatePanel kind="error" message={profile.error} onRetry={profile.reload} />
      : <StatePanel kind="empty" title={t(kind === 'admins' ? '管理员管理仅向系统所有者开放' : '当前账号没有用户管理权限')} message={t('可用功能以当前账号的权限为准。')}><Link className="button secondary" to={adminWorkspace(profile.data || session?.profile)}>{t('返回工作区')}</Link></StatePanel>}
  </section></div>
  return <AccountManager key={`${kind}:${token}:${profile.data.id}`} kind={kind} token={token} profile={profile.data} />
}

function AccountManager({ kind, token, profile }: { kind: AccountKind; token: string; profile: Profile }) {
  const { t } = useI18n()
  const session = useSessions().admin
  const mobile = useMediaQuery('(max-width: 760px)')
  const [page, setPage] = useState(1)
  const accountScope = `${kind}:${token}:${profile.id}`
  const accounts = useResource<Page<Account>>(useCallback((signal) => kind === 'users'
    ? accountsApi.listUsers({ page, pageSize: 10 }, signal)
    : accountsApi.listAdmins({ page, pageSize: 10 }, signal), [kind, page, accountScope]), { keepPreviousKey: accountScope })
  const [retained, setRetained] = useState<{ page: number; data: Page<Account> }>()
  const [operationError, setOperationError] = useState('')
  const [success, setSuccess] = useState('')
  const [adminName, setAdminName] = useState('')
  const [createPassword, setCreatePassword] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [createError, setCreateError] = useState('')
  const createDialog = useRef<HTMLDialogElement>(null)
  const createTrigger = useRef<HTMLButtonElement>(null)
  const createNameInput = useRef<HTMLInputElement>(null)
  const createSubmitting = useRef(false)
  const createGeneration = useRef(0)
  const backdropPress = useRef(false)
  const listHeading = useRef<HTMLHeadingElement>(null)
  const [resetID, setResetID] = useState<number | null>(null)
  const [resetPassword, setResetPassword] = useState('')
  const resetInput = useRef<HTMLInputElement>(null)
  const { busy, run } = useMutation(page)
  const data = accounts.data || (retained?.page === page ? retained.data : undefined)
  const resetTarget = data?.list.find(account => account.id === resetID) as ManagedAdmin | undefined
  const blocked = busy || accounts.loading

  useEffect(() => { if (!accounts.loading && accounts.data) setRetained({ page, data: accounts.data }) }, [accounts.loading, accounts.data, page])
  useEffect(() => { if (resetID !== null) resetInput.current?.focus() }, [resetID])

  function can(permission: AdminPermission) { return session?.token === token && session.profile.id === profile.id && hasAdminPermission(session.profile, permission) }

  const createAllowed = can('admins.create')
  useEffect(() => {
    const dialog = createDialog.current
    if (!createOpen || !createAllowed || !dialog) return
    const previousBodyOverflow = document.body.style.overflow
    const previousRootOverflow = document.documentElement.style.overflow
    document.body.style.overflow = 'hidden'
    document.documentElement.style.overflow = 'hidden'
    dialog.showModal()
    createNameInput.current?.focus({ preventScroll: true })
    return () => {
      if (dialog.open) dialog.close()
      if (document.body.style.overflow === 'hidden') document.body.style.overflow = previousBodyOverflow
      if (document.documentElement.style.overflow === 'hidden') document.documentElement.style.overflow = previousRootOverflow
    }
  }, [createOpen, createAllowed])
  useEffect(() => {
    if (!createAllowed) {
      // 撤销权限后旧创建结果永久失效，恢复权限也不能接纳。
      createGeneration.current++
      setCreateOpen(false); setCreatePassword(''); setCreateError('')
    }
  }, [createAllowed])

  function openCreate() {
    if (blocked || !authorized('admins.create')) return
    setCreateError(''); setOperationError(''); setSuccess(''); setCreateOpen(true)
  }

  function closeCreate() {
    if (busy || createSubmitting.current) return
    setCreateOpen(false)
  }

  function finishCreateClose() {
    if (createDialog.current?.open) return
    setCreateOpen(false)
    if (!authorized('admins.create')) return
    const trigger = createTrigger.current
    if (trigger?.isConnected && !trigger.disabled) trigger.focus({ preventScroll: true })
    else if (listHeading.current?.isConnected) listHeading.current.focus({ preventScroll: true })
  }

  function outsideCreate(event: { currentTarget: HTMLDialogElement; clientX: number; clientY: number }) {
    const bounds = event.currentTarget.getBoundingClientRect()
    return event.clientX < bounds.left || event.clientX > bounds.right || event.clientY < bounds.top || event.clientY > bounds.bottom
  }

  function authorized(permission: AdminPermission) {
    const current = getSessions().admin
    return current?.token === token && current.profile.id === profile.id && hasAdminPermission(current.profile, permission)
  }

  function protectedReason(admin: ManagedAdmin) {
    if (admin.id === profile.id) return '当前登录账号，请在个人资料中维护。'
    if (admin.is_owner || admin.role === 0) return '超级管理员账号受保护。'
    if (admin.role !== 1) return '账号角色未知，请重新加载后再操作。'
    return ''
  }

  function mutate(action: () => Promise<unknown>, message: string, permission: AdminPermission, after?: () => void) {
    if (blocked || !authorized(permission)) return
    setOperationError(''); setSuccess('')
    void run(action, () => { if (authorized(permission)) { setSuccess(message); after?.(); accounts.reload() } }, cause => { if (authorized(permission)) setOperationError(errorMessage(cause)) })
  }

  function userStatus(user: ManagedUser) {
    if (blocked || !authorized('users.status')) return
    const status = user.status === 1 ? 2 : 1
    if (status === 2 && !window.confirm(t('确认禁用用户「{name}」？该账号将无法登录。', { name: user.nick_name }))) return
    mutate(() => accountsApi.setUserStatus(user.id, status), '用户状态已更新。', 'users.status')
  }

  function adminStatus(admin: ManagedAdmin) {
    if (blocked || !authorized('admins.status') || protectedReason(admin)) return
    const status = admin.status === 1 ? 0 : 1
    if (status === 0 && !window.confirm(t('确认禁用管理员「{name}」？该账号将无法登录。', { name: admin.admin_name }))) return
    mutate(() => accountsApi.setAdminStatus(admin.id, status), '管理员状态已更新。', 'admins.status')
  }

  function create() {
    if (blocked || createSubmitting.current || !authorized('admins.create')) return
    setSuccess(''); setCreateError('')
    const name = adminName.trim()
    if (!name || Array.from(name).length > 16) { setCreateError('管理员名称需要为 1–16 个字符。'); return }
    if (!passwordValid(createPassword)) { setCreateError('密码需要为 6–20 位，同时包含字母和数字。'); return }
    const generation = createGeneration.current
    createSubmitting.current = true
    void run(() => accountsApi.createAdmin(name, createPassword, 1), () => {
      if (generation !== createGeneration.current || !authorized('admins.create')) return
      setSuccess('管理员已创建。'); setAdminName(''); setCreatePassword(''); setCreateOpen(false); accounts.reload()
    }, cause => { if (generation === createGeneration.current && authorized('admins.create')) setCreateError(errorMessage(cause)) }).finally(() => { createSubmitting.current = false })
  }

  function cancelReset() { setResetID(null); setResetPassword('') }

  function reset() {
    if (blocked || !authorized('admins.password') || !resetTarget || protectedReason(resetTarget)) return
    setSuccess(''); setOperationError('')
    if (!passwordValid(resetPassword)) { setOperationError('密码需要为 6–20 位，同时包含字母和数字。'); return }
    if (!window.confirm(t('确认重置管理员「{name}」的密码？该账号需要重新登录。', { name: resetTarget.admin_name }))) return
    mutate(() => accountsApi.resetAdminPassword(resetTarget.id, resetPassword), '管理员密码已重置。', 'admins.password', cancelReset)
  }

  function reload() { if (!busy) accounts.reload() }

  function accountInfo(account: Account) {
    const isAdmin = kind === 'admins'
    const admin = account as ManagedAdmin
    const user = account as ManagedUser
    const name = isAdmin ? admin.admin_name : user.nick_name
    const enabled = account.status === 1
    const reason = isAdmin ? protectedReason(admin) : ''
    const statusLabel = !isAdmin && user.status === 3 ? '锁定' : enabled ? '启用' : '禁用'
    return { isAdmin, admin, user, name, enabled, reason, statusLabel }
  }

  function renderIdentity(account: Account) {
    const { name } = accountInfo(account)
    return <div className="account-row-identity"><Avatar url={account.avatar} name={name} /><div><strong id={`account-name-${account.id}`}>{name}</strong><span className="muted">ID {account.id}</span></div></div>
  }

  function renderStatus(account: Account) {
    const { enabled, statusLabel } = accountInfo(account)
    return <span className={`status-pill status-${enabled ? 1 : 2}`}>{t(statusLabel)}</span>
  }

  function renderActions(account: Account) {
    const { isAdmin, admin, user, name, enabled, reason } = accountInfo(account)
    if (reason) return <p className="account-protected muted">{t(reason)}</p>
    const statusPermission = isAdmin ? 'admins.status' : 'users.status'
    if (!can(statusPermission) && (!isAdmin || !can('admins.password'))) return <p className="account-protected muted">{t('当前权限仅可查看账号。')}</p>
    return <div className="row-actions account-row-actions">{can(statusPermission) && <button type="button" className="button secondary small" disabled={blocked} aria-label={t(isAdmin ? enabled ? '禁用管理员：{name}' : '启用管理员：{name}' : enabled ? '禁用用户：{name}' : '启用用户：{name}', { name })} onClick={() => isAdmin ? adminStatus(admin) : userStatus(user)}>{t(enabled ? '禁用' : '启用')}</button>}{isAdmin && <>{can('admins.password') && <button type="button" className="button secondary small" disabled={blocked} aria-label={t('重置管理员密码：{name}', { name })} onClick={() => { setResetID(admin.id); setResetPassword(''); setOperationError(''); setSuccess('') }}>{t('重置密码')}</button>}</>}</div>
  }

  return <div className="container workspace-page account-management-page"><WorkspaceNav identity="admin" /><div className="account-management-layout">
    {kind === 'admins' && createAllowed && <dialog ref={createDialog} id="account-create-dialog" className="account-create-dialog account-create" aria-labelledby="account-create-title" aria-describedby="account-create-access" onClose={finishCreateClose} onCancel={event => { event.preventDefault(); closeCreate() }} onPointerDown={event => { backdropPress.current = event.target === event.currentTarget && outsideCreate(event) }} onClick={event => { if (backdropPress.current && event.target === event.currentTarget && outsideCreate(event)) closeCreate(); backdropPress.current = false }}>
      <header className="account-create-header"><div><h2 id="account-create-title">{t('新建管理员')}</h2><p id="account-create-access">{t('仅超级管理员可创建')}</p></div><button type="button" className="icon-button account-create-close" aria-label={t('关闭新建管理员')} disabled={busy} onClick={closeCreate}><UiIcon name="close" size={18} /></button></header>
      <form className="account-create-form" onSubmit={event => { event.preventDefault(); create() }} aria-busy={busy}>
        <div className="account-create-body">
          <div className="account-create-fields">
            <label htmlFor="account-admin-name">{t('管理员名称')}<input ref={createNameInput} id="account-admin-name" autoComplete="off" value={adminName} disabled={busy} maxLength={16} required onChange={event => setAdminName(event.target.value)} /></label>
            <label htmlFor="account-create-password">{t('初始密码')}<input id="account-create-password" type="password" autoComplete="new-password" value={createPassword} disabled={busy} minLength={6} maxLength={20} required aria-describedby="account-password-help" onChange={event => setCreatePassword(event.target.value)} /><small id="account-password-help">{t('密码需要为 6–20 位，同时包含字母和数字。')}</small></label>
          </div>
          <p className="small-help account-create-permissions">{t('普通管理员可管理全部文章、审核评论、管理分类和普通用户。')}</p>
          {createError && <p className="account-create-error" role="alert">{t(createError)}</p>}
        </div>
        <footer className="account-create-footer"><button type="button" className="button secondary" aria-label={t('取消新建管理员')} disabled={busy} onClick={closeCreate}>{t('取消')}</button><button className="button primary" disabled={busy || accounts.loading}>{t(busy ? '正在提交…' : '创建管理员')}</button></footer>
      </form>
    </dialog>}
    {resetTarget && can('admins.password') && !protectedReason(resetTarget) && <section className="workspace-panel account-form-panel account-reset" aria-labelledby="account-reset-title"><div className="panel-heading"><div><h2 id="account-reset-title">{t('重置密码：{name}', { name: resetTarget.admin_name })}</h2></div></div><form className="stack-form account-form" onSubmit={event => { event.preventDefault(); reset() }} aria-busy={busy}>
      <div className="form-columns account-form-fields account-form-fields-single">
      <label htmlFor="account-reset-password">{t('新密码')}<input ref={resetInput} id="account-reset-password" type="password" autoComplete="new-password" value={resetPassword} disabled={blocked} minLength={6} maxLength={20} required aria-describedby="account-reset-help" onChange={event => setResetPassword(event.target.value)} /></label>
      </div><div className="account-form-actions"><button className="button primary" disabled={blocked}>{t(busy ? '正在提交…' : '确认重置密码')}</button><button type="button" className="button secondary" disabled={busy} onClick={cancelReset}>{t('取消')}</button></div>
      <div className="account-form-notes"><p id="account-reset-help" className="small-help">{t('密码需要为 6–20 位，同时包含字母和数字。')}</p></div>
    </form></section>}
    <section className="workspace-panel account-management-panel">
    <div className="panel-heading"><div><h2 ref={listHeading} tabIndex={-1}>{t(kind === 'users' ? '用户管理' : '管理员管理')}{data && <span className="count-label">{t('{count} 个账号', { count: data.total })}</span>}</h2><p>{t(kind === 'users' ? '查看用户账号，按需要启用或禁用。' : '维护普通管理员，重要操作前请核对账号。')}</p></div><div className="account-toolbar-actions"><button className="button secondary small" disabled={blocked} onClick={reload}>{t('刷新列表')}</button>{kind === 'admins' && createAllowed && <button ref={createTrigger} className="button primary small" aria-haspopup="dialog" aria-controls="account-create-dialog" disabled={blocked} onClick={openCreate}><UiIcon name="plus" size={16} />{t('新建管理员')}</button>}</div></div>
    {operationError && <div className="account-operation-error" role="alert"><p>{t('操作未完成，请重试操作或重新加载。')} {t(operationError)}</p><button className="button secondary small" disabled={blocked} onClick={reload}>{t('重新加载')}</button></div>}
    {success && <p className="account-success" role="status">{t(success)}</p>}
    {accounts.error && data && <div className="account-operation-error" role="alert"><p>{t('列表刷新失败，以下为上次加载的记录。')} {t(accounts.error)}</p><button className="button secondary small" disabled={blocked} onClick={reload}>{t('重新加载')}</button></div>}
    {accounts.loading && data && <p className="small-help" role="status">{t('正在刷新列表…')}</p>}
    {!data ? accounts.pending ? <StatePanel kind="loading" /> : <StatePanel kind="error" message={accounts.error} onRetry={reload} />
      : !data.list.length ? <StatePanel kind="empty" title={t(kind === 'users' ? '还没有用户账号' : '还没有管理员账号')} />
      : mobile ? <div className="account-card-list" data-updating={accounts.updating ? 'true' : undefined} aria-busy={accounts.loading || undefined} role="list" aria-label={t(kind === 'users' ? '用户账号列表' : '管理员账号列表')}>{data.list.map(account => {
        const { isAdmin, admin } = accountInfo(account)
        return <article key={account.id} className="account-card" role="listitem" aria-labelledby={`account-name-${account.id}`}>
          <div className="account-card-top">{renderIdentity(account)}{renderStatus(account)}</div>
          {isAdmin && <p className="account-card-role"><span className="sr-only">{t('角色')}：</span>{t(roleLabel(admin.role))}</p>}
          <dl className="account-card-meta"><div><dt>{t('创建时间')}</dt><dd>{formatDate(account.create_at) || '—'}</dd></div><div><dt>{t('最后登录')}</dt><dd>{account.last_login_at ? formatDate(account.last_login_at) : t('尚未登录')}</dd></div></dl>
          <div className="account-card-actions">{renderActions(account)}</div>
        </article>
      })}</div> : <div className="table-wrap account-table-wrap" data-updating={accounts.updating ? 'true' : undefined} aria-busy={accounts.loading || undefined} tabIndex={0} role="region" aria-label={t(kind === 'users' ? '用户账号列表，可横向滚动' : '管理员账号列表，可横向滚动')}><table className={`data-table account-table account-table-${kind}`}><thead><tr><th scope="col">{t('账号')}</th>{kind === 'admins' && <th scope="col">{t('角色')}</th>}<th scope="col">{t('状态')}</th><th scope="col">{t('创建时间')}</th><th scope="col">{t('最后登录')}</th><th scope="col" className="align-right">{t('操作')}</th></tr></thead><tbody>{data.list.map(account => {
        const { isAdmin, admin } = accountInfo(account)
        return <tr key={account.id}><td>{renderIdentity(account)}</td>{isAdmin && <td>{t(roleLabel(admin.role))}</td>}<td>{renderStatus(account)}</td><td className="account-date">{formatDate(account.create_at) || '—'}</td><td className="account-date">{account.last_login_at ? formatDate(account.last_login_at) : t('尚未登录')}</td><td>{renderActions(account)}</td></tr>
      })}</tbody></table></div>}
    {data && <Pagination page={data.pageNum} pages={data.pages} busy={blocked} onChange={value => { if (!blocked) { cancelReset(); setOperationError(''); setSuccess(''); setPage(value) } }} />}
  </section></div></div>
}
