import { useCallback, useMemo, useSyncExternalStore } from 'react'

export default function useMediaQuery(query: string) {
  const media = useMemo(() => typeof window !== 'undefined' && typeof window.matchMedia === 'function' ? window.matchMedia(query) : null, [query])
  const subscribe = useCallback((listener: () => void) => {
    if (media?.addEventListener) {
      media.addEventListener('change', listener)
      return () => media.removeEventListener('change', listener)
    }
    media?.addListener?.(listener)
    return () => media?.removeListener?.(listener)
  }, [media])
  return useSyncExternalStore(subscribe, () => media?.matches ?? false, () => false)
}
