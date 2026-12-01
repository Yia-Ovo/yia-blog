import { request } from './http'

export type NewsFamily = '' | 'claude' | 'openai' | 'google' | 'open-source' | 'bytedance' | 'black-forest'
export type NewsCategory = '' | 'text' | 'image' | 'video' | 'audio' | 'tool' | 'tutorial' | 'project' | 'new-project'
export type NewsViewMode = 'all' | 'focus' | 'projects'
export type NewsTopic = '' | 'go' | 'ai' | 'engineering'
export interface NewsItem {
  family?: NewsFamily
  kind?: 'model' | 'tool' | 'tutorial' | 'project'
  categories?: NewsCategory[]
  project?: { stars: number; language: string }
  id: string
  source_id: string
  topic: 'go' | 'ai' | 'engineering'
  title: string
  summary: string
  url: string
  published_at: string
}
export interface NewsSource {
  format?: 'article' | 'video' | 'repository'
  id: string
  name: string
  topic: 'go' | 'ai' | 'engineering'
  url: string
  last_success: string | null
  stale: boolean
}
export interface NewsResult {
  list: NewsItem[]
  sources: NewsSource[]
  total: number
  page: number
  pages: number
  checked_at: string | null
  refreshing: boolean
}
export const newsApi = {
  list: (topic: NewsTopic, page: number, signal?: AbortSignal, view: NewsViewMode = 'all', family: NewsFamily = '', category: NewsCategory = '') => request<NewsResult>('/news/list', { query: { topic: topic || undefined, page, view, family: family || undefined, category: category || undefined }, signal }),
}

const sourcePaths: Record<string, [string, string]> = {
  'go-blog': ['go.dev', '/blog/'],
  openai: ['openai.com', '/index/'],
  'openai-python': ['github.com', '/openai/openai-python/releases/tag/'],
  'openai-node': ['github.com', '/openai/openai-node/releases/tag/'],
  'github-engineering': ['github.blog', '/engineering/'],
  kubernetes: ['kubernetes.io', '/blog/'],
  cloudflare: ['blog.cloudflare.com', '/'],
  'youtube-openai': ['www.youtube.com', '/watch'],
  antigravity: ['antigravity.google', '/blog/'],
  deepmind: ['deepmind.google', '/blog/'],
  anthropic: ['www.anthropic.com', '/'],
  huggingface: ['huggingface.co', '/blog/'],
  'youtube-google-dev': ['www.youtube.com', '/watch'],
  'bytedance-seed': ['seed.bytedance.com', '/en/blog/'],
  'black-forest-labs': ['bfl.ai', '/blog/'],
  'github-ai-projects': ['github.com', '/'],
  'github-go-projects': ['github.com', '/'],
  'github-new-projects': ['github.com', '/'],
}
/** 即使接口返回异常数据，资讯链接也只能打开约定来源的 HTTPS 原文。 */
export function newsArticleLink(item: NewsItem): string | undefined {
  const expected = Object.hasOwn(sourcePaths, item.source_id) ? sourcePaths[item.source_id] : undefined
  if (!expected) return
  try {
    const url = new URL(item.url)
    if (['github-ai-projects', 'github-go-projects', 'github-new-projects'].includes(item.source_id) && !/^\/[A-Za-z0-9_.-]{1,100}\/[A-Za-z0-9_.-]{1,100}$/.test(url.pathname)) return
    if (item.source_id === 'youtube-openai' || item.source_id === 'youtube-google-dev') {
      const ids = url.searchParams.getAll('v')
      if (url.protocol !== 'https:' || url.username || url.password || url.port || url.hostname !== 'www.youtube.com' || url.pathname !== '/watch' || ids.length !== 1 || !/^[A-Za-z0-9_-]{11}$/.test(ids[0]!)) return
      return `https://www.youtube.com/watch?v=${ids[0]}`
    }
    if (item.source_id === 'anthropic' && !(url.pathname.startsWith('/news/') || url.pathname.startsWith('/research/') || /^\/claude-[a-z0-9-]+\/?$/.test(url.pathname))) return
    if (url.protocol === 'https:' && !url.username && !url.password && !url.port && url.hostname === expected[0] && url.pathname.startsWith(expected[1])) return url.href
  } catch { /* 不显示无效原文链接。 */ }
}

export const newsSourceLinks: Record<string, string> = {
  'go-blog': 'https://go.dev/blog/',
  openai: 'https://openai.com/news/',
  'openai-python': 'https://github.com/openai/openai-python/releases',
  'openai-node': 'https://github.com/openai/openai-node/releases',
  'github-engineering': 'https://github.blog/engineering/',
  kubernetes: 'https://kubernetes.io/blog/',
  cloudflare: 'https://blog.cloudflare.com/',
  'youtube-openai': 'https://www.youtube.com/@OpenAI',
  antigravity: 'https://antigravity.google/blog',
  deepmind: 'https://deepmind.google/blog/',
  anthropic: 'https://www.anthropic.com/news',
  huggingface: 'https://huggingface.co/blog',
  'youtube-google-dev': 'https://www.youtube.com/@GoogleDevelopers',
  'bytedance-seed': 'https://seed.bytedance.com/en/',
  'black-forest-labs': 'https://bfl.ai/blog',
  'github-ai-projects': 'https://github.com/topics/ai',
  'github-go-projects': 'https://github.com/topics/go',
  'github-new-projects': 'https://github.com/topics/ai',
}
