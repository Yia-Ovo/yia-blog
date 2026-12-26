import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { aiApi, type AIAttachment, type AIConversation, type AIMessage } from '../src/api/ai'
import useAIConversationActions from '../src/hooks/useAIConversationActions'
import { setLocale } from '../src/i18n'

type Options = Parameters<typeof useAIConversationActions>[0]
const attachment: AIAttachment = { name: 'B.txt', media_type: 'text/plain', data: 'B 的附件' }
const message: AIMessage = { id: 'user-A', role: 'user', content: '原提问', status: 'completed', create_at: '', sources: [], attachments: [attachment] }
const conversation: AIConversation = { id: 'A', title: '会话 A', context_mode: 'general', update_at: '', messages: [] }
function options(): Options {
  return { selected: 'A', disabled: false, alive: { current: true }, draft: { input: '原草稿', attachments: [attachment] }, onDraft: vi.fn(), onUpdated: vi.fn(), onRemoved: vi.fn(), onLeave: vi.fn(), onError: vi.fn(), refresh: vi.fn().mockResolvedValue(undefined) }
}
beforeEach(() => { setLocale('zh-CN'); vi.spyOn(window, 'confirm').mockReturnValue(true) })
afterEach(() => { cleanup(); vi.restoreAllMocks() })

it('removes A after switching to B without clearing B selection, draft or attachments', async () => {
  let resolve!: (value: null) => void
  const remove = vi.spyOn(aiApi, 'remove').mockImplementation(() => new Promise<null>(done => { resolve = done }))
  const initial = options()
  const { result, rerender } = renderHook((value: Options) => useAIConversationActions(value), { initialProps: initial })
  let deleting!: Promise<void>
  act(() => { deleting = result.current.remove() })
  const next = { ...initial, selected: 'B', draft: { input: 'B 新草稿', attachments: [attachment] } }
  rerender(next)
  expect(result.current.actionTarget).toBe('A')
  expect(remove).toHaveBeenCalledWith('A', expect.any(AbortSignal))
  expect(remove.mock.calls[0]![1]!.aborted).toBe(false)
  await act(async () => { resolve(null); await deleting })
  expect(initial.onRemoved).toHaveBeenCalledExactlyOnceWith('A')
  expect(initial.onLeave).not.toHaveBeenCalled()
  expect(initial.onDraft).not.toHaveBeenCalled()
  expect(initial.onUpdated).not.toHaveBeenCalled()
  expect(next.draft).toEqual({ input: 'B 新草稿', attachments: [attachment] })
  expect(result.current.actionBusy).toBe(false)
})

it('aborts deletion on unmount and discards a late server receipt', async () => {
  let resolve!: (value: null) => void
  const remove = vi.spyOn(aiApi, 'remove').mockImplementation(() => new Promise<null>(done => { resolve = done }))
  const initial = options()
  const { result, unmount } = renderHook(() => useAIConversationActions(initial))
  let deleting!: Promise<void>
  act(() => { deleting = result.current.remove() })
  unmount()
  expect(remove.mock.calls[0]![1]!.aborted).toBe(true)
  await act(async () => { resolve(null); await deleting })
  expect(initial.onRemoved).not.toHaveBeenCalled()
  expect(initial.onLeave).not.toHaveBeenCalled()
})

it('withdraws and stops exactly the requested message and ignores a stale action after switching', async () => {
  const action = vi.spyOn(aiApi, 'messageAction').mockResolvedValue(conversation)
  const initial = options()
  const { result, rerender } = renderHook((value: Options) => useAIConversationActions(value), { initialProps: initial })
  await act(async () => result.current.messageAction('user-A', 'withdraw'))
  await act(async () => result.current.messageAction('answer-A', 'stop'))
  expect(action.mock.calls.map(call => call.slice(0, 3))).toEqual([['A', 'user-A', 'withdraw'], ['A', 'answer-A', 'stop']])
  let resolve!: (value: AIConversation) => void
  action.mockImplementation(() => new Promise<AIConversation>(done => { resolve = done }))
  let pending!: Promise<void>
  act(() => { pending = result.current.messageAction('answer-A2', 'stop') })
  rerender({ ...initial, selected: 'B' })
  await act(async () => { resolve(conversation); await pending })
  expect(initial.onUpdated).toHaveBeenCalledTimes(2)
})

it('re-edits as a new question and cancelling restores the original draft and attachments', () => {
  const initial = options()
  const { result } = renderHook(() => useAIConversationActions(initial))
  act(() => result.current.beginEdit(message))
  expect(initial.onDraft).toHaveBeenLastCalledWith({ input: '原提问', attachments: [attachment] })
  expect(result.current.editingId).toBe('user-A')
  act(() => result.current.beginEdit({ ...message, id: 'user-A2', content: '第二个原提问' }))
  act(() => result.current.cancelEdit())
  expect(initial.onDraft).toHaveBeenLastCalledWith(initial.draft)
  expect(result.current.editingId).toBe('')
  expect(message.content).toBe('原提问')
})
