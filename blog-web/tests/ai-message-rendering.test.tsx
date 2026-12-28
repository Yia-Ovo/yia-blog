import '../src/i18n/ai'
import type { ComponentProps } from 'react'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import AIMessageListItem from '../src/components/AIMessageListItem'
import { setLocale } from '../src/i18n'
import * as aiAnswer from '../src/lib/aiAnswer'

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
