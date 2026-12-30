import { useRef, type Dispatch, type FormEvent, type ReactNode, type RefObject, type SetStateAction } from 'react'
import { useI18n } from '../i18n'
import type useAIAttachmentComposer from '../hooks/useAIAttachmentComposer'
import { AI_FILE_ACCEPT, attachmentImage } from '../lib/aiAttachments'
import UiIcon from './UiIcon'
import AIAttachmentMenu from './AIAttachmentMenu'
import AIBridgeAttachmentDraft from './AIBridgeAttachmentDraft'
import AIActionHint from './AIActionHint'
import AITransientNotice from './AITransientNotice'

type AttachmentComposer = ReturnType<typeof useAIAttachmentComposer>
interface Props {
  attachmentComposer: AttachmentComposer
  readingMode: boolean
  sending: boolean
  waiting: boolean
  importBusy: boolean
  importUnavailable: boolean
  originalMode: boolean
  bridgeFilesEnabled: boolean
  bridgeFileHint: string
  bridgeFilesWaiting: boolean
  bridgeUploading: boolean
  composerFeedback: string
  composerStatusText: string
  composerFallbackLabel: string
  editingId: string
  cancelEdit: () => void
  input: string
  setInput: Dispatch<SetStateAction<string>>
  importSelected: string
  localThreadID: string
  questionField: RefObject<HTMLTextAreaElement | null>
  onSubmit: (event: FormEvent) => void
  onContinueImport: () => void
  onOpenResources: () => void
  setFreshError: (message: string) => void
  setImagePreview: Dispatch<SetStateAction<import('../api/ai').AIAttachment | null>>
  showProjectToggle: boolean
  modelPicker: ReactNode
  modelBusy: boolean
  sendDisabled: boolean
  error: string
  errorKey: string
}

/** 输入 DOM 始终保留，阅读切换、附件预览和失败提示不会重建未发送草稿。 */
export default function AIWorkspaceComposer({
  attachmentComposer, readingMode, sending, waiting, importBusy, importUnavailable, originalMode,
  bridgeFilesEnabled, bridgeFileHint, bridgeFilesWaiting, bridgeUploading, composerFeedback,
  composerStatusText, composerFallbackLabel, editingId, cancelEdit, input, setInput, importSelected,
  localThreadID, questionField, onSubmit, onContinueImport, onOpenResources, setFreshError,
  setImagePreview, showProjectToggle, modelPicker, modelBusy, sendDisabled, error, errorKey,
}: Props) {
  const { t } = useI18n()
  const composing = useRef(false)
  const { attachments, setAttachments, bridgeAttachments, setBridgeAttachments, pasteNoticeNames,
    attachmentBusy, attachmentLock, attachmentFile, cameraFile, attachmentMenu, addAttachments,
    handleQuestionPaste, selectFiles } = attachmentComposer
  const hasComposerToggles = showProjectToggle
  return <form id="ai-composer" className="ai-composer" hidden={readingMode} onSubmit={onSubmit} aria-busy={sending || waiting}>
              {(composerFeedback || editingId) && <div className="ai-composer-feedback" role="status"><span>{t(editingId ? '重新编辑为新提问，原记录保留。' : composerFeedback)}</span>{editingId && <button type="button" className="ai-tool-button" disabled={sending} onClick={cancelEdit}>{t('取消编辑')}</button>}</div>}
              <div className="ai-input-box"><label className="sr-only" htmlFor="ai-question">{t('向 AI 提问')}</label>
                <input ref={attachmentFile} type="file" multiple accept={originalMode ? undefined : AI_FILE_ACCEPT} hidden aria-label={t('选择附件')} onChange={event => { void addAttachments(event.target.files) }} />
                <input ref={cameraFile} type="file" accept="image/*" capture="environment" hidden aria-label={t('拍照提问')} onChange={event => { void addAttachments(event.target.files) }} />
                {!!attachments.length && <div className="ai-attachment-drafts" aria-label={t('待发送附件')}>{attachments.map((a, index) => <div className="ai-attachment-draft" key={index}>{attachmentImage(a) ? <button type="button" className="ai-attachment-preview" aria-label={t('查看图片 {name}', { name: a.name })} onClick={() => setImagePreview(a)}><img src={attachmentImage(a)} alt={a.name} /></button> : <UiIcon name="code" size={23} />}<span data-tooltip={a.name}>{a.name}<small>{t(a.media_type === 'text/plain' ? '文字文件' : '图片')}</small></span><button type="button" aria-label={t('移除附件 {name}', { name: a.name })} disabled={sending || waiting || attachmentBusy} onClick={() => setAttachments(current => current.filter((_, i) => i !== index))}><UiIcon name="close" size={14} /></button></div>)}</div>}
                {!!bridgeAttachments.length && <div className="ai-attachment-drafts" aria-label={t('待发送附件')}>{bridgeAttachments.map(value => <AIBridgeAttachmentDraft key={value.id} value={value} disabled={sending || waiting || attachmentBusy} onRemove={() => { if (!sending && !waiting && !importBusy && !attachmentLock.current) setBridgeAttachments(current => current.filter(draft => draft.id !== value.id)) }} />)}</div>}
                <div className="ai-input-row"><span className="ai-input-prompt" aria-hidden="true">&gt;</span><textarea ref={questionField} id="ai-question" value={input} rows={1} maxLength={8000} placeholder={t(importSelected ? '接着这段对话提问…' : '输入问题…')} disabled={sending} onChange={event => setInput(event.target.value)} onPaste={handleQuestionPaste} onCompositionStart={() => { composing.current = true }} onCompositionEnd={() => { composing.current = false }} onKeyDown={event => { if (event.key === 'Enter' && !event.shiftKey && !composing.current && !event.nativeEvent.isComposing && event.keyCode !== 229) { event.preventDefault(); event.currentTarget.form?.requestSubmit() } }} /></div>
                <div className="ai-input-actions" data-has-toggles={hasComposerToggles ? 'true' : undefined}>
                  <AIAttachmentMenu menuRef={attachmentMenu} label={t('添加附件')} disabled={importUnavailable || sending || waiting || importBusy || attachmentBusy || attachmentLock.current} onDisabled={() => { if (!importUnavailable) setFreshError(t(attachmentBusy || attachmentLock.current ? '正在处理附件…' : importBusy ? '正在读取对话…' : '正在回答…')) }}>
                    {originalMode && !bridgeFilesEnabled ? <>
                      <small>{t(bridgeFileHint)}</small>
                      <small>{t('网页副本由网站模型回答，不会同步到 Codex 原聊天。')}</small>
                      <button type="button" disabled={sending || waiting || importBusy || attachmentBusy} onClick={() => { if (attachmentMenu.current) attachmentMenu.current.open = false; onContinueImport() }}><UiIcon name="comment" size={16} />{t('切换到网页副本')}</button>
                    </> : <><button type="button" onClick={() => selectFiles()}><UiIcon name="folder" size={16} />{t('照片或文件')}</button><button type="button" onClick={() => selectFiles(true)}><UiIcon name="eye" size={16} />{t('拍照提问')}</button><small>{t(originalMode ? '图片、文档与代码 · 最多 3 个，每个 5 MB' : '图片、PDF、Word、Excel、文字与代码 · 最多 3 个')}</small>{!originalMode && <small>{t('文档在本机提取原文后发送，扫描件请用截图。')}</small>}</>}
                  </AIAttachmentMenu>
                  {hasComposerToggles && <div className="ai-input-toggles">
                    {showProjectToggle && <button type="button" className="ai-composer-toggle ai-project-toggle" aria-haspopup="dialog" aria-controls="ai-resources-dialog" data-tooltip={t('查看资料不会改变当前会话、草稿或阅读位置。')} onClick={onOpenResources}><UiIcon name="folder" size={14} /><span>{t('项目资料')}</span></button>}
                  </div>}
                  <div className="ai-input-submit" data-model-busy={modelBusy ? 'true' : undefined}>
                    {composerStatusText || !modelPicker ? <span className="ai-input-status" role={composerStatusText ? 'status' : undefined}>{composerStatusText || composerFallbackLabel}</span> : <>{modelPicker}{modelBusy && <span className="ai-input-status ai-model-saving" role="status">{t('正在保存模型选择…')}</span>}</>}
                    <AIActionHint label={t(bridgeUploading ? '正在上传附件…' : sending || waiting ? '正在回答…' : '发送')}><button type="submit" className="ai-send" aria-label={t(bridgeUploading ? '正在上传附件…' : sending || waiting ? '正在回答…' : '发送')} disabled={sendDisabled}><UiIcon name="up" size={19} /></button></AIActionHint>
                  </div>
                </div>
              </div>
              <p className="ai-composer-hint ai-composer-shortcut" role={modelBusy ? 'status' : undefined}>{modelBusy ? t('正在保存模型选择…') : t('回车发送，Shift + 回车换行。')}</p>
              {(() => {
                const activeNames = pasteNoticeNames.filter(name => originalMode ? bridgeAttachments.some(draft => draft.file.name === name) : attachments.some(item => item.name === name))
                return activeNames.length > 0 && !error ? <p className="ai-composer-hint" role="status">{t('粘贴内容超过 4000 字，已自动封装为附件 {name}。', { name: activeNames.join(', ') })}</p> : null
              })()}
              {!!attachments.length && <p className="ai-composer-hint">{t('附件随对话保存，并发送给模型服务。')}</p>}
              {localThreadID && <p className="ai-composer-hint">{t(originalMode ? bridgeFilesWaiting ? '原文件随消息发送到电脑；电脑离线时会排队等待。' : '电脑在线可操作项目；离线 API 只回答，不会修改电脑文件。' : '网页副本由网站模型回答，不会同步到 Codex 原聊天。')}</p>}
              {error && <AITransientNotice key={errorKey} message={error} />}
            </form>
}
