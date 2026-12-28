import { memo, useMemo } from 'react'
import { renderAIAnswer } from '../lib/aiAnswer'

interface Props {
  source: string
  streaming?: boolean
}

function AIAnswerContent({ source, streaming = false }: Props) {
  // 只在原文变化时重新净化排版；历史答案不随输入、时钟或其他流式消息重算。
  const html = useMemo(() => renderAIAnswer(source), [source])
  return <div className={`reading-content ai-answer${streaming ? ' ai-answer-streaming' : ''}`} dangerouslySetInnerHTML={{ __html: html }} />
}

export default memo(AIAnswerContent)
