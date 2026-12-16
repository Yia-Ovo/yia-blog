import { act } from 'react'
import { createRoot } from 'react-dom/client'
import type { Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { accountsApi } from '../src/api/accounts'
import type { ManagedAdmin, ManagedUser } from '../src/api/accounts'
import type { Profile } from '../src/api/types'
import { accountManagementMessages } from '../src/i18n/account-management'
import { setLocale } from '../src/i18n'
import { clearSession, refreshProfile, saveSession } from '../src/stores/session'
import AccountsView from '../src/views/AccountsView'

let container: HTMLDivElement
let root: Root
let users: ManagedUser[]
let admins: ManagedAdmin[]
let serverProfile: Profile
const originalShowModal = Object.getOwnPropertyDescriptor(HTMLDialogElement.prototype, 'showModal')
const originalClose = Object.getOwnPropertyDescriptor(HTMLDialogElement.prototype, 'close')
let previousBodyOverflow: string
let previousRootOverflow: string
const createDialog = () => container.querySelector<HTMLDialogElement>('.account-create-dialog')!
async function openCreate() { if (!createDialog()?.open) await click('新建管理员') }
const ownerPermissions = ['article.read', 'article.write', 'comment.review', 'category.manage', 'users.read', 'users.status', 'admins.read', 'admins.create', 'admins.status', 'admins.password', 'admins.roles', 'audit.read']
const permissionsFor = (role: number) => role === 1 ? ownerPermissions.slice(0, 6) : ownerPermissions
const reply = (data: unknown = null, code = 200, msg = 'Request failed') => new Response(JSON.stringify({ code, msg, data }), { status: 200 })
const list = <T,>(rows: T[], total = rows.length, page = 1) => ({ list: rows, total, page, page_size: 10 })
const date = '2026-12-14T09:00:00+08:00'

function login(role = 0, token = 'admin-token') {
  serverProfile = { id: 8, admin_name: 'current_super', avatar: '', role, status: 1, permissions: [...permissionsFor(role)], article_scope: 'all', is_owner: role === 0 } as unknown as Profile
  saveSession('admin', { token, expire: '', data: serverProfile })
  saveSession('user', { token: 'user-token', expire: '', data: { id: 99, nick_name: 'reader', avatar: '', status: 1 } })
}

async function open(kind: 'users' | 'admins' = 'users') {
  await act(async () => { root.render(<MemoryRouter initialEntries={[`/admin/${kind}`]}><AccountsView kind={kind} /></MemoryRouter>) })
}

function action(label: string) {
  const found = Array.from(container.querySelectorAll<HTMLButtonElement>('button')).find(element => element.getAttribute('aria-label') === label || element.textContent?.trim() === label)
  expect(found, `button: ${label}`).toBeDefined()
  return found!
}

async function click(label: string) { await act(async () => { action(label).click() }) }

async function change(selector: string, value: string) {
  if (selector === '#account-admin-name' || selector === '#account-create-password') await openCreate()
  const element = container.querySelector<HTMLInputElement>(selector)!
  expect(element, selector).not.toBeNull()
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(element, value)
    element.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

async function submit(selector: string) {
  await act(async () => { container.querySelector(selector)!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
}

const calls = () => vi.mocked(fetch).mock.calls
const writes = () => calls().filter(([, options]) => options?.method === 'POST')
const lastWrite = () => {
  const [url, options] = writes().at(-1)!
  return { url: String(url), body: JSON.parse(String(options?.body)), headers: options?.headers }
}

function mobileViewport(initialWidth: number) {
  let width = initialWidth
  const listeners = new Set<() => void>()
  const media = {
    get matches() { return width <= 760 },
    media: '(max-width: 760px)', onchange: null,
    addEventListener: (_name: string, listener: () => void) => listeners.add(listener),
    removeEventListener: (_name: string, listener: () => void) => listeners.delete(listener),
    addListener: (listener: () => void) => listeners.add(listener),
    removeListener: (listener: () => void) => listeners.delete(listener),
    dispatchEvent: () => true,
  } as unknown as MediaQueryList
  vi.stubGlobal('matchMedia', vi.fn(() => media))
  return { resize: (next: number) => { width = next; listeners.forEach(listener => listener()) } }
}

beforeEach(() => {
  previousBodyOverflow = document.body.style.overflow
  previousRootOverflow = document.documentElement.style.overflow
  // JSDOM只模拟原生开关和close事件，真实模态焦点约束由浏览器验收验证。
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function(this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function(this: HTMLDialogElement) { this.open = false; this.dispatchEvent(new Event('close')) } },
  })
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  setLocale('zh-CN'); clearSession('user'); clearSession('admin')
  users = [
    { id: 11, nick_name: 'enabled_user', avatar: '', status: 1, create_at: date },
    { id: 12, nick_name: 'disabled_user', avatar: '', status: 2, create_at: date, last_login_at: date },
    { id: 13, nick_name: 'locked_user', avatar: '', status: 3, create_at: date },
  ]
  admins = [
    { id: 8, admin_name: 'current_super', avatar: '', role: 0, status: 1, create_at: date },
    { id: 9, admin_name: 'another_super', avatar: '', role: 0, status: 1, create_at: date },
    { id: 21, admin_name: 'enabled_admin', avatar: '', role: 1, status: 1, create_at: date },
    { id: 22, admin_name: 'disabled_admin', avatar: '', role: 1, status: 0, create_at: date },
  ]
  vi.stubGlobal('fetch', vi.fn().mockImplementation(async (url: string | URL | Request, options?: RequestInit) => {
    const path = String(url)
    if (path.endsWith('/admin/getInfo')) return reply(serverProfile)
    if (options?.method === 'POST') return reply()
    return reply(path.includes('/admin/users') ? list(users) : list(admins))
  }))
  vi.spyOn(window, 'confirm').mockReturnValue(true)
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
  login()
})

afterEach(async () => {
  await act(async () => { root.unmount() })
  container.remove(); clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  document.body.style.overflow = previousBodyOverflow
  document.documentElement.style.overflow = previousRootOverflow
  if (originalShowModal) Object.defineProperty(HTMLDialogElement.prototype, 'showModal', originalShowModal)
  else delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).showModal
  if (originalClose) Object.defineProperty(HTMLDialogElement.prototype, 'close', originalClose)
  else delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).close
  vi.unstubAllGlobals()
})

describe('super administrator account management', () => {
  it('does not offer role selection or changes in the unified administrator UI', async () => {
    await open('admins')
    await openCreate()
    expect(createDialog().querySelector('input[type="radio"],select')).toBeNull()
    expect(createDialog().textContent).toContain('普通管理员可管理全部文章、审核评论、管理分类和普通用户。')
    expect(container.querySelector('.account-role')).toBeNull()
    expect(container.querySelector('button[aria-label^="调整管理员角色"]')).toBeNull()
    expect(container.textContent).not.toContain('运营管理员')
    expect(container.textContent).not.toContain('内容编辑')
    expect(writes()).toHaveLength(0)
  })

  it.each([2, 3] as const)('protects legacy target role %i until explicit migration', async legacy => {
    admins[2]!.role = legacy as ManagedAdmin['role']
    await open('admins')
    const row = Array.from(container.querySelectorAll('tbody tr')).find(item => item.textContent?.includes('enabled_admin'))!
    expect(row.textContent).toContain('未知角色')
    expect(row.textContent).toContain('账号角色未知，请重新加载后再操作。')
    expect(row.querySelector('button')).toBeNull()
    expect(writes()).toHaveLength(0)
  })

  it('opens the list-first creation dialog from its named trigger and restores focus and scrolling on cancel', async () => {
    document.body.style.overflow = 'scroll'
    document.documentElement.style.overflow = 'auto'
    await open('admins')
    expect(createDialog().open).toBe(false)
    expect(container.querySelectorAll('tbody tr')).toHaveLength(4)
    const trigger = action('新建管理员')
    expect(trigger.getAttribute('aria-haspopup')).toBe('dialog')
    expect(trigger.getAttribute('aria-controls')).toBe(createDialog().id)
    expect(createDialog().getAttribute('aria-labelledby')).toBe('account-create-title')
    await click('新建管理员')
    expect(createDialog().open).toBe(true)
    expect(document.activeElement?.id).toBe('account-admin-name')
    expect(document.body.style.overflow).toBe('hidden')
    expect(document.documentElement.style.overflow).toBe('hidden')
    expect(container.querySelector('#account-create-access')?.textContent).toBe('仅超级管理员可创建')
    await change('#account-admin-name', 'draft_admin')
    await change('#account-create-password', 'draft123')
    await click('取消新建管理员')
    expect(createDialog().open).toBe(false)
    expect(document.activeElement).toBe(trigger)
    expect(document.body.style.overflow).toBe('scroll')
    expect(document.documentElement.style.overflow).toBe('auto')
    await click('新建管理员')
    expect(container.querySelector<HTMLInputElement>('#account-admin-name')?.value).toBe('draft_admin')
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('draft123')
    expect(writes()).toHaveLength(0)
  })

  it('closes through the close button, native cancel and a backdrop press while ignoring clicks inside', async () => {
    await open('admins')
    await openCreate()
    await click('关闭新建管理员')
    expect(createDialog().open).toBe(false)
    await openCreate()
    const cancel = new Event('cancel', { cancelable: true })
    await act(async () => { createDialog().dispatchEvent(cancel) })
    expect(cancel.defaultPrevented).toBe(true)
    expect(createDialog().open).toBe(false)
    await openCreate()
    const dialog = createDialog()
    vi.spyOn(dialog, 'getBoundingClientRect').mockReturnValue({ left: 20, right: 500, top: 20, bottom: 600 } as DOMRect)
    await act(async () => {
      dialog.querySelector('h2')!.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, clientX: 100, clientY: 60 }))
      dialog.dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: 10, clientY: 10 }))
      dialog.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, clientX: 100, clientY: 60 }))
      dialog.dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: 100, clientY: 60 }))
    })
    expect(dialog.open).toBe(true)
    await act(async () => {
      dialog.dispatchEvent(new MouseEvent('pointerdown', { bubbles: true, clientX: 10, clientY: 10 }))
      dialog.dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: 10, clientY: 10 }))
    })
    expect(dialog.open).toBe(false)
    expect(document.activeElement).toBe(action('新建管理员'))
    expect(writes()).toHaveLength(0)
  })

  it('ignores an old native close event after the creation dialog has reopened', async () => {
    await open('admins')
    await change('#account-admin-name', 'reopened_admin')
    await change('#account-create-password', 'reopened12')
    await click('取消新建管理员')
    await openCreate()
    await act(async () => { createDialog().dispatchEvent(new Event('close')) })
    expect(createDialog().open).toBe(true)
    expect(document.activeElement?.id).toBe('account-admin-name')
    expect(container.querySelector<HTMLInputElement>('#account-admin-name')?.value).toBe('reopened_admin')
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('reopened12')
    expect(writes()).toHaveLength(0)
  })

  it('keeps creation errors and credentials inside the dialog, blocks duplicate writes and dismissal while saving, then permits retry', async () => {
    await open('admins')
    await change('#account-admin-name', 'retry_admin')
    await change('#account-create-password', 'password12')
    let finish!: (response: Response) => void
    vi.mocked(fetch).mockImplementation((_url, options) => options?.method === 'POST'
      ? new Promise(resolve => { finish = resolve }) : Promise.resolve(reply(list(admins))))
    await act(async () => {
      const form = createDialog().querySelector('form')!
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
      form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    })
    expect(writes()).toHaveLength(1)
    expect(action('正在提交…').disabled).toBe(true)
    expect(action('关闭新建管理员').disabled).toBe(true)
    expect(action('取消新建管理员').disabled).toBe(true)
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.disabled).toBe(true)
    await act(async () => { createDialog().dispatchEvent(new Event('cancel', { cancelable: true })) })
    expect(createDialog().open).toBe(true)
    await act(async () => { finish(reply(null, 400, '管理员名称已存在。')) })
    expect(createDialog().open).toBe(true)
    expect(createDialog().querySelector('[role="alert"]')?.textContent).toBe('管理员名称已存在。')
    expect(container.querySelector('.account-operation-error')).toBeNull()
    expect(container.textContent).not.toContain('管理员已创建。')
    expect(container.querySelector<HTMLInputElement>('#account-admin-name')?.value).toBe('retry_admin')
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('password12')
    expect(calls().filter(([, options]) => options?.method === 'GET')).toHaveLength(2)
    vi.mocked(fetch).mockImplementation(async (_url, options) => options?.method === 'POST' ? reply() : reply(list(admins)))
    await submit('.account-create form')
    expect(writes()).toHaveLength(2)
    expect(createDialog().open).toBe(false)
    expect(container.textContent).toContain('管理员已创建。')
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('')
    expect(document.activeElement).toBe(container.querySelector('.account-management-panel h2'))
    expect(sessionStorage.getItem('yia.session.admin')).not.toContain('password12')
  })

  it('does not offer creation to a read-only administrator profile', async () => {
    serverProfile = { ...serverProfile, permissions: ['admins.read'] }
    await open('admins')
    expect(container.querySelectorAll('tbody tr')).toHaveLength(4)
    expect(container.querySelector('button[aria-haspopup="dialog"]')).toBeNull()
    expect(container.querySelector('.account-create-dialog')).toBeNull()
    expect(writes()).toHaveLength(0)
  })

  it('removes the open dialog, clears its password and discards a pending creation result when create permission is revoked', async () => {
    await open('admins')
    await change('#account-admin-name', 'pending_admin')
    await change('#account-create-password', 'pending123')
    let finish!: (response: Response) => void
    vi.mocked(fetch).mockImplementation((_url, options) => options?.method === 'POST'
      ? new Promise(resolve => { finish = resolve }) : Promise.resolve(reply(list(admins))))
    await submit('.account-create form')
    await act(async () => {
      refreshProfile('admin', { ...serverProfile, permissions: ['admins.read'] }, 'admin-token')
    })
    expect(container.querySelector('.account-create-dialog')).toBeNull()
    expect(container.querySelectorAll('tbody tr')).toHaveLength(4)
    expect(document.body.style.overflow).toBe(previousBodyOverflow)
    expect(document.documentElement.style.overflow).toBe(previousRootOverflow)
    await act(async () => { finish(reply()) })
    expect(container.textContent).not.toContain('管理员已创建。')
    expect(calls().filter(([, options]) => options?.method === 'GET')).toHaveLength(2)
    await act(async () => { refreshProfile('admin', serverProfile, 'admin-token') })
    await openCreate()
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('')
    expect(writes()).toHaveLength(1)
    expect(sessionStorage.getItem('yia.session.admin')).not.toContain('pending123')
  })

  it.each([true, false])('discards an old creation response after same-token permission revocation and restoration (success: %s)', async succeeded => {
    await open('admins')
    await change('#account-admin-name', 'stale_admin')
    await change('#account-create-password', 'stale123')
    let finish!: (response: Response) => void
    vi.mocked(fetch).mockImplementation((_url, options) => options?.method === 'POST'
      ? new Promise(resolve => { finish = resolve }) : Promise.resolve(reply(list(admins))))
    await submit('.account-create form')
    await act(async () => { refreshProfile('admin', { ...serverProfile, permissions: ['admins.read'] }, 'admin-token') })
    expect(container.querySelector('.account-create-dialog')).toBeNull()
    await act(async () => { refreshProfile('admin', serverProfile, 'admin-token') })
    expect(createDialog().open).toBe(false)
    await act(async () => { finish(succeeded ? reply() : reply(null, 400, '旧请求创建失败。')) })
    expect(createDialog().open).toBe(false)
    expect(container.textContent).not.toContain('管理员已创建。')
    expect(container.textContent).not.toContain('旧请求创建失败。')
    expect(createDialog().querySelector('[role="alert"]')).toBeNull()
    expect(calls().filter(([, options]) => options?.method === 'GET')).toHaveLength(2)
    await openCreate()
    expect(container.querySelector<HTMLInputElement>('#account-admin-name')?.value).toBe('stale_admin')
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('')
    expect(writes()).toHaveLength(1)
    vi.mocked(fetch).mockImplementation(async (_url, options) => options?.method === 'POST' ? reply() : reply(list(admins)))
    await change('#account-create-password', 'fresh123')
    await submit('.account-create form')
    expect(writes()).toHaveLength(2)
    expect(container.textContent).toContain('管理员已创建。')
    expect(createDialog().open).toBe(false)
  })

  it('uses the administrator header and explicit pagination defaults for both lists', async () => {
    await open()
    const [url, options] = calls()[1]!
    expect(String(calls()[0]![0])).toBe('/api/blog/v1/admin/getInfo')
    expect(String(url)).toBe('/api/blog/v1/admin/users?page=1&page_size=10')
    expect(options?.headers).toMatchObject({ 'Admin-Authorization': 'Bearer admin-token' })
    expect(options?.headers).not.toHaveProperty('Authorization')
    expect(container.textContent).toContain('enabled_user')
    expect(container.textContent).toContain('锁定')
    const result = await accountsApi.listAdmins()
    expect(String(calls().at(-1)![0])).toBe('/api/blog/v1/admin/list?page=1&page_size=10')
    expect(result).toMatchObject({ pageNum: 1, pageSize: 10, total: 4, pages: 1 })
  })

  it('sends user disable status 2 and unlocks a locked user with status 1', async () => {
    await open()
    await click('禁用用户：enabled_user')
    expect(lastWrite()).toMatchObject({ url: '/api/blog/v1/admin/users/status', body: { id: 11, status: 2 } })
    expect(window.confirm).toHaveBeenCalledWith('确认禁用用户「enabled_user」？该账号将无法登录。')
    expect(container.textContent).toContain('用户状态已更新。')
    await click('启用用户：locked_user')
    expect(lastWrite().body).toEqual({ id: 13, status: 1 })
    expect(window.confirm).toHaveBeenCalledTimes(1)
    expect(calls().filter(([, options]) => options?.method === 'GET')).toHaveLength(4)
  })

  it('sends administrator disable status 0 and protects self and every super administrator', async () => {
    await open('admins')
    const rows = Array.from(container.querySelectorAll('tbody tr'))
    expect(rows.find(row => row.textContent?.includes('current_super'))?.querySelector('button')).toBeNull()
    expect(rows.find(row => row.textContent?.includes('another_super'))?.querySelector('button')).toBeNull()
    expect(container.textContent).toContain('当前登录账号，请在个人资料中维护。')
    expect(container.textContent).toContain('超级管理员账号受保护。')
    await click('禁用管理员：enabled_admin')
    expect(lastWrite()).toMatchObject({ url: '/api/blog/v1/admin/updateStatus', body: { id: 21, status: 0 } })
    await click('启用管理员：disabled_admin')
    expect(lastWrite().body).toEqual({ id: 22, status: 1 })
    expect(lastWrite().headers).toMatchObject({ 'Admin-Authorization': 'Bearer admin-token' })
    expect(lastWrite().headers).not.toHaveProperty('Authorization')
  })

  it('does not submit destructive actions when confirmation is cancelled', async () => {
    vi.mocked(window.confirm).mockReturnValue(false)
    await open('admins')
    await click('禁用管理员：enabled_admin')
    await click('重置管理员密码：enabled_admin')
    await change('#account-reset-password', 'password12')
    await submit('.account-reset form')
    expect(writes()).toHaveLength(0)
    expect(container.textContent).not.toContain('管理员密码已重置。')
    expect(container.querySelector<HTMLInputElement>('#account-reset-password')?.value).toBe('password12')
  })

  it('shows a server failure without fake success, preserves rows and offers explicit reload', async () => {
    await open()
    vi.mocked(fetch).mockImplementation(async (_url, options) => options?.method === 'POST' ? reply(null, 400, '目标账号状态已变化，请刷新。') : reply(list(users)))
    await click('禁用用户：enabled_user')
    expect(container.textContent).toContain('目标账号状态已变化，请刷新。')
    expect(container.textContent).toContain('enabled_user')
    expect(container.textContent).not.toContain('用户状态已更新。')
    expect(writes()).toHaveLength(1)
    await click('重新加载')
    expect(writes()).toHaveLength(1)
    expect(container.querySelectorAll('tbody tr')).toHaveLength(3)
  })

  it('keeps the last loaded records when refreshing fails and succeeds on explicit retry', async () => {
    await open()
    vi.mocked(fetch).mockResolvedValueOnce(reply(null, 500))
    await click('刷新列表')
    expect(container.textContent).toContain('列表刷新失败，以下为上次加载的记录。')
    expect(container.textContent).toContain('enabled_user')
    expect(container.querySelectorAll('tbody tr')).toHaveLength(3)
    await click('重新加载')
    expect(container.textContent).not.toContain('列表刷新失败，以下为上次加载的记录。')
    expect(container.querySelectorAll('tbody tr')).toHaveLength(3)
  })

  it('guards duplicate writes in the same event batch and disables operations while busy', async () => {
    await open()
    let resolve!: (response: Response) => void
    vi.mocked(fetch).mockImplementation((url, options) => options?.method === 'POST' ? new Promise(done => { resolve = done }) : Promise.resolve(reply(String(url).includes('/users') ? list(users) : list(admins))))
    await act(async () => { action('禁用用户：enabled_user').click(); action('禁用用户：enabled_user').click() })
    expect(writes()).toHaveLength(1)
    expect(action('禁用用户：enabled_user').disabled).toBe(true)
    expect(action('刷新列表').disabled).toBe(true)
    expect(container.textContent).not.toContain('用户状态已更新。')
    await act(async () => { resolve(reply()) })
    expect(writes()).toHaveLength(1)
    expect(action('禁用用户：enabled_user').disabled).toBe(false)
    expect(container.textContent).toContain('用户状态已更新。')
  })

  it('pages with the API page and page_size query names', async () => {
    vi.mocked(fetch).mockImplementation(async url => {
      if (String(url).endsWith('/admin/getInfo')) return reply(serverProfile)
      const page = new URL(String(url), 'http://localhost').searchParams.get('page')
      return reply(list(page === '2' ? [users[1]!] : users, 11, Number(page)))
    })
    await open()
    await click('下一页')
    expect(String(calls().at(-1)![0])).toBe('/api/blog/v1/admin/users?page=2&page_size=10')
    expect(container.querySelectorAll('tbody tr')).toHaveLength(1)
    expect(action('下一页').disabled).toBe(true)
    await click('上一页')
    expect(String(calls().at(-1)![0])).toBe('/api/blog/v1/admin/users?page=1&page_size=10')
  })

  it('validates and creates only a unified ordinary administrator, clearing credentials after success', async () => {
    await open('admins')
    await change('#account-admin-name', 'new_admin')
    await change('#account-create-password', 'letters')
    await submit('.account-create form')
    expect(writes()).toHaveLength(0)
    expect(container.textContent).toContain('密码需要为 6–20 位，同时包含字母和数字。')
    await change('#account-create-password', 'password12')
    await submit('.account-create form')
    expect(lastWrite()).toMatchObject({ url: '/api/blog/v1/admin/create', body: { admin_name: 'new_admin', password: 'password12', role: 1 } })
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('')
    expect(container.querySelector<HTMLInputElement>('#account-admin-name')?.value).toBe('')
    expect(container.textContent).toContain('管理员已创建。')
    expect(createDialog().open).toBe(false)
    expect(window.confirm).not.toHaveBeenCalled()
    expect(sessionStorage.getItem('yia.session.admin')).not.toContain('password12')
    expect(localStorage.getItem('password12')).toBeNull()
  })

  it('preserves reset password on failure, confirms, and sends only id and new_password on success', async () => {
    await open('admins')
    await click('重置管理员密码：enabled_admin')
    expect(document.activeElement?.id).toBe('account-reset-password')
    await change('#account-reset-password', '123456')
    await submit('.account-reset form')
    expect(writes()).toHaveLength(0)
    await change('#account-reset-password', 'newpass12')
    vi.mocked(fetch).mockResolvedValueOnce(reply(null, 400, '密码重置失败，请重试。'))
    await submit('.account-reset form')
    expect(container.querySelector<HTMLInputElement>('#account-reset-password')?.value).toBe('newpass12')
    expect(container.textContent).toContain('密码重置失败，请重试。')
    expect(container.textContent).not.toContain('管理员密码已重置。')
    await submit('.account-reset form')
    expect(lastWrite()).toMatchObject({ url: '/api/blog/v1/admin/resetPWD', body: { id: 21, new_password: 'newpass12' } })
    expect(window.confirm).toHaveBeenCalledWith('确认重置管理员「enabled_admin」的密码？该账号需要重新登录。')
    expect(container.querySelector('#account-reset-password')).toBeNull()
    expect(container.textContent).toContain('管理员密码已重置。')
  })

  it('does not load accounts or expose mutations to an ordinary administrator', async () => {
    login(1)
    await open('admins')
    expect(container.textContent).toContain('管理员管理仅向系统所有者开放')
    expect(container.querySelector('form')).toBeNull()
    expect(container.querySelector('table')).toBeNull()
    expect(calls()).toHaveLength(1)
    expect(String(calls()[0]![0])).toBe('/api/blog/v1/admin/getInfo')
  })

  it('lets ordinary administrators manage users with the administrator identity', async () => {
    login(1)
    await open('users')
    expect(container.querySelectorAll('tbody tr')).toHaveLength(3)
    expect(container.querySelector('a[href="/admin/users"]')).not.toBeNull()
    expect(container.querySelector('a[href="/admin/admins"]')).toBeNull()
    await click('禁用用户：enabled_user')
    expect(lastWrite()).toMatchObject({ url: '/api/blog/v1/admin/users/status', body: { id: 11, status: 2 } })
    expect(lastWrite().headers).toMatchObject({ 'Admin-Authorization': 'Bearer admin-token' })
  })

  it.each([2, 3] as const)('does not fetch user accounts for role %i', async role => {
    login(role)
    await open('users')
    expect(calls()).toHaveLength(1)
    expect(container.querySelector('table')).toBeNull()
    expect(container.querySelector('a.button')?.getAttribute('href')).toBe('/admin/profile')
  })

  it('denies a role-zero profile without permissions rather than granting owner access', async () => {
    serverProfile = { ...serverProfile, permissions: undefined, is_owner: false }
    await open('admins')
    expect(calls()).toHaveLength(1)
    expect(container.querySelector('form')).toBeNull()
    expect(container.querySelector('table')).toBeNull()
  })

  it.each([false, true])('keeps an unknown target role readable and protected in mobile mode %s', async mobile => {
    if (mobile) mobileViewport(390)
    admins[2]!.role = 99 as ManagedAdmin['role']
    await open('admins')
    const record = Array.from(container.querySelectorAll('tbody tr,.account-card')).find(row => row.textContent?.includes('enabled_admin'))!
    expect(record.textContent).toContain('未知角色')
    expect(record.textContent).toContain('账号角色未知，请重新加载后再操作。')
    expect(record.querySelector('button')).toBeNull()
    expect(writes()).toHaveLength(0)
  })

  it('offers view-only user records when status permission is absent', async () => {
    serverProfile = { ...serverProfile, permissions: ['users.read'] }
    await open('users')
    expect(container.querySelectorAll('tbody tr')).toHaveLength(3)
    expect(container.querySelector('tbody button')).toBeNull()
    expect(container.textContent).toContain('当前权限仅可查看账号。')
  })

  it('discards a pending result and closes forms when permission is revoked on the same token', async () => {
    await open('admins')
    await change('#account-create-password', 'secret12')
    let finish!: (response: Response) => void
    vi.mocked(fetch).mockImplementation((_url, options) => options?.method === 'POST' ? new Promise(resolve => { finish = resolve }) : Promise.resolve(reply(list(admins))))
    await click('禁用管理员：enabled_admin')
    await act(async () => {
      refreshProfile('admin', { ...serverProfile, role: 1, permissions: ownerPermissions.slice(0, 6), article_scope: 'all', is_owner: false }, 'admin-token')
      finish(reply())
    })
    expect(container.querySelector('form')).toBeNull()
    expect(container.querySelector('table')).toBeNull()
    expect(container.textContent).not.toContain('管理员状态已更新。')
    expect(writes()).toHaveLength(1)
    expect(calls().filter(([, options]) => options?.method === 'GET')).toHaveLength(2)
  })

  it('does not load accounts or expose mutations to a disabled super administrator', async () => {
    saveSession('admin', { token: 'disabled-super-token', expire: '', data: { id: 8, admin_name: 'disabled_super', avatar: '', role: 0, status: 0 } })
    serverProfile.status = 0
    await open('admins')
    expect(container.textContent).toContain('管理员管理仅向系统所有者开放')
    expect(container.querySelector('form')).toBeNull()
    expect(container.querySelector('table')).toBeNull()
    expect(calls()).toHaveLength(1)
  })

  it('unmounts credential forms when the administrator identity changes', async () => {
    await open('admins')
    await change('#account-create-password', 'secret12')
    await click('取消新建管理员')
    await click('重置管理员密码：enabled_admin')
    await change('#account-reset-password', 'reset12')
    await act(async () => { login(0, 'another-admin-token') })
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('')
    expect(container.querySelector('#account-reset-password')).toBeNull()
    expect(writes()).toHaveLength(0)
  })

  it('registers every account phrase in all four locales and keeps entered credentials during switching', async () => {
    for (const translations of Object.values(accountManagementMessages)) {
      expect(translations.en).not.toBe(''); expect(translations.ja).not.toBe(''); expect(translations.vi).not.toBe('')
    }
    await open('admins')
    await change('#account-admin-name', 'new_admin')
    await change('#account-create-password', 'secret12')
    await act(async () => { setLocale('en') })
    expect(container.textContent).toContain('Administrator management')
    expect(container.textContent).toContain('New administrator')
    expect(createDialog().querySelector('#account-create-access')?.textContent).toBe('Only super administrators can create accounts')
    expect(createDialog().textContent).toContain('Regular administrators manage all articles, review comments, manage categories and regular users.')
    expect(createDialog().querySelector('button[aria-label="Close new administrator"]')).not.toBeNull()
    expect(createDialog().querySelector('button[aria-label="Cancel new administrator"]')).not.toBeNull()
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('secret12')
    expect(container.querySelector<HTMLInputElement>('#account-admin-name')?.value).toBe('new_admin')
    expect(writes()).toHaveLength(0)
  })

  it.each([320, 390])('shows user identity, state and actions together in cards at %ipx', async width => {
    mobileViewport(width)
    await open()
    expect(container.querySelector('table')).toBeNull()
    expect(container.querySelector('.account-table-wrap')).toBeNull()
    const cards = Array.from(container.querySelectorAll('.account-card'))
    expect(cards).toHaveLength(3)
    expect(container.querySelector('[role="list"]')?.getAttribute('aria-label')).toBe('用户账号列表')
    const enabled = cards.find(card => card.textContent?.includes('enabled_user'))!
    expect(enabled.querySelector('.account-row-identity')?.textContent).toContain('ID 11')
    expect(enabled.querySelector('.status-pill')?.textContent).toBe('启用')
    expect(enabled.querySelector('dl')?.textContent).toContain('创建时间')
    expect(enabled.querySelector('dl')?.textContent).toContain('最后登录')
    expect(enabled.querySelector('.account-card-actions button')?.getAttribute('aria-label')).toBe('禁用用户：enabled_user')
    expect(container.querySelectorAll('button[aria-label="禁用用户：enabled_user"]')).toHaveLength(1)
    await click('禁用用户：enabled_user')
    expect(lastWrite()).toMatchObject({ url: '/api/blog/v1/admin/users/status', body: { id: 11, status: 2 } })
    expect(container.querySelectorAll('.account-card')).toHaveLength(3)
    await click('启用用户：locked_user')
    expect(lastWrite().body).toEqual({ id: 13, status: 1 })
    expect(writes()).toHaveLength(2)
  })

  it('keeps protected administrator cards and credential drafts through phone and desktop rotation', async () => {
    const viewport = mobileViewport(320)
    await open('admins')
    const card = (name: string) => Array.from(container.querySelectorAll('.account-card')).find(element => element.textContent?.includes(name))!
    expect(card('current_super').querySelector('button')).toBeNull()
    expect(card('another_super').querySelector('button')).toBeNull()
    expect(card('current_super').querySelector('.account-card-actions')?.textContent).toBe('当前登录账号，请在个人资料中维护。')
    expect(card('another_super').querySelector('.account-card-actions')?.textContent).toBe('超级管理员账号受保护。')
    expect(card('enabled_admin').querySelector('.account-card-role')?.textContent).toContain('普通管理员')
    expect(card('enabled_admin').querySelectorAll('button')).toHaveLength(2)
    await change('#account-admin-name', 'new_admin')
    await change('#account-create-password', 'secret12')
    await click('取消新建管理员')
    await click('重置管理员密码：enabled_admin')
    await change('#account-reset-password', 'reset12')
    await act(async () => { viewport.resize(761) })
    expect(container.querySelector('.account-card')).toBeNull()
    expect(container.querySelectorAll('tbody tr')).toHaveLength(4)
    expect(container.querySelectorAll('button[aria-label="重置管理员密码：enabled_admin"]')).toHaveLength(1)
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('secret12')
    expect(container.querySelector<HTMLInputElement>('#account-reset-password')?.value).toBe('reset12')
    await act(async () => { viewport.resize(390) })
    expect(container.querySelector('table')).toBeNull()
    expect(container.querySelectorAll('.account-card')).toHaveLength(4)
    expect(container.querySelector<HTMLInputElement>('#account-admin-name')?.value).toBe('new_admin')
    expect(container.querySelector<HTMLInputElement>('#account-create-password')?.value).toBe('secret12')
    expect(container.querySelector<HTMLInputElement>('#account-reset-password')?.value).toBe('reset12')
    expect(calls()).toHaveLength(2)
    expect(writes()).toHaveLength(0)
  })

})
