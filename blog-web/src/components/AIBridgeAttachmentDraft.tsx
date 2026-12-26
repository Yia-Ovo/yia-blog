import { useEffect, useRef, useState } from 'react'
import UiIcon from './UiIcon'
import { useI18n } from '../i18n'
import { restorePreviewFocus } from '../lib/aiInteraction'
import { bridgeAttachmentSize, type AIBridgeAttachmentDraft as Draft } from '../lib/aiBridgeAttachments'

export default function AIBridgeAttachmentDraft({ value, disabled, onRemove }: { value: Draft; disabled: boolean; onRemove: () => void }) {
  const { t } = useI18n()
  const dialog = useRef<HTMLDialogElement>(null)
  const trigger = useRef<HTMLElement | null>(null)
  const [opened, setOpened] = useState(false)
  const [preview, setPreview] = useState<{ file: File; src: string } | null>(null)
  const src = preview?.file === value.file ? preview.src : ''
  useEffect(() => {
    setOpened(false)
    setPreview(null)
    if (!/^image\/(jpeg|png|webp)$/.test(value.file.type) || typeof URL.createObjectURL !== 'function') return
    const url = URL.createObjectURL(value.file)
    const frame = dialog.current
    setPreview({ file: value.file, src: url })
    // 预览直接使用选中的原文件；移除、发送或离开聊天后释放本地图片。
    return () => { if (frame?.open) frame.close(); URL.revokeObjectURL(url) }
  }, [value.file])
  function closed() { setOpened(false); restorePreviewFocus(dialog.current, trigger.current); trigger.current = null }
  function close() { dialog.current?.close(); closed() }
  return <><div className="ai-attachment-draft">
    {src ? <button type="button" className="ai-attachment-preview" aria-label={t('查看图片 {name}', { name: value.file.name })} onClick={event => { trigger.current = event.currentTarget; setOpened(true); dialog.current?.showModal() }}><img src={src} alt={value.file.name} /></button> : <UiIcon name="folder" size={23} />}
    <span data-tooltip={value.file.name}>{value.file.name}<small>{bridgeAttachmentSize(value.file.size)}{value.uploaded && ` · ${t('已上传，等待发送')}`}</small>{value.uploadName && value.uploadName !== value.file.name && <small data-tooltip={value.uploadName}>{t('发送文件名：{name}', { name: value.uploadName })}</small>}</span>
    <button type="button" aria-label={t('移除附件 {name}', { name: value.file.name })} disabled={disabled} onClick={onRemove}><UiIcon name="close" size={14} /></button>
  </div><dialog ref={dialog} className="ai-memory ai-image-preview ai-draft-image-dialog" aria-label={t('查看图片 {name}', { name: value.file.name })} onClose={closed} onCancel={closed} onClick={event => {
    if (event.target !== event.currentTarget) return
    const rect = event.currentTarget.getBoundingClientRect()
    if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) close()
  }}>
    <header><strong>{value.file.name}</strong><button type="button" className="icon-button" aria-label={t('关闭图片')} onClick={close}><UiIcon name="close" size={18} /></button></header>
    {opened && src && <img src={src} alt={value.file.name} />}
  </dialog></>
}
