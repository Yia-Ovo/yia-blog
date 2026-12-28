import { useEffect, useRef, useState, type RefObject } from 'react'
import type { AIAttachment } from '../api/ai'
import type { AIWorkspaceDraft } from '../components/AIWorkspaceLayoutContext'
import { errorMessage } from '../api/http'
import { useI18n } from '../i18n'
import { prepareAttachment } from '../lib/aiAttachments'
import { prepareBridgeAttachment, type AIBridgeAttachmentDraft as BridgeFileDraft } from '../lib/aiBridgeAttachments'
import { createAIPasteHandler } from '../lib/aiPasteHandler'

interface Options {
  restored: AIWorkspaceDraft | null
  selected: string
  localThreadID: string
  originalMode: boolean
  sharedMode: boolean
  importUnavailable: boolean
  bridgeFilesEnabled: boolean
  bridgeFileHint: string
  sending: boolean
  waiting: boolean
  importBusy: boolean
  alive: RefObject<boolean>
  setError: (message: string) => void
}

/** 附件准备独立于页面：保留原文和主动重复添加，卸载或切换目标时取消读取。 */
export default function useAIAttachmentComposer({ restored, selected, localThreadID, originalMode, sharedMode, importUnavailable, bridgeFilesEnabled, bridgeFileHint, sending, waiting, importBusy, alive, setError }: Options) {
  const { t } = useI18n()
  const [attachments, setAttachments] = useState<AIAttachment[]>(restored?.attachments ?? [])
  const [bridgeAttachments, setBridgeAttachments] = useState<BridgeFileDraft[]>(restored?.bridgeAttachments ?? [])
  const [pasteNoticeNames, setPasteNoticeNames] = useState<string[]>([])
  const [attachmentBusy, setAttachmentBusy] = useState(false)
  const attachmentLock = useRef(false)
  const attachmentRead = useRef<AbortController | null>(null)
  const attachmentFile = useRef<HTMLInputElement>(null)
  const cameraFile = useRef<HTMLInputElement>(null)
  const attachmentMenu = useRef<HTMLDetailsElement>(null)
  useEffect(() => () => { attachmentRead.current?.abort() }, [selected, localThreadID, originalMode, sharedMode])

  async function addAttachments(files: FileList | File[] | null) {
    if (importUnavailable) return
    if (originalMode && !bridgeFilesEnabled) { setError(t(bridgeFileHint)); return }
    if (!files?.length || sending || waiting || importBusy || attachmentLock.current) return
    if (originalMode) {
      if (bridgeAttachments.length + files.length > 3) { setError(t('每次最多添加 3 个附件。')); return }
      const prepared: BridgeFileDraft[] = [], failures: string[] = []
      for (const file of Array.from(files)) {
        try { prepared.push(prepareBridgeAttachment(file)) }
        catch (cause) { failures.push(t('文件“{name}”未添加：{reason}', { name: file.name, reason: t(errorMessage(cause)) })) }
      }
      if (prepared.length) setBridgeAttachments(current => current.length + prepared.length <= 3 ? [...current, ...prepared] : current)
      setError(failures.join('\n'))
      return
    }
    if (attachments.length + files.length > 3) { setError(t('每次最多添加 3 个附件。')); return }
    const abort = new AbortController()
    attachmentRead.current = abort
    attachmentLock.current = true; setAttachmentBusy(true); setError('')
    try {
      const prepared: AIAttachment[] = [], failures: string[] = []
      for (const file of Array.from(files)) {
        if (abort.signal.aborted) return
        try { prepared.push(await prepareAttachment(file, abort.signal)) }
        catch (cause) {
          if (abort.signal.aborted) return
          failures.push(t('文件“{name}”未添加：{reason}', { name: file.name, reason: t(errorMessage(cause)) }))
        }
      }
      if (!alive.current || abort.signal.aborted) return
      const next = [...attachments, ...prepared]
      if (next.filter(a => a.media_type === 'text/plain').reduce((total, a) => total + [...a.data].length, 0) > 12000) throw new Error('本次文字附件合计最多 12000 字。')
      if (prepared.length) setAttachments(next)
      setError(failures.join('\n'))
    } catch (cause) { if (alive.current && !abort.signal.aborted) setError(t(errorMessage(cause))) }
    finally {
      if (attachmentRead.current === abort) {
        attachmentRead.current = null
        attachmentLock.current = false
        if (alive.current) setAttachmentBusy(false)
      }
    }
  }

  const handleQuestionPaste = createAIPasteHandler({
    attachments, bridgeAttachments, importUnavailable, originalMode, bridgeFilesEnabled, bridgeFileHint, t,
    blockedMessage: attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : sending || waiting ? '正在回答…' : '',
    onFiles: addAttachments, setAttachments, setBridgeAttachments, setError, setPasteNoticeNames,
  })

  function selectFiles(camera = false) {
    if (attachmentMenu.current) attachmentMenu.current.open = false
    if (importUnavailable) return
    if (sending || waiting || importBusy || attachmentBusy || attachmentLock.current) { setError(t(attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : '正在回答…')); return }
    if (originalMode && !bridgeFilesEnabled) { setError(t(bridgeFileHint)); return }
    const picker = camera ? cameraFile.current : attachmentFile.current
    if (picker) { picker.value = ''; picker.click() }
  }

  return { attachments, setAttachments, bridgeAttachments, setBridgeAttachments, pasteNoticeNames, setPasteNoticeNames, attachmentBusy, attachmentLock, attachmentFile, cameraFile, attachmentMenu, addAttachments, handleQuestionPaste, selectFiles }
}
