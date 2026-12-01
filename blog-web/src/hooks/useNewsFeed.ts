import { useCallback, useEffect, useState } from 'react'
import { newsApi, type NewsResult, type NewsTopic, type NewsViewMode, type NewsFamily, type NewsCategory } from '../api/news'
import { errorMessage } from '../api/http'

interface Snapshot { key: string; data?: NewsResult; error: string; loading: boolean }
/** 同主题后台刷新保留正文；切换主题或页码时立即隐藏旧列表。 */
export function useNewsFeed(topic: NewsTopic, page: number, view: NewsViewMode = 'all', family: NewsFamily = '', category: NewsCategory = '') {
  const key = `${view}/${family}/${category}/${topic}/${page}`
  const [version, setVersion] = useState(0)
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const reload = useCallback(() => setVersion(value => value + 1), [])
  useEffect(() => {
    const controller = new AbortController()
    let active = true
    setSnapshot(previous => previous?.key === key ? { ...previous, error: '', loading: true } : { key, error: '', loading: true })
    void newsApi.list(topic, page, controller.signal, view, family, category).then(data => {
      if (active) setSnapshot({ key, data, error: '', loading: false })
    }, cause => {
      if (active && !controller.signal.aborted) setSnapshot(previous => ({ key, data: previous?.key === key ? previous.data : undefined, error: errorMessage(cause), loading: false }))
    })
    return () => { active = false; controller.abort() }
  }, [key, topic, page, view, family, category, version])
  const current = snapshot?.key === key ? snapshot : undefined
  const preparing = current?.data?.refreshing
  useEffect(() => {
    const timer = window.setInterval(() => { if (!document.hidden) reload() }, preparing ? 2500 : 300000)
    return () => window.clearInterval(timer)
  }, [reload, preparing])
  return { data: current?.data, pending: !current || (!current.data && current.loading), loading: !current || current.loading, error: current?.error || '', reload }
}
