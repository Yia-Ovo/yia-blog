import { useState } from 'react'
import { act, renderHook } from '@testing-library/react'
import { expect, it } from 'vitest'
import type { AIConversation } from '../src/api/ai'
import useAIConversationCache from '../src/hooks/useAIConversationCache'

function conversation(id = 'chat-a'): AIConversation {
  return {
    id, title: '原会话', context_mode: 'general', model_key: 'default', update_at: '2026-12-30T00:00:00Z',
    messages: [
      { id: 'user-a', role: 'user', status: 'completed', content: '原问题', client_request_id: 'request-a', create_at: '', sources: [],
        attachments: [{ name: '原文件.txt', media_type: 'text/plain', data: '原附件' }] },
      { id: 'answer-a', role: 'assistant', status: 'pending', content: '原回答', model_key: 'sol', create_at: '',
        sources: [{ path: '/原来源', line: 1, updated_at: '', excerpt: '原引用' }],
        bridge_attachments: [{ id: 'attachment-a', name: '原图片.png', media_type: 'image/png', size: 100, sha256: 'a'.repeat(64) }] },
    ],
  }
}

function probe() {
  const [current, setCurrent] = useState<AIConversation | null>(null)
  return { current, ...useAIConversationCache(setCurrent) }
}

it('reuses identical JSON receipts and shares unchanged messages when conversation metadata changes', () => {
  const { result } = renderHook(probe)
  const original = conversation()
  act(() => result.current.cacheConversation(original))
  const accept = result.current.cacheConversation
  act(() => accept(structuredClone(original)))
  expect(result.current.current).toBe(original)
  expect(result.current.conversationCache.current.get(original.id)).toBe(original)

  const changed = { ...structuredClone(original), title: '跨端改名', model_key: 'cc', context_mode: 'project' as const,
    study_id: 'study-new', origin_link_id: 'origin-new', fork_notes: '新接续说明', update_at: '2026-12-30T00:00:01Z' }
  act(() => accept(changed))
  expect(result.current.current).toMatchObject(changed)
  expect(result.current.current?.messages).toBe(original.messages)
  expect(result.current.cacheConversation).toBe(accept)
})

it.each(['status', 'content', 'model', 'request', 'attachment', 'source', 'bridge_attachment', 'order', 'future_field'])(
  'keeps a real %s change even when IDs and timestamps remain equal', change => {
    const { result } = renderHook(probe)
    const original = conversation()
    act(() => result.current.cacheConversation(original))
    const updated = structuredClone(original)
    const user = updated.messages![0]!
    const answer = updated.messages![1]!
    if (change === 'status') answer.status = 'completed'
    if (change === 'content') answer.content = '同 ID 最终原文'
    if (change === 'model') answer.model_key = 'cc'
    if (change === 'request') user.client_request_id = 'request-new'
    if (change === 'attachment') user.attachments![0]!.data = '新附件内容'
    if (change === 'source') answer.sources[0]!.excerpt = '新引用'
    if (change === 'bridge_attachment') answer.bridge_attachments![0]!.sha256 = 'b'.repeat(64)
    if (change === 'order') updated.messages!.reverse()
    if (change === 'future_field') Object.assign(answer, { version: 2 })
    act(() => result.current.cacheConversation(updated))
    expect(result.current.current).toBe(updated)
    expect(result.current.current?.messages).toBe(updated.messages)
  },
)

it('keeps each conversation isolated and preserves the thirty-conversation eviction order', () => {
  const { result } = renderHook(probe)
  const first = conversation('chat-0')
  act(() => {
    result.current.cacheConversation(first)
    for (let index = 1; index < 30; index++) result.current.cacheConversation(conversation('chat-' + index))
  })
  act(() => result.current.cacheConversation(structuredClone(first)))
  expect(result.current.current).toBe(first)
  act(() => result.current.cacheConversation(conversation('chat-30')))
  expect(result.current.conversationCache.current.size).toBe(30)
  expect(result.current.conversationCache.current.has('chat-0')).toBe(true)
  expect(result.current.conversationCache.current.has('chat-1')).toBe(false)
  result.current.conversationCache.current.delete('chat-0')
  const reopened = conversation('chat-0')
  act(() => result.current.cacheConversation(reopened))
  expect(result.current.current).toBe(reopened)
})
