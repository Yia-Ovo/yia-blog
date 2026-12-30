import { useCallback, useRef, type Dispatch, type SetStateAction } from 'react'
import type { AIConversation } from '../api/ai'

// API 快照只含 JSON 值；逐字段比较保留状态、附件、来源和未来新增字段。
function sameSnapshot(left: unknown, right: unknown): boolean {
  if (left === right) return true
  if (!left || !right || typeof left !== 'object' || typeof right !== 'object') return false
  if (Array.isArray(left) !== Array.isArray(right)) return false
  const leftFields = Object.keys(left)
  const rightFields = Object.keys(right)
  if (leftFields.length !== rightFields.length) return false
  return leftFields.every(key => Object.hasOwn(right, key) && sameSnapshot(
    (left as Record<string, unknown>)[key], (right as Record<string, unknown>)[key],
  ))
}

/** 相同跨端回执复用正文快照；真实变化仍更新，缓存沿用原有 30 会话上限。 */
export default function useAIConversationCache(setConversation: Dispatch<SetStateAction<AIConversation | null>>) {
  const conversationCache = useRef(new Map<string, AIConversation>())
  const cacheConversation = useCallback((value: AIConversation) => {
    const cache = conversationCache.current
    const previous = cache.get(value.id)
    let next = value
    if (previous && sameSnapshot(previous.messages, value.messages)) {
      next = sameSnapshot({ ...previous, messages: undefined }, { ...value, messages: undefined })
        ? previous : { ...value, messages: previous.messages }
    }
    cache.delete(value.id)
    cache.set(value.id, next)
    if (cache.size > 30) {
      const oldest = cache.keys().next().value
      if (oldest) cache.delete(oldest)
    }
    setConversation(next)
  }, [setConversation])
  return { conversationCache, cacheConversation }
}
