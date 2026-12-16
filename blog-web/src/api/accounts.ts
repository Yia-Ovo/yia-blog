import { request } from './http'
import type { Page } from './types'

export interface ManagedUser {
  id: number
  nick_name: string
  avatar: string
  status: 1 | 2 | 3
  create_at: string
  last_login_at?: string | null
}

export interface ManagedAdmin {
  id: number
  admin_name: string
  avatar: string
  role: 0 | 1
  permissions?: string[]
  article_scope?: 'all' | 'none'
  is_owner?: boolean
  status: 0 | 1
  create_at: string
  last_login_at?: string | null
}

export type AssignableAdminRole = 1

interface AccountList<T> { list: T[] | null; total: number; page: number; page_size: number }
interface ListOptions { page?: number; pageSize?: number }

const positive = (value: number | undefined, fallback: number) => Number.isSafeInteger(value) && value! > 0 ? value! : fallback

async function list<T>(path: string, options: ListOptions, signal?: AbortSignal): Promise<Page<T>> {
  const page = positive(options.page, 1)
  const pageSize = Math.min(positive(options.pageSize, 10), 100)
  const data = await request<AccountList<T>>(path, { identity: 'admin', query: { page, page_size: pageSize }, signal, preferServerMessage: true })
  const total = Number.isSafeInteger(data.total) && data.total >= 0 ? data.total : 0
  const size = positive(data.page_size, pageSize)
  return { list: data.list || [], total, pageNum: positive(data.page, page), pageSize: size, pages: Math.max(1, Math.ceil(total / size)) }
}

// 两套账号状态值不同；写请求仅提交对应接口允许的字段。
export const accountsApi = {
  listUsers: (options: ListOptions = {}, signal?: AbortSignal) => list<ManagedUser>('/admin/users', options, signal),
  listAdmins: (options: ListOptions = {}, signal?: AbortSignal) => list<ManagedAdmin>('/admin/list', options, signal),
  setUserStatus: (id: number, status: 1 | 2) => request<null>('/admin/users/status', { identity: 'admin', method: 'POST', body: { id, status }, preferServerMessage: true }),
  setAdminStatus: (id: number, status: 0 | 1) => request<null>('/admin/updateStatus', { identity: 'admin', method: 'POST', body: { id, status }, preferServerMessage: true }),
  resetAdminPassword: (id: number, new_password: string) => request<null>('/admin/resetPWD', { identity: 'admin', method: 'POST', body: { id, new_password }, preferServerMessage: true }),
  createAdmin: (admin_name: string, password: string, role: AssignableAdminRole) => request<null>('/admin/create', { identity: 'admin', method: 'POST', body: { admin_name, password, role }, preferServerMessage: true }),
  setAdminRole: (id: number, role: AssignableAdminRole) => request<null>('/admin/updateAdminRole', { identity: 'admin', method: 'POST', body: { id, role }, preferServerMessage: true }),
}
