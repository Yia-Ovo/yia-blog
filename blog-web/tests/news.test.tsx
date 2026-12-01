import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import NewsView from '../src/views/NewsView'
import { newsArticleLink, type NewsItem, type NewsResult } from '../src/api/news'
import { setLocale } from '../src/i18n'
import { discoveryGuide } from '../src/lib/newsDiscovery'
let container: HTMLDivElement, root: Root
let router: ReturnType<typeof createMemoryRouter>
const item: NewsItem = { id: 'one', source_id: 'go-blog', topic: 'go', title: 'A new Go API for JSON', summary: 'Official summary', url: 'https://go.dev/blog/jsonv2', published_at: '2026-11-21T00:00:00Z' }
const result = (): NewsResult => ({ list: [item], sources: [{ id: 'go-blog', name: 'Go Blog', topic: 'go', url: 'https://go.dev/blog/', last_success: '2026-12-01T00:00:00Z', stale: false }], total: 31, page: 2, pages: 3, checked_at: '2026-12-01T00:00:00Z', refreshing: false })
const reply = (data: NewsResult) => new Response(JSON.stringify({ code: 200, data }))
beforeEach(() => { vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true); vi.stubGlobal('fetch', vi.fn(async () => reply(result()))); setLocale('zh-CN'); container = document.createElement('div'); document.body.append(container); root = createRoot(container) })
afterEach(async () => { await act(async () => root.unmount()); router?.dispose(); container.remove(); vi.unstubAllGlobals(); vi.restoreAllMocks(); setLocale('zh-CN') })
async function render(path = '/news?page=2') { router = createMemoryRouter([{ path: '/news', element: <NewsView /> }], { initialEntries: [path] }); await act(async () => root.render(<RouterProvider router={router} />)) }
it('shows original titles, source/date and safe external links with collapsed source details', async () => {
 await render(); expect(container.textContent).toContain(item.title); expect(container.querySelector('details')?.open).toBe(false)
 const link = container.querySelector<HTMLAnchorElement>('.news-item h2 a')!; expect(link.href).toBe(item.url); expect(link.target).toBe('_blank'); expect(link.rel).toContain('noopener')
 expect(container.querySelector('.news-item-meta')?.textContent).toContain('Go Blog'); expect(container.querySelector('time')?.dateTime).toBe(item.published_at)
 const url = new URL(String(vi.mocked(fetch).mock.calls[0]![0]), 'https://blog.test'); expect(url.pathname).toBe('/api/blog/v1/news/list'); expect(url.searchParams.get('page')).toBe('2'); expect(vi.mocked(fetch).mock.calls[0]![1]?.credentials).toBe('omit')
})
it('resets pagination when changing topics and does not display the prior filter during loading', async () => {
 await render(); const button = Array.from(container.querySelectorAll('button')).find(node => node.textContent === 'AI')!
 await act(async () => button.click()); expect(router.state.location.search).toBe('?topic=ai')
 const url = new URL(String(vi.mocked(fetch).mock.calls[1]![0]), 'https://blog.test'); expect(url.searchParams.get('topic')).toBe('ai'); expect(url.searchParams.get('page')).toBe('1')
})
it('retains content with stale-source status and renders upstream text as plain text', async () => {
 const data = result(); data.sources[0]!.stale = true; data.list = [{ ...item, title: '<img src=x onerror=alert(1)>', summary: '<script>bad()</script>' }]; vi.mocked(fetch).mockResolvedValue(reply(data)); await render()
 expect(container.textContent).toContain('更新暂不可用，保留上次内容'); expect(container.querySelector('.news-item img')).toBeNull(); expect(container.querySelector('.news-item script')).toBeNull(); expect(container.querySelector('.news-item h2')?.textContent).toContain('<img')
})
it('rejects arbitrary hosts, credentials, schemes and cross-source release links', () => {
 for (const url of ['javascript:alert(1)', 'https://go.dev.evil/blog/a', 'https://user:pass@go.dev/blog/a', 'https://go.dev:444/blog/a', 'https://github.com/other/project/releases/tag/v1']) expect(newsArticleLink({ ...item, url })).toBeUndefined()
 expect(newsArticleLink(item)).toBe(item.url)
})
it('shows an honest empty initial-loading state without inventing articles', async () => {
 const data = result(); data.list = []; data.total = 0; data.pages = 0; data.refreshing = true; vi.mocked(fetch).mockResolvedValue(reply(data)); await render('/news')
 expect(container.textContent).toContain('正在获取官方更新'); expect(container.querySelector('.news-item')).toBeNull()
})

it('keeps the visible article and expanded sources while refreshing the same page', async () => {
 await render(); const details = container.querySelector('details')!; details.open = true
 let complete!: (value: Response) => void
 vi.mocked(fetch).mockReturnValueOnce(new Promise<Response>(resolve => { complete = resolve }))
 const button = container.querySelector<HTMLButtonElement>('button[aria-label="刷新资讯列表"]')!
 await act(async () => button.click())
 expect(container.querySelector('.news-item h2')?.textContent).toContain(item.title); expect(details.open).toBe(true)
 await act(async () => complete(reply(result())))
 expect(container.querySelector('.news-item h2')?.textContent).toContain(item.title)
})

it('shows official YouTube items as videos without loading a player or third-party image', async () => {
 const data = result(); data.list = [{ ...item, source_id: 'youtube-openai', topic: 'ai', title: 'How to build coding agents', url: 'https://www.youtube.com/watch?v=S01Brt-Svdw' }]
 data.sources = [{ id: 'youtube-openai', name: 'OpenAI · YouTube', topic: 'ai', format: 'video', url: 'https://www.youtube.com/@OpenAI', last_success: data.checked_at, stale: false }]
 vi.mocked(fetch).mockResolvedValue(reply(data)); await render('/news?topic=ai')
 expect(container.querySelector('.news-format')?.textContent).toBe('视频'); const link = Array.from(container.querySelectorAll<HTMLAnchorElement>('.news-item a')).find(a => a.textContent === '观看视频')!
 expect(link.href).toBe(data.list[0]!.url); expect(container.querySelector('iframe')).toBeNull(); expect(container.querySelector('.news-item img')).toBeNull()
 expect(newsArticleLink({ ...data.list[0]!, url: 'https://www.youtube.com/watch?v=bad' })).toBeUndefined()
 expect(newsArticleLink({ ...data.list[0]!, url: 'https://www.youtube.com/watch?v=S01Brt-Svdw&v=C6DENY3rgqg' })).toBeUndefined()
})
it('loads the engineering topic and keeps its original source attribution', async () => {
 const data = result(); data.list = [{ ...item, source_id: 'github-engineering', topic: 'engineering', title: 'Git storage architecture', url: 'https://github.blog/engineering/architecture/storage/' }]; data.sources = [{ id: 'github-engineering', name: 'GitHub Engineering', topic: 'engineering', format: 'article', url: 'https://github.blog/engineering/', last_success: data.checked_at, stale: false }]
 vi.mocked(fetch).mockResolvedValue(reply(data)); await render('/news?topic=engineering')
 const url = new URL(String(vi.mocked(fetch).mock.calls[0]![0]), 'https://blog.test'); expect(url.searchParams.get('topic')).toBe('engineering'); expect(container.querySelector('.news-item-meta')?.textContent).toContain('GitHub Engineering')
 expect(Array.from(container.querySelectorAll('button')).find(button => button.textContent === '工程实践')?.getAttribute('aria-pressed')).toBe('true')
 expect(container.querySelector<HTMLAnchorElement>('.news-item h2 a')?.href).toBe(data.list[0]!.url)
})

it('defaults to focused AI discovery with grounded Chinese notes and keeps the original title', async () => {
 const data=result();data.page=1;data.list=[{...item,source_id:'antigravity',topic:'ai',kind:'model',title:'Gemini 4 Neon in Google Antigravity',url:'https://antigravity.google/blog/gemini-4-neon-in-google-antigravity'}];data.sources=[{id:'antigravity',name:'Google Antigravity',topic:'ai',format:'article',url:'https://antigravity.google/blog',last_success:data.checked_at,stale:false}]
 vi.mocked(fetch).mockImplementation(async () => reply(data));await render('/news')
 const url=new URL(String(vi.mocked(fetch).mock.calls[0]![0]),'https://blog.test');expect(url.searchParams.get('view')).toBe('focus')
 expect(container.querySelector('.news-feature h2')?.textContent).toContain('Gemini 4 Neon 已接入 Antigravity');expect(container.querySelector('.news-original')?.textContent).toContain(data.list[0]!.title)
 expect(container.querySelector('.news-story-why')).not.toBeNull()
 const button=Array.from(container.querySelectorAll('button')).find(b=>b.textContent==='全部动态')!;await act(async()=>button.click());expect(router.state.location.search).toBe('?view=all')
 expect(container.querySelector('.news-item h2')?.textContent).toContain(data.list[0]!.title)
})

it('filters Claude from the broader discovery view and uses the real model name',async()=>{
 const data=result();data.page=1;data.list=[{...item,source_id:'anthropic',topic:'ai',kind:'model',family:'claude',title:'Introducing Claude Opus 5.5',url:'https://www.anthropic.com/claude-opus-5-5'}];data.sources=[{id:'anthropic',name:'Anthropic / Claude',topic:'ai',format:'article',url:'https://www.anthropic.com/news',last_success:data.checked_at,stale:false}]
 vi.mocked(fetch).mockImplementation(async()=>reply(data));await render('/news?view=focus&family=claude');const url=new URL(String(vi.mocked(fetch).mock.calls[0]![0]),'https://blog.test');expect(url.searchParams.get('family')).toBe('claude');expect(container.querySelector('.news-feature h2')?.textContent).toContain('Claude Opus 5.5');expect(discoveryGuide(data.list[0]!,'zh-CN').product).toBe('Claude Opus 5.5');expect(discoveryGuide(data.list[0]!,'zh-CN').hasNote).toBe(false)
 expect(container.querySelector<HTMLButtonElement>('button[aria-label="资讯方向"]')?.textContent).toContain('Claude')
 expect(newsArticleLink({...data.list[0]!,url:'https://www.anthropic.com/settings'})).toBeUndefined()
})

it('filters video generation across sources and preserves category when selecting Seed', async () => {
 const data=result();data.page=1;data.list=[{...item,topic:'ai',source_id:'bytedance-seed',kind:'model',categories:['video'],title:'Introducing Seedance 2.5',url:'https://seed.bytedance.com/en/blog/seedance'}];data.sources=[{id:'bytedance-seed',name:'ByteDance Seed',topic:'ai',format:'article',url:'https://seed.bytedance.com/en/',last_success:data.checked_at,stale:false}]
 vi.mocked(fetch).mockImplementation(async()=>reply(data));await render('/news?view=focus&category=video')
 expect(container.querySelector('.news-item h2')?.textContent).toContain('Seedance 2.5');expect(container.querySelector('.news-original')?.textContent).toContain(data.list[0]!.title)
 const trigger=container.querySelector<HTMLButtonElement>('button[aria-label="资讯方向"]')!;await act(async()=>trigger.click());const option=Array.from(container.querySelectorAll<HTMLButtonElement>('[role="option"]')).find(node=>node.textContent==='ByteDance Seed')!;await act(async()=>option.click())
 expect(router.state.location.search).toBe('?view=focus&family=bytedance&category=video');const url=new URL(String(vi.mocked(fetch).mock.calls.at(-1)![0]),'https://blog.test');expect(url.searchParams.get('category')).toBe('video')
})

it('shows cumulative repository stats and releases, then switches to new projects without old filters', async () => {
 const data=result();data.page=1;data.list=[{...item,topic:'ai',source_id:'github-ai-projects',kind:'project',categories:['project'],title:'openclaw/openclaw',summary:'The AI that really does things',url:'https://github.com/openclaw/openclaw',project:{stars:12345,language:'TypeScript'}}];data.sources=[{id:'github-ai-projects',name:'GitHub · AI',topic:'ai',format:'repository',url:'https://github.com/topics/ai',last_success:data.checked_at,stale:false}]
 vi.mocked(fetch).mockImplementation(async()=>reply(data));await render('/news?view=projects&topic=ai')
 expect(container.querySelector('.news-project-stats')?.textContent).toContain('累计 Star');expect(container.querySelector('.news-project-stats')?.textContent).toContain('12,345');expect(container.querySelector('.news-original')?.textContent).toContain(data.list[0]!.summary)
 expect(Array.from(container.querySelectorAll<HTMLAnchorElement>('.news-item a')).find(a=>a.textContent==='版本发布')?.href).toBe(data.list[0]!.url+'/releases')
 const button=Array.from(container.querySelectorAll('button')).find(b=>b.textContent==='新项目')!;await act(async()=>button.click());expect(router.state.location.search).toBe('?view=projects&category=new-project')
 expect(newsArticleLink({...data.list[0]!,url:'https://github.com/openclaw/openclaw/issues'})).toBeUndefined()
})
