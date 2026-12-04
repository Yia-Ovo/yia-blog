import { request } from './http'

export interface QuoteItem {
  id: string
  text: string
  author?: string
  source?: string
  source_url?: string
  category?: string
  lang: string
}

export interface QuoteResult {
  status: 'ready' | 'unavailable'
  stale: boolean
  quote: QuoteItem | null
  reason?: 'disabled' | 'quote_unavailable' | 'busy'
}

export const quoteApi = {
  daily: (date: string, signal?: AbortSignal) => request<QuoteResult>('/quote/daily', { query: { date }, signal }),
  random: (exclude?: string, signal?: AbortSignal) => request<QuoteResult>('/quote/random', { query: { exclude: exclude || undefined }, signal }),
}
