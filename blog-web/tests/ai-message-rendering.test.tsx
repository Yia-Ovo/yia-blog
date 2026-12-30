import '../src/i18n/ai'
import { useRef, useState, type ComponentProps } from 'react'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import AIMessageListItem from '../src/components/AIMessageListItem'
import AIWorkspaceView from '../src/components/AIWorkspaceView'
import { setLocale, t } from '../src/i18n'
import * as aiAnswer from '../src/lib/aiAnswer'
import * as aiModels from '../src/lib/aiModels'

const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard')
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  if (originalClipboard) Object.defineProperty(navigator, 'clipboard', originalClipboard)
  else Reflect.deleteProperty(navigator, 'clipboard')
  setLocale('zh-CN')
})

it('reuses unchanged answer rendering while updating controls, streaming state and original copied text', async () => {
  setLocale('zh-CN')
  const renderAnswer = vi.spyOn(aiAnswer, 'renderAIAnswer')
  const writeText = vi.fn(async (_text: string) => {})
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
  const original = '**原文题目**\nA. 250'
  const initialRetry = vi.fn()
  const nextRetry = vi.fn()
  const props: ComponentProps<typeof AIMessageListItem> = {
    message: { id: 'answer-1', role: 'assistant', content: original, status: 'completed', create_at: '2026-12-27T00:00:00Z', sources: [] },
    activeStream: null, label: 'Sol', privateKnowledge: false, localThreadID: '', canRetry: true, retryDisabled: false,
    onPreviewImage: vi.fn(), onAttachmentLoad: vi.fn(), onRetry: initialRetry,
  }
  const { container, rerender } = render(<AIMessageListItem {...props} />)
  expect(renderAnswer).toHaveBeenCalledTimes(1)
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('原文题目')

  const unrelatedStream = { conversationId: 'another-chat', requestId: 'another-request', content: '另一条流式回答', connected: true }
  rerender(<AIMessageListItem {...props} message={{ ...props.message }} activeStream={unrelatedStream} label="Neon" retryDisabled onRetry={nextRetry} operationDisabled />)
  expect(renderAnswer).toHaveBeenCalledTimes(1)
  expect(container.querySelector('.ai-message-label')?.textContent).toContain('Neon')
  expect((screen.getByRole('button', { name: '重试回答' }) as HTMLButtonElement).disabled).toBe(true)
  rerender(<AIMessageListItem {...props} activeStream={{ ...unrelatedStream, content: '另一条回答继续增长' }} onRetry={nextRetry} />)
  fireEvent.click(screen.getByRole('button', { name: '重试回答' }))
  expect(nextRetry).toHaveBeenCalledTimes(1)
  expect(initialRetry).not.toHaveBeenCalled()
  expect(renderAnswer).toHaveBeenCalledTimes(1)

  await act(async () => setLocale('en'))
  expect(screen.getByRole('button', { name: 'Copy reply' })).toBeTruthy()
  expect(renderAnswer).toHaveBeenCalledTimes(1)
  await act(async () => setLocale('zh-CN'))

  const changed = '**修改题目**\nA. 250'
  rerender(<AIMessageListItem {...props} message={{ ...props.message, content: changed }} />)
  expect(renderAnswer).toHaveBeenCalledTimes(2)
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('修改题目')

  const pendingMessage = { ...props.message, status: 'pending' as const, content: '' }
  const activeStream = { conversationId: 'this-chat', requestId: 'this-request', content: changed, connected: true }
  rerender(<AIMessageListItem {...props} message={pendingMessage} activeStream={activeStream} />)
  expect(renderAnswer).toHaveBeenCalledTimes(2)
  expect(container.querySelector('.ai-answer-streaming')).not.toBeNull()
  expect(screen.queryByRole('button', { name: '复制回答' })).toBeNull()

  const finalOriginal = changed + '\nB. 450'
  rerender(<AIMessageListItem {...props} message={pendingMessage} activeStream={{ ...activeStream, content: finalOriginal }} />)
  expect(renderAnswer).toHaveBeenCalledTimes(3)
  expect(container.querySelector('.ai-answer')?.textContent).toContain('B. 450')
  rerender(<AIMessageListItem {...props} message={{ ...props.message, content: finalOriginal }} />)
  expect(renderAnswer).toHaveBeenCalledTimes(3)
  expect(container.querySelector('.ai-answer-streaming')).toBeNull()
  await act(async () => fireEvent.click(screen.getByRole('button', { name: '复制回答' })))
  expect(writeText).toHaveBeenCalledWith(finalOriginal)

  rerender(<AIMessageListItem {...props} message={pendingMessage} activeStream={null} />)
  expect(container.querySelector('.ai-answer')).toBeNull()
  expect(container.querySelector('.ai-waiting')).not.toBeNull()
  expect(renderAnswer).toHaveBeenCalledTimes(3)
})

it('renders eighty completed answers once while the active reply grows', () => {
  const renderAnswer = vi.spyOn(aiAnswer, 'renderAIAnswer')
  const history: ComponentProps<typeof AIMessageListItem>['message'][] = Array.from({ length: 80 }, (_, index) => ({
    id: 'history-' + index, role: 'assistant', status: 'completed', content: `**历史第 ${index + 1} 题**\nA. ${index}`,
    create_at: '2026-12-27T00:00:00Z', sources: [],
  }))
  const pending: ComponentProps<typeof AIMessageListItem>['message'] = {
    id: 'active-answer', role: 'assistant', status: 'pending', content: '', create_at: '2026-12-27T00:00:00Z', sources: [],
  }
  const props: Omit<ComponentProps<typeof AIMessageListItem>, 'message' | 'activeStream'> = {
    label: 'Sol', privateKnowledge: false, localThreadID: '', canRetry: false, retryDisabled: false,
    onPreviewImage: vi.fn(), onAttachmentLoad: vi.fn(),
  }
  const chat = (content: string) => <>
    {history.map(message => <AIMessageListItem key={message.id} {...props} message={{ ...message }} activeStream={null} />)}
    <AIMessageListItem key={pending.id} {...props} message={pending} activeStream={{ conversationId: 'long-chat', requestId: 'active-request', content, connected: true }} />
  </>
  const { container, rerender } = render(chat('当前回复 0'))
  expect(renderAnswer).toHaveBeenCalledTimes(81)
  for (let step = 1; step <= 8; step += 1) rerender(chat('当前回复 ' + step))
  expect(renderAnswer).toHaveBeenCalledTimes(89)
  for (const message of history) expect(renderAnswer.mock.calls.filter(([source]) => source === message.content)).toHaveLength(1)
  expect(container.querySelectorAll('.ai-answer')).toHaveLength(81)
  expect(container.querySelector('.ai-answer-streaming')?.textContent).toContain('当前回复 8')
})


it('keeps reused workspace message actions on the latest draft while model, locale, stream and disabled state update', async () => {
  type Props = ComponentProps<typeof AIWorkspaceView>
  const calls: string[] = []
  const messages: NonNullable<Props['state']['visibleMessages']> = [
    { id: 'user-one', role: 'user', content: '原提问', status: 'completed', create_at: '', sources: [] },
    { id: 'answer-one', role: 'assistant', model_key: 'default', content: '**已完成原文**', status: 'completed', create_at: '', sources: [] },
    { id: 'user-two', role: 'user', content: '当前提问', status: 'completed', create_at: '', sources: [] },
    { id: 'answer-two', role: 'assistant', model_key: 'default', content: '', status: 'pending', create_at: '', sources: [] },
  ]
  const models: Props['state']['modelOptions'] = [{ id: 'default', name: 'Default', model: 'default-model' }, { id: 'sol', name: 'Sol', model: 'sol-model' }]
  function Probe({ modelOptions = models, stream = null, disabled = false, snapshot = messages }: { modelOptions?: Props['state']['modelOptions']; stream?: Props['state']['liveStream']; disabled?: boolean; snapshot?: typeof messages }) {
    const [draft, setDraft] = useState('原草稿')
    const refs: Props['refs'] = { messagesPane: useRef(null), messageContent: useRef(null), chatProgress: useRef(null), lastProgrammaticTop: useRef(null), historyDialog: useRef(null) }
    const fork: Props['fork'] = { forkSourceDialog: useRef(null), forkSource: null, forkSourceBusy: false, forkSourceError: '', closeForkSource: () => {}, readForkSource: async () => {} }
    const actions: Props['actions'] = {
      load: async () => {}, toggleFocus: () => {}, toggleReading: () => {}, remove: async () => {}, scrollMessages: () => {}, attachmentLoaded: () => {},
      jumpToLatest: () => {}, onManualScroll: () => {}, markUserScroll: () => {}, markScrollKey: () => {}, markScrollbarScroll: () => {}, setImagePreview: () => {},
      beginEdit: message => { calls.push(`edit:${draft}:${message.id}`) },
      retryReply: async message => { calls.push(`retry:${draft}:${message.id}`) },
      messageAction: async (id, action) => { calls.push(`${action}:${draft}:${id}`) },
    }
    return <AIWorkspaceView
      state={{ ready: true, focusMode: false, readingMode: false, loading: false, loadError: '', isMobile: false, isCompactMobile: false, chatTitle: 'Fixture', originalMode: false,
        adminRole: 0, used: 0, dailyLimit: 50, selected: 'workspace-chat', importUnavailable: false, waiting: false, sending: false, isSwitchingChat: false, error: '', importError: '', forkError: '',
        visibleMessages: snapshot, privateKnowledge: false, localThreadID: '', modelOptions, retryDisabled: disabled, operationDisabled: disabled, webActionsAvailable: true, webRetryAvailable: true,
        hasPendingWebReply: true, liveStream: stream, activeHistoryID: '', sharedMode: false, showLatest: false, imagePreview: null }}
      refs={refs} actions={actions} fork={fork} history={null} projectChat={null} bridgePanel={null} leadingMessages={null} studyStatus={null} queueRecords={null} bridgeStatus={null} resources={null}
      composer={<textarea aria-label="草稿" value={draft} onChange={event => setDraft(event.target.value)} />}
    />
  }
  const messageLabel = vi.spyOn(aiModels, 'aiMessageLabel')
  const { container, rerender } = render(<Probe />)
  const input = screen.getByRole('textbox', { name: '草稿' })
  fireEvent.change(input, { target: { value: '输入后的新草稿' } })
  fireEvent.click(screen.getAllByRole('button', { name: '重新编辑' })[0]!)
  fireEvent.click(screen.getByRole('button', { name: '停止本次回复' }))
  fireEvent.click(screen.getByRole('button', { name: '重试回答' }))
  expect(calls).toEqual(['edit:输入后的新草稿:user-one', 'stop:输入后的新草稿:answer-two', 'retry:输入后的新草稿:user-one'])
  expect(screen.getByRole('textbox', { name: '草稿' })).toBe(input)

  const labelsBeforeIdenticalReceipt = messageLabel.mock.calls.length
  rerender(<Probe modelOptions={structuredClone(models)} />)
  // 同样的模型回执只核对标签，不重建全部消息节点；菜单由父层独立更新。
  expect(messageLabel.mock.calls.length - labelsBeforeIdenticalReceipt).toBe(messages.length)

  const changedModels = [{ ...models[0]!, name: 'Changed model' }, models[1]!]
  rerender(<Probe modelOptions={changedModels} />)
  await act(async () => setLocale('en'))
  expect(container.querySelectorAll('.ai-message-label')[1]?.textContent).toContain('Changed model')
  expect(container.querySelector('.ai-message-label')?.textContent).toBe(t('你'))
  const stream = { conversationId: 'workspace-chat', requestId: 'stream-request', modelKey: 'sol', content: '**流式第一个片段**', connected: true }
  rerender(<Probe modelOptions={changedModels} stream={stream} />)
  expect(container.querySelector('.ai-answer-streaming')?.textContent).toContain('流式第一个片段')
  expect(container.querySelectorAll('.ai-message-label')[3]?.textContent).toContain('Sol')
  rerender(<Probe modelOptions={changedModels} stream={{ ...stream, content: '**流式后续片段**' }} disabled />)
  expect(container.querySelector('.ai-answer-streaming')?.textContent).toContain('流式后续片段')
  expect((screen.getByRole('button', { name: t('停止本次回复') }) as HTMLButtonElement).disabled).toBe(true)
  expect((screen.getByRole('button', { name: t('重试回答') }) as HTMLButtonElement).disabled).toBe(true)
  expect(screen.getByRole('textbox', { name: '草稿' })).toBe(input)
  expect((input as HTMLTextAreaElement).value).toBe('输入后的新草稿')
  const completed = messages.map(message => message.id === 'answer-two' ? { ...message, status: 'completed' as const, content: '**同一消息的最终原文**' } : message)
  rerender(<Probe modelOptions={changedModels} snapshot={completed} />)
  expect(container.querySelector('.ai-answer-streaming')).toBeNull()
  expect(container.querySelectorAll('.ai-answer')[1]?.textContent).toContain('同一消息的最终原文')
  expect(screen.queryByRole('button', { name: t('停止本次回复') })).toBeNull()
  expect(screen.getAllByRole('button', { name: t('复制回答') })).toHaveLength(2)
})
