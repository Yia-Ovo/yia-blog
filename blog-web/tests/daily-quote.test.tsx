import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { QuoteItem, QuoteResult } from '../src/api/quote'
import DailyQuoteCard from '../src/components/DailyQuoteCard'
import { locales, setLocale } from '../src/i18n'
import { dailyQuoteMessages } from '../src/i18n/dailyQuote'
import { dailyQuoteIndex, dailyQuotes, localDateKey, nextLocalMidnightDelay } from '../src/lib/dailyQuote'

let root: Root
let host: HTMLDivElement
const today = () => new Date(2026, 9, 7, 12, 0, 0)
const thought = () => host.querySelector('blockquote p')!.textContent
const reply = (data: QuoteResult) => new Response(JSON.stringify({ code: 200, msg: 'OK', err_msg: '', data }))
const unavailable = (reason: QuoteResult['reason'] = 'disabled'): QuoteResult => ({ status: 'unavailable', stale: false, quote: null, reason })
const readyQuote = (quote: QuoteItem, stale = false): QuoteResult => ({ status: 'ready', stale, quote })
const requestURL = (index: number) => new URL(String(vi.mocked(fetch).mock.calls[index]![0]), 'https://blog.example')
function deferred() {
  let resolve!: (value: Response) => void
  const promise = new Promise<Response>((done) => { resolve = done })
  return { promise, resolve }
}
async function open() { await act(async () => { root.render(<DailyQuoteCard />) }) }
async function next() { await act(async () => { host.querySelector('button')!.click() }) }

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(today())
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('fetch', vi.fn(async () => reply(unavailable())))
  setLocale('zh-CN')
  host = document.createElement('div')
  document.body.append(host)
  root = createRoot(host)
})
afterEach(async () => {
  await act(async () => { root.unmount() })
  host.remove()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  vi.useRealTimers()
  setLocale('zh-CN')
})

describe('daily thought', () => {
  it('uses the local calendar date and changes only at a day boundary', () => {
    const morning = new Date(2026, 9, 7, 0, 0, 0)
    const night = new Date(2026, 9, 7, 23, 59, 59)
    expect(localDateKey(night)).toBe('2026-10-07')
    expect(dailyQuoteIndex(morning)).toBe(dailyQuoteIndex(night))
    expect(dailyQuoteIndex(new Date(2026, 9, 8))).toBe((dailyQuoteIndex(night) + 1) % dailyQuotes.length)
    expect(nextLocalMidnightDelay(night)).toBe(1000)
    expect(nextLocalMidnightDelay(new Date(2026, 11, 31, 23, 59, 59, 500))).toBe(500)
  })

  it('cycles without repeating before all thoughts are shown, then remounts with the daily default', async () => {
    await open()
    const original = thought()
    const seen = new Set([original])
    for (let index = 1; index < dailyQuotes.length; index++) { await next(); seen.add(thought()) }
    expect(seen.size).toBe(dailyQuotes.length)
    await next()
    expect(thought()).toBe(original)
    await next()
    await act(async () => { root.render(null) })
    await open()
    expect(thought()).toBe(original)
  })

  it('resets a manually changed thought after midnight and updates the visible date', async () => {
    vi.setSystemTime(new Date(2026, 9, 7, 23, 59, 59))
    await open()
    await next(); await next()
    await act(async () => { vi.advanceTimersByTime(1100) })
    expect(host.querySelector('time')!.dateTime).toBe('2026-10-08')
    expect(thought()).toBe(dailyQuotes[dailyQuoteIndex(new Date(2026, 9, 8))]!['zh-CN'])
    expect(vi.getTimerCount()).toBe(1)
  })

  it.each(['focus', 'pageshow', 'visibilitychange'])('catches up after sleep on %s and releases listeners on unmount', async (eventName) => {
    await open(); await next()
    vi.setSystemTime(new Date(2026, 9, 9, 9))
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible')
    const target = eventName === 'visibilitychange' ? document : window
    await act(async () => { target.dispatchEvent(new Event(eventName)) })
    expect(host.querySelector('time')!.dateTime).toBe('2026-10-09')
    expect(thought()).toBe(dailyQuotes[dailyQuoteIndex(new Date(2026, 9, 9))]!['zh-CN'])
    await act(async () => { root.render(null) })
    expect(vi.getTimerCount()).toBe(0)
    await act(async () => { target.dispatchEvent(new Event(eventName)) })
    expect(vi.getTimerCount()).toBe(0)
  })

  it('has complete thoughts and translated controls in all four languages without resetting selection', async () => {
    expect(dailyQuotes.length).toBeGreaterThanOrEqual(12)
    for (const entry of dailyQuotes) for (const locale of locales) expect(entry[locale].trim().length).toBeGreaterThan(0)
    await open(); await next()
    const entry = dailyQuotes[dailyQuoteIndex(today(), 1)]!
    for (const locale of locales) {
      await act(async () => { setLocale(locale) })
      expect(thought()).toBe(dailyQuotes[dailyQuoteIndex(today(), 1)]![locale])
      expect(host.querySelector('h3')!.textContent).toBe(locale === 'zh-CN' ? '每日一言' : dailyQuoteMessages['每日一言'][locale])
      expect(host.querySelector('figcaption')!.textContent).toContain(entry.source?.label[locale] ?? (locale === 'zh-CN' ? '本站原创' : dailyQuoteMessages['本站原创'][locale]))
      expect(host.querySelector('button')!.textContent).toBe(locale === 'zh-CN' ? '换一句' : dailyQuoteMessages['换一句'][locale])
    }
  })

  it('works with browser storage disabled', async () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked') })
    await open()
    const original = thought()
    await next()
    expect(thought()).not.toBe(original)
    expect(localStorage.getItem).not.toHaveBeenCalled()
    expect(localStorage.setItem).not.toHaveBeenCalled()
  })

  it.each(['zh-CN', 'en'] as const)('links to the source and marks translations of a %s original', async (originalLocale) => {
    const index = dailyQuotes.findIndex((entry) => entry.source && (entry.source.originalLocale ?? 'zh-CN') === originalLocale)
    expect(index).toBeGreaterThanOrEqual(0)
    vi.setSystemTime(new Date(1970, 0, index + 1, 12))
    await open()
    const entry = dailyQuotes[index]!
    for (const locale of locales) {
      await act(async () => { setLocale(locale) })
      expect(thought()).toBe(entry[locale])
      const link = host.querySelector<HTMLAnchorElement>('figcaption a')!
      expect(link.getAttribute('href')).toBe(entry.source!.url)
      expect(link.textContent).toBe(entry.source!.label[locale])
      expect(link.target).toBe('_blank')
      expect(link.rel).toContain('noreferrer')
      const translationLabel = locale === 'zh-CN' ? '本站译文' : dailyQuoteMessages['本站译文'][locale]
      expect(host.querySelector('figcaption')!.textContent!.includes(translationLabel)).toBe(locale !== originalLocale)
    }
    await next()
    const following = dailyQuotes[(index + 1) % dailyQuotes.length]!
    expect(thought()).toBe(following.vi)
    expect(host.querySelector('figcaption a')?.getAttribute('href')).toBe(following.source?.url)
  })

  it('fetches and displays the remote daily quote with author, source and safe https link', async () => {
    const pending = deferred()
    vi.mocked(fetch).mockReturnValueOnce(pending.promise)
    await open()
    // 初始加载期间立即展示本地回退语录，避免空白闪烁。
    expect(thought()).toBe(dailyQuotes[dailyQuoteIndex(today())]!['zh-CN'])
    expect(requestURL(0).pathname).toBe('/api/blog/v1/quote/daily')
    expect(requestURL(0).searchParams.get('date')).toBe('2026-10-07')
    expect(vi.mocked(fetch).mock.calls[0]![1]?.credentials).toBe('omit')

    await act(async () => {
      pending.resolve(reply(readyQuote({
        id: 'q-daily-1',
        text: '凡是过往，皆为序章。',
        author: '莎士比亚',
        source: '《暴风雨》',
        source_url: 'https://zh.wikisource.org/wiki/暴风雨',
        lang: 'zh-CN',
      })))
    })
    expect(thought()).toBe('凡是过往，皆为序章。')
    const link = host.querySelector<HTMLAnchorElement>('figcaption a')!
    expect(link).not.toBeNull()
    expect(link.getAttribute('href')).toBe('https://zh.wikisource.org/wiki/%E6%9A%B4%E9%A3%8E%E9%9B%A8')
    expect(link.target).toBe('_blank')
    expect(link.rel).toContain('noreferrer')
    expect(link.querySelector('cite')?.textContent).toBe('莎士比亚 · 《暴风雨》')
  })

  it('strips unsafe javascript source_url to a plain cite element without an anchor', async () => {
    vi.mocked(fetch).mockResolvedValueOnce(reply(readyQuote({
      id: 'q-unsafe-1',
      text: '保持好奇，保持清醒。',
      author: '测试作者',
      source_url: 'javascript:alert(1)',
      lang: 'zh-CN',
    })))
    await open()
    expect(thought()).toBe('保持好奇，保持清醒。')
    expect(host.querySelector('figcaption a')).toBeNull()
    expect(host.querySelector('figcaption cite')?.textContent).toBe('测试作者')
  })

  it('requests a random quote excluding the current id and aborts superseded rapid clicks', async () => {
    vi.mocked(fetch).mockResolvedValueOnce(reply(readyQuote({
      id: 'q-daily-1',
      text: '第一句远端语录。',
      author: '作者甲',
      lang: 'zh-CN',
    })))
    await open()
    expect(thought()).toBe('第一句远端语录。')

    const firstRandom = deferred()
    const secondRandom = deferred()
    vi.mocked(fetch).mockReturnValueOnce(firstRandom.promise).mockReturnValueOnce(secondRandom.promise)

    await next()
    const firstSignal = vi.mocked(fetch).mock.calls[1]![1]?.signal
    expect(requestURL(1).pathname).toBe('/api/blog/v1/quote/random')
    expect(requestURL(1).searchParams.get('exclude')).toBe('q-daily-1')
    expect(firstSignal?.aborted).toBe(false)

    await next()
    expect(firstSignal?.aborted).toBe(true)
    expect(requestURL(2).pathname).toBe('/api/blog/v1/quote/random')
    expect(requestURL(2).searchParams.get('exclude')).toBe('q-daily-1')

    await act(async () => {
      secondRandom.resolve(reply(readyQuote({
        id: 'q-random-2',
        text: '第二句远端语录。',
        source: '《新集》',
        lang: 'zh-CN',
      })))
    })
    expect(thought()).toBe('第二句远端语录。')
    expect(host.querySelector('figcaption cite')?.textContent).toBe('《新集》')

    // 旧请求忽略取消信号并晚到时，不得覆盖已展示的新语录。
    await act(async () => {
      firstRandom.resolve(reply(readyQuote({
        id: 'q-random-stale',
        text: '过期的旧语录。',
        author: '旧作者',
        lang: 'zh-CN',
      })))
    })
    expect(thought()).toBe('第二句远端语录。')

    // 再次点击应排除当前展示的新 id，且在无作者/出处时使用多语言回退署名。
    vi.mocked(fetch).mockResolvedValueOnce(reply(readyQuote({
      id: 'q-random-3',
      text: '第三句远端语录。',
      lang: 'zh-CN',
    })))
    await next()
    expect(requestURL(3).searchParams.get('exclude')).toBe('q-random-2')
    expect(thought()).toBe('第三句远端语录。')
    expect(host.querySelector('figcaption cite')?.textContent).toBe('佚名')
    await act(async () => { setLocale('en') })
    expect(host.querySelector('figcaption cite')?.textContent).toBe(dailyQuoteMessages['佚名'].en)
  })

  it('falls back seamlessly to local quotes on unavailable status or network error and advances on click', async () => {
    vi.mocked(fetch)
      .mockRejectedValueOnce(new Error('network down'))
      .mockResolvedValueOnce(reply(unavailable('quote_unavailable')))
      .mockRejectedValueOnce(new Error('still offline'))

    await open()
    const firstLocal = dailyQuotes[dailyQuoteIndex(today(), 0)]!['zh-CN']
    const secondLocal = dailyQuotes[dailyQuoteIndex(today(), 1)]!['zh-CN']
    const thirdLocal = dailyQuotes[dailyQuoteIndex(today(), 2)]!['zh-CN']

    expect(thought()).toBe(firstLocal)
    await next()
    expect(thought()).toBe(secondLocal)
    await next()
    expect(thought()).toBe(thirdLocal)
  })

  it('refetches the remote daily quote when the local calendar date changes at midnight', async () => {
    vi.setSystemTime(new Date(2026, 9, 7, 23, 59, 59))
    vi.mocked(fetch)
      .mockResolvedValueOnce(reply(readyQuote({ id: 'q-day-1', text: '昨天的远端语录。', author: '甲', lang: 'zh-CN' })))
      .mockResolvedValueOnce(reply(readyQuote({ id: 'q-day-2', text: '今天的远端语录。', author: '乙', lang: 'zh-CN' })))

    await open()
    expect(thought()).toBe('昨天的远端语录。')
    expect(requestURL(0).searchParams.get('date')).toBe('2026-10-07')

    await act(async () => { vi.advanceTimersByTime(1100) })
    expect(host.querySelector('time')!.dateTime).toBe('2026-10-08')
    expect(requestURL(1).pathname).toBe('/api/blog/v1/quote/daily')
    expect(requestURL(1).searchParams.get('date')).toBe('2026-10-08')
    expect(thought()).toBe('今天的远端语录。')
    expect(vi.getTimerCount()).toBe(1)
  })
})
