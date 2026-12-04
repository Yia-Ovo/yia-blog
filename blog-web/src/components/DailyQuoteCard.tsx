import { useEffect, useId, useRef, useState } from 'react'
import { quoteApi } from '../api/quote'
import type { QuoteItem, QuoteResult } from '../api/quote'
import { useI18n } from '../i18n'
import { dailyQuoteIndex, dailyQuotes, localDateKey, nextLocalMidnightDelay } from '../lib/dailyQuote'
import './daily-quote.css'

function isAbortError(error: unknown): boolean {
  return (error instanceof DOMException || error instanceof Error) && error.name === 'AbortError'
}

function pickValidQuote(result: QuoteResult | null | undefined): QuoteItem | null {
  if (!result || result.status !== 'ready' || !result.quote) return null
  return result.quote.text.trim() ? result.quote : null
}

function buildRemoteAttribution(quote: QuoteItem): string {
  const author = quote.author?.trim() || ''
  const source = quote.source?.trim() || ''
  if (author && source) return `${author} · ${source}`
  return author || source
}

/** 仅允许合法的 http/https 出处链接，避免后端或上游数据注入危险协议。 */
function safeQuoteUrl(raw?: string): string | null {
  const trimmed = raw?.trim()
  if (!trimmed || !/^https?:\/\//i.test(trimmed)) return null
  try {
    const parsed = new URL(trimmed)
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') return null
    return parsed.href
  } catch {
    return null
  }
}

export default function DailyQuoteCard() {
  const { locale, t } = useI18n()
  const titleID = useId()
  const [selection, setSelection] = useState(() => ({ date: new Date(), offset: 0 }))
  const [remoteQuote, setRemoteQuote] = useState<QuoteItem | null>(null)
  const [loading, setLoading] = useState(false)
  const requestControllerRef = useRef<AbortController | null>(null)
  const requestSeqRef = useRef(0)
  const dateKey = localDateKey(selection.date)

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout>
    function refreshDay() {
      const now = new Date()
      setSelection((previous) => localDateKey(previous.date) === localDateKey(now) ? previous : { date: now, offset: 0 })
      clearTimeout(timer)
      // 用下一个本地午夜而非固定 24 小时；稍作缓冲，避免在日界线前触发。
      timer = setTimeout(refreshDay, nextLocalMidnightDelay(now) + 50)
    }
    function onVisible() { if (document.visibilityState === 'visible') refreshDay() }
    refreshDay()
    document.addEventListener('visibilitychange', onVisible)
    window.addEventListener('focus', refreshDay)
    window.addEventListener('pageshow', refreshDay)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', onVisible)
      window.removeEventListener('focus', refreshDay)
      window.removeEventListener('pageshow', refreshDay)
    }
  }, [])

  useEffect(() => {
    requestControllerRef.current?.abort()
    const controller = new AbortController()
    requestControllerRef.current = controller
    const seq = ++requestSeqRef.current
    setRemoteQuote(null)
    setLoading(true)

    void (async () => {
      try {
        const result = await quoteApi.daily(dateKey, controller.signal)
        if (requestSeqRef.current !== seq || controller.signal.aborted) return
        setRemoteQuote(pickValidQuote(result))
      } catch (error) {
        if (requestSeqRef.current !== seq || controller.signal.aborted || isAbortError(error)) return
        setRemoteQuote(null)
      } finally {
        if (requestSeqRef.current === seq && !controller.signal.aborted) setLoading(false)
      }
    })()

    return () => {
      requestSeqRef.current += 1
      requestControllerRef.current?.abort()
      requestControllerRef.current = null
    }
  }, [dateKey])

  function nextThought() {
    requestControllerRef.current?.abort()
    const controller = new AbortController()
    requestControllerRef.current = controller
    const seq = ++requestSeqRef.current
    const exclude = remoteQuote?.id
    setLoading(true)

    void (async () => {
      try {
        const result = await quoteApi.random(exclude, controller.signal)
        if (requestSeqRef.current !== seq || controller.signal.aborted) return
        const nextQuote = pickValidQuote(result)
        if (nextQuote) {
          setRemoteQuote(nextQuote)
          return
        }
      } catch (error) {
        if (requestSeqRef.current !== seq || controller.signal.aborted || isAbortError(error)) return
      } finally {
        if (requestSeqRef.current === seq && !controller.signal.aborted) setLoading(false)
      }
      if (requestSeqRef.current !== seq || controller.signal.aborted) return
      const now = new Date()
      setRemoteQuote(null)
      setSelection((previous) => ({ date: now, offset: localDateKey(previous.date) === localDateKey(now) ? previous.offset + 1 : 1 }))
    })()
  }

  const entry = dailyQuotes[dailyQuoteIndex(selection.date, selection.offset)] ?? dailyQuotes[0]!
  const quote = remoteQuote ? remoteQuote.text.trim() : entry[locale]
  const remoteLabel = remoteQuote ? (buildRemoteAttribution(remoteQuote) || t('佚名')) : ''
  const remoteUrl = remoteQuote ? safeQuoteUrl(remoteQuote.source_url) : null

  return <section className="daily-quote-card" aria-labelledby={titleID}>
    <header className="daily-quote-heading">
      <h3 id={titleID}>{t('每日一言')}</h3>
      <time dateTime={dateKey}>{new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' }).format(selection.date)}</time>
    </header>
    <figure className="daily-quote-thought" aria-live="polite" aria-atomic="true">
      <span className="daily-quote-mark" aria-hidden="true">“</span>
      <blockquote><p>{quote}</p></blockquote>
      <figcaption><span aria-hidden="true">— </span>{remoteQuote
        ? (remoteUrl
          ? <a href={remoteUrl} target="_blank" rel="noreferrer"><cite>{remoteLabel}</cite></a>
          : <cite>{remoteLabel}</cite>)
        : entry.source
          ? <><a href={entry.source.url} target="_blank" rel="noreferrer"><cite>{entry.source.label[locale]}</cite></a>{locale !== (entry.source.originalLocale ?? 'zh-CN') && <> · {t('本站译文')}</>}</>
          : t('本站原创')}</figcaption>
    </figure>
    <footer className="daily-quote-footer">
      <span className="daily-quote-rule" aria-hidden="true" />
      <button type="button" data-loading={loading || undefined} onClick={nextThought}>
        <svg aria-hidden="true" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round"><path d="M20 7v5h-5M4 17v-5h5" /><path d="M6.1 6.1a8 8 0 0 1 13.5 4M4.4 13.9a8 8 0 0 0 13.5 4" /></svg>
        {t('换一句')}
      </button>
    </footer>
  </section>
}
