import { useCallback, useEffect, useState } from 'react'
import { newsApi, type NewsResult, type NewsTopic, type NewsViewMode, type NewsFamily, type NewsCategory } from '../api/news'
import { errorMessage } from '../api/http'

interface Snapshot { key: string; data?: NewsResult; error: string; loading: boolean; stale: boolean }
/** 同主题刷新与切筛选/翻页加载期间平滑保留旧列表避免塌陷闪屏；新条件加载失败时清空旧数据避免误导。 */
export function useNewsFeed(topic: NewsTopic, page: number, view: NewsViewMode = 'all', family: NewsFamily = '', category: NewsCategory = '') {
  const key = `${view}/${family}/${category}/${topic}/${page}`
  const [version, setVersion] = useState(0)
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const reload = useCallback(() => setVersion(value => value + 1), [])
  useEffect(() => {
    const controller = new AbortController()
    let active = true
    setSnapshot(previous => previous?.key === key
      ? { ...previous, error: '', loading: true }
      : { key, data: previous?.data, error: '', loading: true, stale: Boolean(previous?.data) })
    void newsApi.list(topic, page, controller.signal, view, family, category).then(data => {
      if (active) setSnapshot({ key, data, error: '', loading: false, stale: false })
    }, cause => {
      if (active && !controller.signal.aborted) setSnapshot(previous => ({
        key,
        data: previous?.key === key && !previous.stale ? previous.data : undefined,
        error: errorMessage(cause),
        loading: false,
        stale: false,
      }))
    })
    return () => { active = false; controller.abort() }
  }, [key, topic, page, view, family, category, version])
  const current = snapshot?.key === key ? snapshot : undefined
  const data = current ? current.data : snapshot?.data
  const loading = !current || current.loading
  const preparing = current && !current.stale && current.data?.refreshing
  useEffect(() => {
    const timer = window.setInterval(() => { if (!document.hidden) reload() }, preparing ? 2500 : 300000)
    return () => window.clearInterval(timer)
  }, [reload, preparing])
  return { data, pending: !data && loading, loading, updating: Boolean(data && loading), error: current?.error || '', reload }
}
