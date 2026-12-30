import { useLayoutEffect, useMemo, useRef, type ComponentProps, type ReactNode, type RefObject } from 'react'
import type { AIAttachment, AIMessage, AIModelOption } from '../api/ai'
import type useAIConversationStream from '../hooks/useAIConversationStream'
import type useAILatestButton from '../hooks/useAILatestButton'
import { useI18n } from '../i18n'
import { aiMessageLabel } from '../lib/aiModels'
import UiIcon from './UiIcon'
import StatePanel from './StatePanel'
import LoadingIndicator from './LoadingIndicator'
import AIAnswerStyleToggle from './AIAnswerStyleToggle'
import AIWorkspaceNavigation from './AIWorkspaceNavigation'
import AIMessageListItem from './AIMessageListItem'
import AIChatNavigator from './AIChatNavigator'
import AIImagePreviewDialog from './AIImagePreviewDialog'
import AIForkSourceDialog from './AIForkSourceDialog'

interface ViewState {
  ready: boolean; focusMode: boolean; readingMode: boolean; loading: boolean; loadError: string
  isMobile: boolean; isCompactMobile: boolean; chatTitle: string; originalMode: boolean; adminRole?: number
  used: number; dailyLimit: number; selected: string; importUnavailable: boolean; waiting: boolean; sending: boolean
  isSwitchingChat: boolean; error: string; importError: string; forkError: string
  visibleMessages?: AIMessage[]; privateKnowledge: boolean; localThreadID: string; modelOptions: AIModelOption[]
  retryDisabled: boolean; operationDisabled: boolean; webActionsAvailable: boolean; webRetryAvailable: boolean
  hasPendingWebReply: boolean; liveStream: ReturnType<typeof useAIConversationStream>
  activeHistoryID: string; sharedMode: boolean; showLatest: boolean; imagePreview: AIAttachment | null
}
interface ViewRefs {
  messagesPane: RefObject<HTMLDivElement | null>; messageContent: RefObject<HTMLDivElement | null>
  chatProgress: RefObject<HTMLDivElement | null>
  lastProgrammaticTop: RefObject<number | null>; historyDialog: RefObject<HTMLDialogElement | null>
}
interface ViewActions {
  load: () => Promise<void>; toggleFocus: () => void; toggleReading: () => void; remove: () => Promise<void>
  scrollMessages: () => void; attachmentLoaded: () => void; jumpToLatest: () => void; onManualScroll: () => void
  markUserScroll: ReturnType<typeof useAILatestButton>['markUserScroll']
  markScrollKey: ReturnType<typeof useAILatestButton>['markScrollKey']
  markScrollbarScroll: ReturnType<typeof useAILatestButton>['markScrollbarScroll']
  setImagePreview: (value: AIAttachment | null) => void; retryReply: (message: AIMessage) => Promise<void>
  beginEdit: (message: AIMessage) => void; messageAction: (id: string, action: 'withdraw' | 'stop') => Promise<void>
}
interface Props {
  state: ViewState; refs: ViewRefs; actions: ViewActions
  fork: ComponentProps<typeof AIForkSourceDialog>
  history: ReactNode; projectChat: ReactNode; bridgePanel: ReactNode; leadingMessages: ReactNode
  studyStatus: ReactNode; queueRecords: ReactNode; bridgeStatus: ReactNode; composer: ReactNode; resources: ReactNode
}

/** 工作台展示层统一工具栏、消息动作与目录；会话状态和发送编排由父层持有。 */
export default function AIWorkspaceView({ state, refs, actions, fork, history, projectChat, bridgePanel, leadingMessages, studyStatus, queueRecords, bridgeStatus, composer, resources }: Props) {
  const { t, locale } = useI18n()
  const navigationSlot = useRef<HTMLDivElement>(null)
  const bottom = useRef<HTMLDivElement>(null)
  const { ready, focusMode, readingMode, loading, loadError, isMobile, isCompactMobile, chatTitle, originalMode, adminRole,
    used, dailyLimit, selected, importUnavailable, waiting, sending, isSwitchingChat, error, importError, forkError,
    visibleMessages, privateKnowledge, localThreadID, modelOptions, retryDisabled, operationDisabled,
    webActionsAvailable, webRetryAvailable, hasPendingWebReply, liveStream, activeHistoryID, sharedMode, showLatest, imagePreview } = state
  const { messagesPane, messageContent, chatProgress, lastProgrammaticTop, historyDialog } = refs
  const { load, toggleFocus, toggleReading, remove, scrollMessages, jumpToLatest, onManualScroll,
    markUserScroll, markScrollKey, markScrollbarScroll, setImagePreview } = actions
  const latestActions = useRef(actions)
  useLayoutEffect(() => { latestActions.current = actions }, [actions])
  const scopeKey = selected || activeHistoryID || (sharedMode ? 'shared' : 'new')
  const contentReady = !isSwitchingChat && Boolean(visibleMessages?.length)
  const revealState = useRef({ scopeKey, ready: false })
  const revealAnimation = useRef<Animation | null>(null)
  useLayoutEffect(() => {
    const previous = revealState.current
    revealState.current = { scopeKey, ready: contentReady }
    if (!contentReady) {
      revealAnimation.current?.cancel()
      revealAnimation.current = null
      return
    }
    if (previous.ready && previous.scopeKey === scopeKey) return
    const node = messageContent.current
    if (!node || typeof node.animate !== 'function' || window.matchMedia?.('(prefers-reduced-motion: reduce)').matches) return
    revealAnimation.current?.cancel()
    revealAnimation.current = node.animate(
      [{ opacity: .68 }, { opacity: 1 }],
      { duration: 280, easing: 'cubic-bezier(.22, 1, .36, 1)' },
    )
  }, [scopeKey, contentReady, messageContent])
  // 消息快照、流式、语言、模型与门禁变化才重建消息；输入/窗口变化复用现有节点。
  const labelsKey = visibleMessages?.map(message => {
    const streamModel = message.role === 'assistant' && message.status === 'pending' && liveStream?.conversationId === selected ? liveStream.modelKey : undefined
    return aiMessageLabel(streamModel ? { ...message, model_key: streamModel } : message, modelOptions, t)
  }).join('\0') || ''
  const messageItems = useMemo(() => visibleMessages?.map((message, messageIndex) => {
    const activeStream = message.role === 'assistant' && message.status === 'pending' && liveStream && liveStream.conversationId === selected ? liveStream : null
    const displayMessage = activeStream?.modelKey ? { ...message, model_key: activeStream.modelKey } : message
    let precedingUser: AIMessage | null = null
    if (message.role === 'assistant') {
      for (let i = messageIndex - 1; i >= 0; i -= 1) {
        const candidate = visibleMessages[i]
        if (candidate?.role === 'user') { precedingUser = candidate; break }
      }
    }
    const canRetryWeb = Boolean(
      message.role === 'assistant' && message.status !== 'pending' && precedingUser &&
      (precedingUser.content.trim() || precedingUser.attachments?.length) &&
      webRetryAvailable,
    )
    return <AIMessageListItem
      key={message.role === 'user' && message.client_request_id ? `bridge-user-${message.client_request_id}` : message.id}
      message={message}
      activeStream={activeStream}
      label={aiMessageLabel(displayMessage, modelOptions, t)}
      privateKnowledge={privateKnowledge}
      localThreadID={localThreadID}
      canRetry={canRetryWeb}
      retryDisabled={retryDisabled}
      onPreviewImage={value => latestActions.current.setImagePreview(value)}
      onAttachmentLoad={() => latestActions.current.attachmentLoaded()}
      onRetry={precedingUser ? () => { void latestActions.current.retryReply(precedingUser!) } : undefined}
      onEdit={webActionsAvailable && message.role === 'user' ? () => latestActions.current.beginEdit(message) : undefined}
      onWithdraw={webActionsAvailable && message.role === 'user' && visibleMessages[messageIndex + 1]?.status === 'pending' ? () => { void latestActions.current.messageAction(message.id, 'withdraw') } : undefined}
      onStop={webActionsAvailable && message.role === 'assistant' && message.status === 'pending' ? () => { void latestActions.current.messageAction(message.id, 'stop') } : undefined}
      operationDisabled={operationDisabled}
    />
              }), [visibleMessages, liveStream, selected, locale, labelsKey,
    privateKnowledge, localThreadID, retryDisabled, operationDisabled, webActionsAvailable, webRetryAvailable, t])
  return <section className="ai-page container workspace-page" data-focus={focusMode ? 'true' : undefined} data-reading={readingMode ? 'true' : undefined} aria-labelledby="ai-title">
    <header className="ai-heading workspace-heading">
      <div className="ai-heading-title"><p className="eyebrow">YOUR WORKSPACE</p><h1 id="ai-title">{t('AI 助手')}<span className="accent-dot">.</span></h1></div>
    </header>
    <AIForkSourceDialog {...fork} />
      {loading ? <StatePanel kind="loading" title={t('正在读取对话…')} /> : loadError ? <StatePanel kind="error" message={loadError} onRetry={() => { void load() }} /> : ready && <>
        <div className="ai-layout">
          <aside className="ai-sidebar">{history}</aside>
          {projectChat ? projectChat : <div className="ai-chat">
            <div className={`ai-chat-toolbar ai-chat-toolbar-web${isCompactMobile ? ' ai-chat-toolbar-compact' : ''}`}>
              {isMobile && <button type="button" className="icon-button ai-mobile-history-trigger" aria-label={t('历史对话')} data-tooltip={t('历史对话')} aria-haspopup="dialog" onClick={() => historyDialog.current?.showModal()}><UiIcon name="clock" size={18} /></button>}
              <h2 className="sr-only">{chatTitle}</h2><AIWorkspaceNavigation title={chatTitle} />
              {!originalMode && adminRole === 1 && <span className="ai-quota" data-tooltip={t('今日已用 {used} 次，剩余 {remaining} 次', { used: used, remaining: Math.max(0, dailyLimit - used) })}>{t('今日已用 {used} / {limit}', { used: used, limit: dailyLimit })}</span>}
              <div ref={navigationSlot} className="ai-chat-navigation-slot" />
              {!isCompactMobile && <AIAnswerStyleToggle />}
              {isMobile && bridgePanel}
              <button type="button" className="ai-tool-button ai-reading-toggle" aria-label={t(readingMode ? '继续提问' : '专注阅读')} data-tooltip={t(readingMode ? '继续提问' : '专注阅读')} aria-pressed={readingMode} aria-controls="ai-composer" onClick={toggleReading}><UiIcon name="book" size={16} /></button>
              <button type="button" className="icon-button ai-focus-toggle" aria-label={t(focusMode ? '退出专注' : '进入专注')} data-tooltip={t(focusMode ? '退出专注' : '进入专注')} onClick={toggleFocus}><svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="1.5"><path d="M4 8V4h4m8 0h4v4M4 16v4h4m8 0h4v-4" /></svg></button>
              <details className="ai-workspace-tools"><summary aria-label={t('会话控制')} data-tooltip={t('会话控制')}>⋯</summary><div className="ai-workspace-tools-menu">
                {isMobile && <button type="button" className="ai-tool-button" onClick={event => { event.currentTarget.closest('details')?.removeAttribute('open'); toggleFocus() }}>{t(focusMode ? '退出专注' : '进入专注')}</button>}
                {isCompactMobile && <AIAnswerStyleToggle inMenu />}
                {!isMobile && bridgePanel}
                {selected && !originalMode && !importUnavailable && <button type="button" className="ai-tool-button" aria-label={t('删除对话')} disabled={waiting || sending} onClick={() => { void remove() }}><UiIcon name="trash" size={16} />{t('删除对话')}</button>}
              </div></details>
            </div>
            {studyStatus}
            <div className="ai-message-area"><div ref={chatProgress} className="ai-chat-progress" hidden aria-hidden="true" />{isSwitchingChat && !!visibleMessages?.length && !error && !importError && !forkError && <div className="ai-switch-bar" role="status"><LoadingIndicator label={t('正在切换对话…')} /></div>}<div ref={messagesPane} className="ai-messages" tabIndex={0} aria-label={t('聊天记录')} onScroll={scrollMessages} onWheel={markUserScroll} onTouchMove={markUserScroll} onKeyDown={markScrollKey} onPointerDown={markScrollbarScroll} onPointerMove={markScrollbarScroll} aria-live="polite" aria-relevant="additions text"><div ref={messageContent} className="ai-message-content" data-switching={isSwitchingChat && !error && !importError && !forkError ? 'true' : undefined} data-ready={contentReady ? 'true' : undefined}>
              {leadingMessages}
              {messageItems}{!importUnavailable && queueRecords}<div ref={bottom} />
            </div></div><AIChatNavigator
              paneRef={messagesPane}
              contentRef={messageContent}
              mobileToolbarRef={navigationSlot}
              programmaticTopRef={lastProgrammaticTop}
              contentKey={`${scopeKey}:${isSwitchingChat ? 'sw' : 'ok'}:${visibleMessages?.map(m => `${m.id}:${m.status}:${m.content.length}`).join('|') || ''}:${liveStream?.content.length || 0}`}
              scopeKey={scopeKey} contentReady={!isSwitchingChat}
              streaming={Boolean(hasPendingWebReply && liveStream?.content)}
              showLatest={showLatest}
              onJumpLatest={jumpToLatest}
              onManualScroll={onManualScroll}
            /></div>
            {bridgeStatus}
            {composer}
          </div>}
        </div>
        <dialog ref={historyDialog} className="ai-history-dialog" aria-label={t('历史对话')}><button type="button" className="icon-button ai-dialog-close" aria-label={t('关闭历史对话')} onClick={() => historyDialog.current?.close()}><UiIcon name="close" size={18} /></button>{history}</dialog>
        <AIImagePreviewDialog value={imagePreview} onClose={() => setImagePreview(null)} />
        {resources}
      </>}
  </section>
}
