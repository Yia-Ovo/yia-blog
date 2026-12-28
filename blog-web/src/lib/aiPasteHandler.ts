import type { ClipboardEvent, Dispatch, SetStateAction } from 'react'
import type { AIAttachment } from '../api/ai'
import { errorMessage } from '../api/http'
import { AI_PASTE_FILE_THRESHOLD, createPastedTextFile, preparePastedTextAttachments } from './aiAttachments'
import { prepareBridgeAttachment, type AIBridgeAttachmentDraft } from './aiBridgeAttachments'
import { clipboardFiles } from './aiInteraction'

interface Options {
  attachments: AIAttachment[]
  bridgeAttachments: AIBridgeAttachmentDraft[]
  importUnavailable: boolean
  originalMode: boolean
  bridgeFilesEnabled: boolean
  bridgeFileHint: string
  blockedMessage: string
  t: (message: string) => string
  onFiles: (files: File[]) => Promise<void>
  setAttachments: Dispatch<SetStateAction<AIAttachment[]>>
  setBridgeAttachments: Dispatch<SetStateAction<AIBridgeAttachmentDraft[]>>
  setError: (message: string) => void
  setPasteNoticeNames: (names: string[]) => void
}

/** 粘贴文件与长文字共用附件草稿，普通文字仍交由浏览器粘贴。 */
export function createAIPasteHandler(options: Options) {
  return (event: ClipboardEvent<HTMLTextAreaElement>) => {
    const files = clipboardFiles(event.clipboardData)
    if (files.length) {
      event.preventDefault()
      if (!options.importUnavailable && !options.blockedMessage) void options.onFiles(files)
      else if (options.blockedMessage) {
        options.setPasteNoticeNames([])
        options.setError(options.t(options.blockedMessage))
      }
      return
    }
    const pasted = event.clipboardData?.getData('text/plain') || ''
    if (!pasted) return
    const normalized = pasted.replace(/\r\n?/g, '\n')
    if ([...normalized].length <= AI_PASTE_FILE_THRESHOLD || !normalized.trim()) return
    event.preventDefault()
    if (options.importUnavailable) return
    if (options.blockedMessage) {
      options.setPasteNoticeNames([])
      options.setError(options.t(options.blockedMessage))
      return
    }
    if (options.originalMode) {
      if (!options.bridgeFilesEnabled) { options.setPasteNoticeNames([]); options.setError(options.t(options.bridgeFileHint)); return }
      if (options.bridgeAttachments.length >= 3) { options.setPasteNoticeNames([]); options.setError(options.t('每次最多添加 3 个附件。')); return }
      try {
        const file = createPastedTextFile(normalized, options.bridgeAttachments.map(value => value.file.name))
        const draft = prepareBridgeAttachment(file)
        options.setBridgeAttachments(current => current.length < 3 ? [...current, draft] : current)
        options.setError('')
        options.setPasteNoticeNames([file.name])
      } catch (cause) { options.setPasteNoticeNames([]); options.setError(options.t(errorMessage(cause))) }
      return
    }
    try {
      const created = preparePastedTextAttachments(normalized, options.attachments)
      options.setAttachments(current => current.length + created.length <= 3 ? [...current, ...created] : current)
      options.setError('')
      options.setPasteNoticeNames(created.map(item => item.name))
    } catch (cause) { options.setPasteNoticeNames([]); options.setError(options.t(errorMessage(cause))) }
  }
}
