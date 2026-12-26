import '../i18n/aiWorkspace'
import type { AIAttachment, AIMessage } from '../api/ai'
import type { LiveAIStreamState } from '../hooks/useAIConversationStream'
import { useI18n } from '../i18n'
import { renderAIAnswer } from '../lib/aiAnswer'
import { attachmentImage } from '../lib/aiAttachments'
import { isKnownFailure } from '../lib/aiFailures'
import AIBridgeMessageAttachments from './AIBridgeMessageAttachments'
import AIMessageActions from './AIMessageActions'
import UiIcon from './UiIcon'

interface Props {
  message: AIMessage
  activeStream: LiveAIStreamState | null
  label: string
  privateKnowledge: boolean
  localThreadID: string
  canRetry: boolean
  retryDisabled: boolean
  onPreviewImage: (attachment: AIAttachment) => void
  onAttachmentLoad: () => void
  onRetry?: () => void
  onEdit?: () => void
  onWithdraw?: () => void
  onStop?: () => void
  operationDisabled?: boolean
}

export default function AIMessageListItem({
  message,
  activeStream,
  label,
  privateKnowledge,
  localThreadID,
  canRetry,
  retryDisabled,
  onPreviewImage,
  onAttachmentLoad,
  onRetry,
  onEdit,
  onWithdraw,
  onStop,
  operationDisabled = false,
}: Props) {
  const { t } = useI18n()
  return <article className={`ai-message ai-message-${message.role}`}>
    <span className="ai-message-label">{message.role === 'assistant' && <span className="ai-author-mark" aria-hidden="true">Y.</span>}{label}</span>
    {!!message.attachments?.length && <div className="ai-message-attachments">
      {message.attachments.map((a, index) => attachmentImage(a)
        ? <figure key={index}><button type="button" aria-label={t('查看图片 {name}', { name: a.name })} onClick={() => onPreviewImage(a)}><img src={attachmentImage(a)} alt={a.name} loading="lazy" onLoad={onAttachmentLoad} /></button><figcaption>{a.name}</figcaption></figure>
        : <details className="ai-text-attachment" key={index}><summary><UiIcon name="code" size={15} />{a.name}</summary><pre>{a.data}</pre></details>)}
    </div>}
    {message.status === 'pending'
      ? (activeStream?.content
          ? <div className="reading-content ai-answer ai-answer-streaming" dangerouslySetInnerHTML={{ __html: renderAIAnswer(activeStream.content) }} />
          : <p className="ai-waiting" role="status">{t(activeStream?.status || (privateKnowledge ? '正在结合资料回答，离开页面后仍会继续…' : '正在回答，离开页面后仍会继续…'))}</p>)
      : message.role === 'user' || message.status === 'failed'
        ? <p className={message.status === 'failed' ? 'form-error' : ''}>{isKnownFailure(message) ? t(message.content) : message.content}</p>
        : <div className="reading-content ai-answer" dangerouslySetInnerHTML={{ __html: renderAIAnswer(message.content) }} />}
    {!!message.bridge_attachments?.length && localThreadID && <AIBridgeMessageAttachments values={message.bridge_attachments} threadID={localThreadID} onLoad={onAttachmentLoad} />}
    {!!message.sources?.length && <details className="ai-sources">
      <summary>{t('参考了 {count} 段资料', { count: message.sources.length })}</summary>
      {message.sources.map((source, index) => {
        const isWeb = /^https?:\/\//i.test(source.path)
        return <details key={index}><summary>{isWeb ? <a href={source.path} target="_blank" rel="noopener noreferrer">{source.path}</a> : `${source.path}:${source.line}`}<span>{t(isWeb ? '检索于' : '资料更新于')} {new Date(source.updated_at).toLocaleString()}</span></summary><pre>{source.excerpt}</pre></details>
      })}
    </details>}
    {(onEdit || onWithdraw || onStop) && <div className="ai-message-operation">
      {onEdit && <button type="button" className="ai-tool-button" disabled={operationDisabled} onClick={onEdit}>{t('重新编辑')}</button>}
      {onWithdraw && <button type="button" className="ai-tool-button" disabled={operationDisabled} onClick={onWithdraw}>{t('撤回未开始提问')}</button>}
      {onStop && <button type="button" className="ai-tool-button" disabled={operationDisabled} data-tooltip={t('操作不会自动回滚已执行的命令。')} onClick={onStop}>{t('停止本次回复')}</button>}
    </div>}
    {message.role === 'assistant' && message.status !== 'pending' && (
      <AIMessageActions
        copyText={message.status === 'failed' ? '' : message.content}
        onRetry={canRetry ? onRetry : undefined}
        retryDisabled={retryDisabled}
      />
    )}
  </article>
}
