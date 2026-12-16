import type { Profile } from '../api/types'

export type AdminPermission = 'article.read' | 'article.write' | 'comment.review' | 'category.manage' | 'users.read' | 'users.status' | 'admins.read' | 'admins.create' | 'admins.status' | 'admins.password' | 'admins.roles' | 'audit.read'
const permissions: readonly AdminPermission[] = ['article.read', 'article.write', 'comment.review', 'category.manage', 'users.read', 'users.status', 'admins.read', 'admins.create', 'admins.status', 'admins.password', 'admins.roles', 'audit.read']

// 权限来自服务端资料；旧缓存缺字段时不推测权限，实际请求仍由后端授权。
export function hasAdminPermission(profile: Profile | null | undefined, permission: AdminPermission) {
  return permissions.includes(permission) && profile?.status === 1 && [0, 1].includes(profile.role ?? -1) && Array.isArray(profile.permissions) && profile.permissions.includes(permission)
}

export function adminWorkspace(profile?: Profile) {
  if (hasAdminPermission(profile, 'article.read')) return '/admin/articles'
  if (hasAdminPermission(profile, 'comment.review')) return '/admin/comments'
  if (hasAdminPermission(profile, 'users.read')) return '/admin/users'
  if (hasAdminPermission(profile, 'category.manage')) return '/admin/categories'
  if (hasAdminPermission(profile, 'admins.read')) return '/admin/admins'
  return '/admin/profile'
}
