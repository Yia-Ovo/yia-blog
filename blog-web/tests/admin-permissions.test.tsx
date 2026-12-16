import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Profile } from '../src/api/types'
import type { AdminPermission } from '../src/lib/adminPermissions'
import { adminWorkspace, hasAdminPermission } from '../src/lib/adminPermissions'
import { clearSession, refreshProfile, saveSession } from '../src/stores/session'
import WorkspaceNav from '../src/components/WorkspaceNav'
import RequireSession from '../src/components/RequireSession'
import ArticlesView from '../src/views/ArticlesView'
import { emptyArticle } from '../src/lib/article'

const all: AdminPermission[] = ['article.read', 'article.write', 'comment.review', 'category.manage', 'users.read', 'users.status', 'admins.read', 'admins.create', 'admins.status', 'admins.password', 'admins.roles', 'audit.read']
const profile = (role: number): Profile => ({ id: 8, admin_name: 'sample', avatar: '', status: 1, role, permissions: role === 1 ? all.slice(0, 6) : all, article_scope: 'all', is_owner: role === 0 } as unknown as Profile)
const reply = (data: unknown) => new Response(JSON.stringify({ code: 200, data }))
let container: HTMLDivElement, root: Root

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('fetch', vi.fn())
  clearSession('admin'); clearSession('user')
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => {
  await act(async () => root.unmount())
  container.remove(); clearSession('admin'); clearSession('user'); vi.unstubAllGlobals()
})

describe('administrator permissions', () => {
  it('accepts valid roles and returned permissions while rejecting legacy and unknown roles', () => {
    expect(hasAdminPermission(profile(0), 'admins.roles')).toBe(true)
    expect(hasAdminPermission(profile(1), 'users.status')).toBe(true)
    expect(hasAdminPermission(profile(1), 'admins.read')).toBe(false)
    for (const role of [2, 3, 99]) for (const permission of all) expect(hasAdminPermission(profile(role), permission)).toBe(false)
    expect(hasAdminPermission({ ...profile(0), permissions: undefined }, 'admins.read')).toBe(false)
    expect(hasAdminPermission({ ...profile(0), status: 0 }, 'admins.read')).toBe(false)
    expect(hasAdminPermission({ ...profile(0), permissions: ['future.manage'] }, 'future.manage' as AdminPermission)).toBe(false)
  })

  it.each([0, 1])('selects the article workspace for valid role %i', role => {
    expect(adminWorkspace(profile(role))).toBe('/admin/articles')
    expect(adminWorkspace({ ...profile(role), permissions: [] })).toBe('/admin/profile')
  })

  it.each([
    [0, ['/admin/articles', '/admin/comments', '/admin/categories', '/admin/users', '/admin/admins']],
    [1, ['/admin/articles', '/admin/comments', '/admin/categories', '/admin/users']],
    [2, []], [3, []],
  ] as const)('shows only current role navigation for role %i', async (role, paths) => {
    saveSession('admin', { token: 'sample-admin', expire: '', data: profile(role) })
    await act(async () => root.render(<MemoryRouter><WorkspaceNav identity="admin" /></MemoryRouter>))
    expect(Array.from(container.querySelectorAll('.workspace-tabs a')).map(link => link.getAttribute('href'))).toEqual(paths)
    await act(async () => refreshProfile('admin', { ...profile(role), permissions: [] }, 'sample-admin'))
    expect(container.querySelectorAll('.workspace-tabs a')).toHaveLength(0)
  })

  it('blocks private navigation when the server returns an obsolete role', async () => {
    saveSession('admin', { token: 'sample-admin', expire: '', data: profile(0) })
    vi.mocked(fetch).mockResolvedValue(reply(profile(3)))
    await act(async () => root.render(<MemoryRouter><RequireSession identity="admin" permission="admins.read"><p>private account data</p></RequireSession></MemoryRouter>))
    expect(container.textContent).toContain('当前账号没有此操作权限')
    expect(container.textContent).not.toContain('private account data')
    expect(container.querySelector('a')?.getAttribute('href')).toBe('/admin/profile')
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it.each([2, 3])('rejects obsolete role %i on an administrator page without a permission point', async role => {
    saveSession('admin', { token: 'sample-admin', expire: '', data: profile(0) })
    vi.mocked(fetch).mockResolvedValue(reply(profile(role)))
    await act(async () => root.render(<MemoryRouter><RequireSession identity="admin"><p>private administrator page</p></RequireSession></MemoryRouter>))
    expect(container.textContent).toContain('当前账号没有此操作权限')
    expect(container.textContent).not.toContain('private administrator page')
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it.each([[2, 1], [3, 1], [0, 0]] as const)('hides an opened unscoped page when same-token role/status becomes %i/%i', async (role, status) => {
    saveSession('admin', { token: 'sample-admin', expire: '', data: profile(0) })
    vi.mocked(fetch).mockResolvedValue(reply(profile(0)))
    await act(async () => root.render(<MemoryRouter><RequireSession identity="admin"><p>private administrator page</p></RequireSession></MemoryRouter>))
    expect(container.textContent).toContain('private administrator page')
    await act(async () => refreshProfile('admin', { ...profile(role), status }, 'sample-admin'))
    expect(container.textContent).toContain('当前账号没有此操作权限')
    expect(container.textContent).not.toContain('private administrator page')
    expect(fetch).toHaveBeenCalledTimes(1)
    await act(async () => refreshProfile('admin', { ...profile(0), permissions: undefined }, 'sample-admin'))
    expect(container.textContent).toContain('private administrator page')
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('hides account governance when an owner becomes an ordinary administrator', async () => {
    saveSession('admin', { token: 'sample-admin', expire: '', data: profile(0) })
    vi.mocked(fetch).mockResolvedValue(reply(profile(0)))
    await act(async () => root.render(<MemoryRouter><RequireSession identity="admin" permission="admins.read"><p>private account data</p></RequireSession></MemoryRouter>))
    expect(container.textContent).toContain('private account data')
    await act(async () => refreshProfile('admin', profile(1), 'sample-admin'))
    expect(container.textContent).not.toContain('private account data')
    expect(container.querySelector('a')?.getAttribute('href')).toBe('/admin/articles')
  })

  it('lets ordinary administrators edit all administrator and user articles', async () => {
    saveSession('admin', { token: 'sample-admin', expire: '', data: profile(1) })
    const article = { ...emptyArticle(), create_at: '', update_at: '', status: 1, content: '', user_id: 0 }
    vi.mocked(fetch).mockResolvedValue(reply({ pageNum: 1, pageSize: 10, pages: 1, total: 3, list: [
      { ...article, id: 1, admin_id: 8, title: 'own article' },
      { ...article, id: 2, admin_id: 9, title: 'other administrator' },
      { ...article, id: 3, admin_id: 0, user_id: 8, title: 'user article' },
    ] }))
    await act(async () => root.render(<MemoryRouter><ArticlesView identity="admin" /></MemoryRouter>))
    expect(container.querySelector('.panel-heading h2')?.textContent).toContain('所有文章')
    expect(container.textContent).not.toContain('仅显示由当前管理员创建的文章。')
    const rows = Array.from(container.querySelectorAll('tbody tr'))
    expect(rows).toHaveLength(3)
    rows.forEach((row, index) => {
      expect(row.querySelector('a[href="/admin/articles/' + (index + 1) + '/edit"]')).not.toBeNull()
      expect(row.querySelector('button')).not.toBeNull()
    })
    expect(String(vi.mocked(fetch).mock.calls[0]?.[0])).toContain('/article/listAdminArticles')
  })

  it.each([2, 3])('does not read private articles for obsolete role %i even with cached permissions', async role => {
    saveSession('admin', { token: 'sample-admin', expire: '', data: profile(role) })
    await act(async () => root.render(<MemoryRouter><ArticlesView identity="admin" /></MemoryRouter>))
    expect(container.textContent).toContain('当前账号没有此操作权限')
    expect(container.querySelector('table')).toBeNull()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('rejects an old all-article response after read permission is revoked and restored', async () => {
    saveSession('admin', { token: 'sample-admin', expire: '', data: profile(1) })
    let finish!: (value: Response) => void
    const page = (title: string) => ({ total: 1, pages: 1, pageNum: 1, pageSize: 10, list: [{ ...emptyArticle(), id: 1, title, admin_id: 7, user_id: 0, create_at: '', update_at: '' }] })
    vi.mocked(fetch).mockReturnValueOnce(new Promise(resolve => { finish = resolve })).mockResolvedValue(reply(page('current restored result')))
    await act(async () => root.render(<MemoryRouter><ArticlesView identity="admin" /></MemoryRouter>))
    await act(async () => refreshProfile('admin', { ...profile(1), permissions: [] }, 'sample-admin'))
    expect(container.textContent).toContain('当前账号没有此操作权限')
    expect(fetch).toHaveBeenCalledTimes(1)
    await act(async () => refreshProfile('admin', profile(1), 'sample-admin'))
    expect(container.textContent).toContain('current restored result')
    await act(async () => finish(reply(page('old all-scope private result'))))
    expect(container.textContent).not.toContain('old all-scope private result')
    expect(container.textContent).toContain('current restored result')
    expect(fetch).toHaveBeenCalledTimes(2)
  })
})
