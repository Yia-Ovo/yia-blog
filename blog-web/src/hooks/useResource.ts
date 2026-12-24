import { useCallback, useEffect, useState } from 'react'
import { errorMessage } from '../api/http'

type Loader<T> = (signal: AbortSignal) => Promise<T>
interface Result<T> { load: Loader<T>; version: number; keepKey?: string; data?: T; error: string }
interface ResourceOptions { keepPreviousKey?: string }

/** load 使用 useCallback 声明；默认立即隐藏旧数据，仅在显式提供相同 keepPreviousKey（同身份同权限范围）时过渡保留上一批数据。 */
export function useResource<T>(load: Loader<T>, options?: ResourceOptions) {
  const keepKey = options?.keepPreviousKey
  const [version, setVersion] = useState(0)
  const [result, setResult] = useState<Result<T>>()
  const reload = useCallback(() => { setVersion((value) => value + 1) }, [])

  useEffect(() => {
    const controller = new AbortController()
    let active = true
    void (async () => {
      try {
        const data = await load(controller.signal)
        if (active) setResult({ load, version, keepKey, data, error: '' })
      } catch (cause) {
        if (active && !controller.signal.aborted) setResult({ load, version, keepKey, error: errorMessage(cause) })
      }
    })()
    // 除了取消网络请求，还要拒绝忽略 AbortSignal 的旧 Promise，兼容 StrictMode。
    return () => { active = false; controller.abort() }
  }, [load, version, keepKey])

  const current = result?.load === load && result.version === version ? result : undefined
  const kept = !current && keepKey !== undefined && result?.keepKey === keepKey && result.data !== undefined ? result.data : undefined
  const data = current ? current.data : kept
  const loading = !current
  return { data, pending: loading && kept === undefined, loading, updating: loading && kept !== undefined, error: current?.error || '', reload }
}
