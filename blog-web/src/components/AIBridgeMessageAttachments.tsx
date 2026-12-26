import { useEffect, useRef, useState } from 'react'
import { aiApi, type AIBridgeAttachment, type AIBridgePreviewVariant } from '../api/ai'
import { errorMessage } from '../api/http'
import { useI18n } from '../i18n'
import { bridgeAttachmentSize, downloadBridgeAttachment } from '../lib/aiBridgeAttachments'
import { restorePreviewFocus } from '../lib/aiInteraction'
import UiIcon from './UiIcon'

const emptyPreview = { src: '', loading: false, error: '' }
// 超过 300 KiB 的大图（如手机无损 PNG 截屏）先秒开 1600px 高清展示图，按需再切原图，避免小带宽久等。
const BRIDGE_DISPLAY_PREVIEW_THRESHOLD = 300 * 1024

function usePreviewImage(threadID: string, attachmentID: string, enabled: boolean, variant: AIBridgePreviewVariant) {
  const [preview, setPreview] = useState(emptyPreview)
  const [attempt, setAttempt] = useState(0)
  useEffect(() => {
    if (!enabled) { setPreview(emptyPreview); return }
    if (typeof URL.createObjectURL !== 'function') { setPreview({ ...emptyPreview, error: '暂时无法加载图片，请重试。' }); return }
    const abort = new AbortController()
    let url = ''
    setPreview({ ...emptyPreview, loading: true })
    const requestVariant = variant === 'display' ? 'display' : undefined
    void aiApi.previewBridgeAttachment(threadID, attachmentID, variant === 'original', abort.signal, requestVariant).then(blob => {
      if (abort.signal.aborted) return
      url = URL.createObjectURL(blob)
      setPreview({ src: url, loading: false, error: '' })
    }).catch(cause => {
      if (!abort.signal.aborted) setPreview({ ...emptyPreview, error: errorMessage(cause) })
    })
    // 私有图片只在当前消息组件内保留，切换账号、聊天或关闭原图都会释放对应 URL。
    return () => { abort.abort(); if (url) URL.revokeObjectURL(url) }
  }, [threadID, attachmentID, enabled, variant, attempt])
  return { ...preview, retry: () => setAttempt(current => current + 1), failed: () => setPreview({ ...emptyPreview, error: '暂时无法加载图片，请重试。' }) }
}

function useAttachmentDownload(threadID: string, value: AIBridgeAttachment) {
  const [downloading, setDownloading] = useState(false)
  const [percent, setPercent] = useState(0)
  const [error, setError] = useState('')
  const active = useRef<AbortController | null>(null)
  const revokeTimers = useRef<Array<{ timer: number; url: string }>>([])

  useEffect(() => () => {
    active.current?.abort()
    active.current = null
    for (const entry of revokeTimers.current) {
      window.clearTimeout(entry.timer)
      URL.revokeObjectURL(entry.url)
    }
    revokeTimers.current = []
  }, [threadID, value.id, value.sha256])

  function start() {
    if (downloading) return
    if (typeof URL.createObjectURL !== 'function') { setError('当前浏览器暂不支持保存文件。'); return }
    active.current?.abort()
    const abort = new AbortController()
    active.current = abort
    setDownloading(true); setPercent(0); setError('')
    void downloadBridgeAttachment(
      threadID,
      value,
      aiApi.downloadBridgeAttachmentChunk,
      abort.signal,
      (loaded, total) => { if (!abort.signal.aborted) setPercent(total > 0 ? Math.min(100, Math.round((loaded / total) * 100)) : 100) },
    ).then(blob => {
      if (abort.signal.aborted) return
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = value.name
      anchor.rel = 'noopener'
      document.body.append(anchor)
      anchor.click()
      anchor.remove()
      const timer = window.setTimeout(() => {
        URL.revokeObjectURL(url)
        revokeTimers.current = revokeTimers.current.filter(item => item.timer !== timer)
      }, 1000)
      revokeTimers.current.push({ timer, url })
    }).catch(cause => {
      if (!abort.signal.aborted) setError(errorMessage(cause))
    }).finally(() => {
      if (active.current === abort) { active.current = null; setDownloading(false) }
    })
  }

  function cancel() {
    active.current?.abort()
    active.current = null
    setDownloading(false)
  }

  return { downloading, percent, error, start, cancel }
}

function BridgeImage({ value, threadID, onLoad }: { value: AIBridgeAttachment; threadID: string; onLoad: () => void }) {
  const { t } = useI18n()
  const frame = useRef<HTMLElement>(null)
  const dialog = useRef<HTMLDialogElement>(null)
  const trigger = useRef<HTMLElement | null>(null)
  const [visible, setVisible] = useState(false)
  const [opened, setOpened] = useState(false)
  const [showOriginal, setShowOriginal] = useState(false)
  const preferDisplayFirst = value.size > BRIDGE_DISPLAY_PREVIEW_THRESHOLD
  const thumbnail = usePreviewImage(threadID, value.id, visible, 'thumb')
  const display = usePreviewImage(threadID, value.id, opened && preferDisplayFirst, 'display')
  const original = usePreviewImage(threadID, value.id, opened && (!preferDisplayFirst || showOriginal), 'original')
  const download = useAttachmentDownload(threadID, value)
  useEffect(() => {
    if (!frame.current || typeof IntersectionObserver === 'undefined') { setVisible(true); return }
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) { setVisible(true); observer.disconnect() }
    }, { root: frame.current.closest('.ai-messages'), rootMargin: '160px 0px' })
    observer.observe(frame.current)
    return () => observer.disconnect()
  }, [])
  function resetDialog() { download.cancel(); setShowOriginal(false); setOpened(false); restorePreviewFocus(dialog.current, trigger.current); trigger.current = null }
  function close() { download.cancel(); dialog.current?.close(); setShowOriginal(false); setOpened(false) }
  const activeSrc = original.src || display.src || thumbnail.src
  const activeFailed = original.src ? original.failed : display.src ? display.failed : thumbnail.failed
  const showingThumbnailPlaceholder = Boolean(!original.src && !display.src && thumbnail.src && (display.loading || original.loading))
  return <><figure ref={frame} className="ai-bridge-image">
    <button type="button" className="ai-bridge-thumbnail" aria-label={t('查看图片 {name}', { name: value.name })} aria-busy={thumbnail.loading} onClick={event => { trigger.current = event.currentTarget; setVisible(true); setShowOriginal(false); setOpened(true); dialog.current?.showModal() }}>
      {thumbnail.src ? <img src={thumbnail.src} alt={value.name} width="128" height="96" loading="lazy" onLoad={onLoad} onError={thumbnail.failed} /> : <span className="ai-bridge-image-placeholder"><UiIcon name="eye" size={23} /><small>{t(thumbnail.loading ? '正在加载图片…' : '图片')}</small></span>}
    </button>
    <figcaption>{value.name}{thumbnail.error && <><small className="ai-bridge-preview-error">{t(thumbnail.error)}</small><button type="button" className="ai-bridge-preview-retry" onClick={thumbnail.retry}>{t('重新加载图片')}</button></>}</figcaption>
  </figure>
    <dialog ref={dialog} className="ai-memory ai-image-preview ai-bridge-image-dialog" aria-label={t('查看图片 {name}', { name: value.name })} onClose={resetDialog} onCancel={resetDialog}>
      <header>
        <strong>{value.name}</strong>
        <div className="ai-bridge-dialog-actions">
          {preferDisplayFirst && !original.src && <button type="button" className="ai-tool-button ai-bridge-file-download ai-bridge-load-original" disabled={original.loading} onClick={() => setShowOriginal(true)}>
            {t(original.loading ? '正在加载原图…' : '查看原图 ({size})', { size: bridgeAttachmentSize(value.size) })}
          </button>}
          <button type="button" className="ai-tool-button ai-bridge-file-download" disabled={download.downloading} aria-label={t('下载文件 {name}', { name: value.name })} onClick={download.start}>
            {t(download.downloading ? '正在下载 {percent}%' : '下载原文件', { percent: download.percent })}
          </button>
          <button type="button" className="icon-button" aria-label={t('关闭图片')} onClick={close}><UiIcon name="close" size={18} /></button>
        </div>
      </header>
      {opened && <>
        {activeSrc && <img className={showingThumbnailPlaceholder ? 'ai-bridge-preview-upscaled' : undefined} src={activeSrc} alt={value.name} onError={activeFailed} />}
        {preferDisplayFirst && display.loading && !original.loading && <p className="small-help" role="status">{t('正在加载高清预览…')}</p>}
        {original.loading && <p className="small-help" role="status">{t(preferDisplayFirst ? '正在加载原图…' : '正在加载图片…')}</p>}
        {preferDisplayFirst && display.error && !original.src && <p className="small-help" role="alert">{t(display.error)} <button type="button" className="ai-tool-button" onClick={display.retry}>{t('重新加载图片')}</button> <button type="button" className="ai-tool-button" onClick={() => setShowOriginal(true)}>{t('直接查看原图')}</button></p>}
        {original.error && <p className="small-help" role="alert">{t(original.error)} <button type="button" className="ai-tool-button" onClick={original.retry}>{t('重新加载图片')}</button></p>}
        {download.error && <p className="small-help" role="alert">{t(download.error)} <button type="button" className="ai-tool-button" onClick={download.start}>{t('重新下载')}</button></p>}
      </>}
    </dialog>
  </>
}

function BridgeFile({ value, threadID }: { value: AIBridgeAttachment; threadID: string }) {
  const { t } = useI18n()
  const download = useAttachmentDownload(threadID, value)
  return <div className="ai-bridge-file">
    <UiIcon name="folder" size={22} />
    <span>
      {value.name}
      <small>{value.name.includes('.') ? value.name.split('.').pop()!.toUpperCase() : t('文件')} · {bridgeAttachmentSize(value.size)}</small>
      {download.error && <small className="ai-bridge-preview-error" role="alert">{t(download.error)}</small>}
    </span>
    <button type="button" className="ai-tool-button ai-bridge-file-download" disabled={download.downloading} aria-label={t('下载文件 {name}', { name: value.name })} onClick={download.start}>
      {t(download.downloading ? '正在下载 {percent}%' : download.error ? '重新下载' : '下载', { percent: download.percent })}
    </button>
  </div>
}

export default function AIBridgeMessageAttachments({ values, threadID, onLoad }: { values: AIBridgeAttachment[]; threadID: string; onLoad: () => void }) {
  return <div className="ai-message-attachments ai-bridge-message-attachments">{values.map(value => /^image\/(jpeg|png)$/.test(value.media_type)
    ? <BridgeImage key={`${threadID}:${value.id}:${value.sha256}`} value={value} threadID={threadID} onLoad={onLoad} />
    : <BridgeFile key={`${threadID}:${value.id}:${value.sha256}`} value={value} threadID={threadID} />)}</div>
}
