import { useCallback, useEffect, useState } from 'react'

export type AIAnswerStyle = 'vivid' | 'clean'

const STORAGE_KEY = 'yia-ai-answer-style'
const listeners = new Set<(style: AIAnswerStyle) => void>()
let fallbackStyle: AIAnswerStyle = 'vivid'

function readAnswerStyle(): AIAnswerStyle {
  try { return window.localStorage.getItem(STORAGE_KEY) === 'clean' ? 'clean' : 'vivid' }
  catch { return fallbackStyle }
}

function writeAnswerStyle(next: AIAnswerStyle) {
  fallbackStyle = next
  try { window.localStorage.setItem(STORAGE_KEY, next) }
  catch { /* 受限存储下仍在当前页面同步切换。 */ }
  for (const listener of listeners) listener(next)
}

/** 网页和项目互通共用青色/白色效果，只改变展示，不重建聊天原文。 */
export default function useAIAnswerStyle() {
  const [answerStyle, setAnswerStyle] = useState<AIAnswerStyle>(readAnswerStyle)
  useEffect(() => {
    listeners.add(setAnswerStyle)
    const onStorage = (event: StorageEvent) => {
      if (event.key === STORAGE_KEY || event.key === null) setAnswerStyle(event.newValue === 'clean' ? 'clean' : 'vivid')
    }
    window.addEventListener('storage', onStorage)
    return () => { listeners.delete(setAnswerStyle); window.removeEventListener('storage', onStorage) }
  }, [])
  const toggleAnswerStyle = useCallback(() => writeAnswerStyle(answerStyle === 'clean' ? 'vivid' : 'clean'), [answerStyle])
  return { answerStyle, toggleAnswerStyle }
}
