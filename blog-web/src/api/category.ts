import { request } from './http'
import type { Category, Page, Query } from './types'

export const categoryApi = {
  list: (query: Query, signal?: AbortSignal) => request<Page<Category>>('/category/listCategory', { query, signal }),
  async all(signal?: AbortSignal): Promise<Category[]> {
    const result: Category[] = []
    let pageNum = 1
    let pages = 1
    do {
      const page = await categoryApi.list({ pageNum, pageSize: 100, status: 1 }, signal)
      result.push(...page.list)
      pages = page.pages
      pageNum++
    } while (pageNum <= pages)
    return result
  },
  save: (category: Pick<Category, 'name' | 'sort' | 'status'>, id?: number) => request<null>(`/category/${id ? 'updateCategory' : 'createCategory'}`, { identity: 'admin', method: 'POST', body: id ? { id, ...category } : category }),
  remove: (id: number) => request<null>('/category/deleteCategory', { identity: 'admin', method: 'POST', body: { id } }),
}
