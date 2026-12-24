import { useCallback, useEffect, useState } from 'react'

export type AIAnswerStyle = 'vivid' | 'clean'

const STORAGE_KEY = 'yia-ai-answer-style'
const listeners = new Set<(style: AIAnswerStyle) => void>()

function readAnswerStyle(): AIAnswerStyle {
  try {
    return window.localStorage.getItem(STORAGE_KEY) === 'clean' ? 'clean' : 'vivid'
  } catch {
    return 'vivid'
  }
}

function writeAnswerStyle(next: AIAnswerStyle) {
  try {
    window.localStorage.setItem(STORAGE_KEY, next)
  } catch {
    // 无痕模式或受限存储下仅保留本次会话内切换。
  }
  for (const listener of listeners) listener(next)
}

// 网页 AI 与项目互通共享回答排版模式（冰青微光 / 素雅文档），本地记忆且实时同步。
export default function useAIAnswerStyle() {
  const [answerStyle, setAnswerStyle] = useState<AIAnswerStyle>(readAnswerStyle)

  useEffect(() => {
    listeners.add(setAnswerStyle)
    const onStorage = (event: StorageEvent) => {
      if (event.key === STORAGE_KEY) setAnswerStyle(event.newValue === 'clean' ? 'clean' : 'vivid')
    }
    window.addEventListener('storage', onStorage)
    return () => {
      listeners.delete(setAnswerStyle)
      window.removeEventListener('storage', onStorage)
    }
  }, [])

  const toggleAnswerStyle = useCallback(() => {
    const next: AIAnswerStyle = answerStyle === 'clean' ? 'vivid' : 'clean'
    writeAnswerStyle(next)
  }, [answerStyle])

  return { answerStyle, toggleAnswerStyle }
}
