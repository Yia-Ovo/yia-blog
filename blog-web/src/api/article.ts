import { request } from './http'
import type { ArticleDetail, ArticleImage, ArticleInput, Identity, ManagedArticle, Page, PublicArticle, Query } from './types'

export const articleApi = {
  uploadImage: (identity: Identity, file: File, signal?: AbortSignal) => {
    const body = new FormData()
    body.append('file', file)
    return request<ArticleImage>(`/article/${identity === 'admin' ? 'adminUploadImage' : 'uploadImage'}`, { identity, method: 'POST', body, signal, preferServerMessage: true })
  },
  list: (query: Query, signal?: AbortSignal) => request<Page<PublicArticle>>('/article/listArticle', { query, signal }),
  detail: (id: number, signal?: AbortSignal) => request<ArticleDetail>('/article/getArticleById', { query: { id }, signal }),
  managedList: (identity: Identity, query: Query, signal?: AbortSignal) => request<Page<ManagedArticle>>(`/article/${identity === 'user' ? 'listMyArticles' : 'listAdminArticles'}`, { identity, query, signal }),
  managedDetail: (identity: Identity, id: number, signal?: AbortSignal) => request<ManagedArticle>(`/article/${identity === 'user' ? 'getMyArticle' : 'getAdminArticle'}`, { identity, query: { id }, signal }),
  save: (identity: Identity, input: ArticleInput, id?: number) => request<null>(`/article/${identity === 'admin' ? 'admin' : ''}${id ? (identity === 'admin' ? 'UpdateArticle' : 'updateArticle') : (identity === 'admin' ? 'CreateArticle' : 'createArticle')}`, { identity, method: 'POST', body: id ? { id, ...input } : input }),
  remove: (identity: Identity, id: number) => request<null>(`/article/${identity === 'admin' ? 'adminDeleteArticle' : 'deleteArticle'}`, { identity, method: 'POST', body: { id } }),
}
