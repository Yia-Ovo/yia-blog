import { useEffect, useRef } from 'react'
import type { AIAttachment } from '../api/ai'
import { attachmentImage } from '../lib/aiAttachments'
import { restorePreviewFocus } from '../lib/aiInteraction'
import { useI18n } from '../i18n'
import UiIcon from './UiIcon'

export default function AIImagePreviewDialog({ value, onClose }: { value: AIAttachment | null; onClose: () => void }) {
  const { t } = useI18n()
  const dialog = useRef<HTMLDialogElement>(null)
  const trigger = useRef<HTMLElement | null>(null)
  const opened = useRef(false)
  const closeCallback = useRef(onClose)
  closeCallback.current = onClose
  useEffect(() => {
    const frame = dialog.current
    if (!value) { if (frame?.open) frame.close(); return }
    trigger.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    opened.current = true
    frame?.showModal()
    return () => { if (frame?.open) frame.close() }
  }, [value])
  function closed() {
    if (!opened.current) return
    opened.current = false
    restorePreviewFocus(dialog.current, trigger.current)
    trigger.current = null
    closeCallback.current()
  }
  function close() { dialog.current?.close(); closed() }
  return <dialog ref={dialog} className="ai-memory ai-image-preview" aria-label={t('查看附件图片')} onClose={closed} onCancel={closed} onClick={event => {
    if (event.target !== event.currentTarget) return
    const rect = event.currentTarget.getBoundingClientRect()
    if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) close()
  }}><header><strong>{value?.name}</strong><button type="button" className="icon-button" aria-label={t('关闭图片')} onClick={close}><UiIcon name="close" size={18} /></button></header>{value && <img src={attachmentImage(value)} alt={value.name} />}</dialog>
}
