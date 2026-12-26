import { useEffect, useRef, useState } from 'react'
import { useI18n } from '../i18n'
import UiIcon from './UiIcon'

export interface AIMessageActionsProps {
  /** 要复制的原始回答文本（Markdown / 纯文本） */
  copyText?: string
  /** 可选的重试回调；不传时不展示重试按钮（如 Codex 原聊天 / 项目互通不静默重放） */
  onRetry?: () => void
  /** 重试按钮是否禁用（发送中 / 回答中 / 切换中 / 模型不可用） */
  retryDisabled?: boolean
}

async function copyPlainText(text: string): Promise<boolean> {
  if (navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // 回退到选区复制，兼容非安全上下文或剪贴板权限受限浏览器。
    }
  }
  try {
    const textarea = document.createElement('textarea')
    textarea.value = text
    textarea.setAttribute('readonly', '')
    textarea.style.position = 'fixed'
    textarea.style.opacity = '0'
    textarea.style.pointerEvents = 'none'
    document.body.append(textarea)
    textarea.select()
    const ok = document.execCommand('copy')
    textarea.remove()
    return ok
  } catch {
    return false
  }
}

export default function AIMessageActions({ copyText = '', onRetry, retryDisabled = false }: AIMessageActionsProps) {
  const { t } = useI18n()
  const [copyState, setCopyState] = useState<'idle' | 'copied' | 'failed'>('idle')
  const timer = useRef(0)
  const alive = useRef(true)

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
      window.clearTimeout(timer.current)
    }
  }, [])

  const canCopy = copyText.trim().length > 0
  if (!canCopy && !onRetry) return null

  const handleCopy = async () => {
    if (!canCopy) return
    const ok = await copyPlainText(copyText)
    if (!alive.current) return
    setCopyState(ok ? 'copied' : 'failed')
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => { if (alive.current) setCopyState('idle') }, 1800)
  }

  const copyLabel = copyState === 'copied' ? t('已复制') : copyState === 'failed' ? t('复制失败') : t('复制回答')

  return (
    <div className="ai-message-actions">
      {canCopy && (
        <button
          type="button"
          className="ai-msg-action"
          data-copied={copyState === 'copied' ? 'true' : undefined}
          aria-label={copyLabel}
          data-tooltip={copyLabel}
          onClick={() => { void handleCopy() }}
        >
          <UiIcon name={copyState === 'copied' ? 'check' : 'copy'} size={15} />
        </button>
      )}
      {onRetry && (
        <button
          type="button"
          className="ai-msg-action"
          aria-label={t('重试回答')}
          data-tooltip={t('重试回答')}
          disabled={retryDisabled}
          onClick={onRetry}
        >
          <UiIcon name="refresh" size={15} />
        </button>
      )}
    </div>
  )
}
