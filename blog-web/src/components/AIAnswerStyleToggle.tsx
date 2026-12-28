import { useLayoutEffect, useRef } from 'react'
import { useI18n } from '../i18n'
import useAIAnswerStyle from '../hooks/useAIAnswerStyle'
import './ai-answer-style.css'

/** 只更新最近的聊天外观，切换时保留正文 DOM、草稿和阅读位置。 */
export default function AIAnswerStyleToggle({ inMenu = false }: { inMenu?: boolean }) {
  const { t } = useI18n()
  const { answerStyle, toggleAnswerStyle } = useAIAnswerStyle()
  const button = useRef<HTMLButtonElement>(null)
  const label = t(answerStyle === 'clean' ? '切换为冰青微光排版' : '切换为素雅文档排版')
  useLayoutEffect(() => {
    const chat = button.current?.closest<HTMLElement>('.ai-chat')
    if (chat) chat.dataset.answerStyle = answerStyle
  }, [answerStyle])
  return <button ref={button} type="button" className="ai-tool-button ai-style-toggle" data-style={answerStyle} aria-pressed={answerStyle === 'clean'} aria-label={label} data-tooltip={label} onClick={event => { toggleAnswerStyle(); if (inMenu) event.currentTarget.closest('details')?.removeAttribute('open') }}>
    <span className="ai-style-dot" aria-hidden="true" /><span className={inMenu ? undefined : 'sr-only'}>{t(answerStyle === 'clean' ? '素雅' : '冰青')}</span>
  </button>
}
