import { useEffect, useState } from 'react'
import UiIcon from './UiIcon'
import { useI18n } from '../i18n'
import { bridgeAttachmentSize, type AIBridgeAttachmentDraft as Draft } from '../lib/aiBridgeAttachments'

export default function AIBridgeAttachmentDraft({ value, disabled, onRemove }: { value: Draft; disabled: boolean; onRemove: () => void }) {
  const { t } = useI18n()
  const [preview, setPreview] = useState('')
  useEffect(() => {
    if (!/^image\/(jpeg|png|webp)$/.test(value.file.type) || typeof URL.createObjectURL !== 'function') return
    const url = URL.createObjectURL(value.file)
    setPreview(url)
    return () => URL.revokeObjectURL(url)
  }, [value.file])
  return <div className="ai-attachment-draft">{preview ? <img src={preview} alt={value.file.name} /> : <UiIcon name="folder" size={23} />}<span title={value.file.name}>{value.file.name}<small>{bridgeAttachmentSize(value.file.size)}{value.uploaded && ` · ${t('已上传，等待发送')}`}</small></span><button type="button" aria-label={t('移除附件 {name}', { name: value.file.name })} disabled={disabled} onClick={onRemove}><UiIcon name="close" size={14} /></button></div>
}
