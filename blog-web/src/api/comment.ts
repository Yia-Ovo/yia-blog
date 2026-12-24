import { request } from './http'
import type { Comment, CommentReview, ManagedComment, Page, Query } from './types'

export const commentApi = {
  list: (articleID: number, page: number, size: number, signal?: AbortSignal) => request<{ list: Comment[]; total: number }>('/comment/listComment', { query: { articleID, page, size, orderBy: 'create_at', orderDir: 'desc' }, signal }),
  create: (article_id: number, content: string, parent_id = 0) => request<null>('/comment/createComment', { identity: 'user', method: 'POST', body: { article_id, content, parent_id } }),
  like: (id: number, cancel = false) => request<null>(`/comment/${cancel ? 'unlikeComment' : 'likeComment'}`, { identity: 'user', method: 'POST', body: { id } }),
  managedList: (query: Query, signal?: AbortSignal) => request<Page<ManagedComment>>('/comment/listAdminComments', { identity: 'admin', query, signal }),
  review: (body: CommentReview) => request<null>('/comment/reviewComment', { identity: 'admin', method: 'POST', body }),
}
