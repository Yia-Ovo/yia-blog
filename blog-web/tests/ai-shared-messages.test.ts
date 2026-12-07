import { expect, it } from 'vitest'
import type { AIMessage, AISharedView } from '../src/api/ai'
import { mergeSharedPages, sharedMessages } from '../src/lib/aiSharedMessages'

type SharedMessage = AISharedView['messages'][number]
const message = (id: string, minute = 0, fields: Partial<SharedMessage> = {}): SharedMessage => ({ id, source: 'claude', role: 'assistant', content: `消息 ${id}`, create_at: `2026-12-07T10:${String(minute).padStart(2, '0')}:00Z`, ...fields })
const page = (messages: SharedMessage[], fields: Partial<AISharedView> = {}): AISharedView => ({ revision: 1, context: '原进度', context_hash: 'original', total: messages.length, next_before: 0, messages, ...fields })
const local = (id: string, fields: Partial<AIMessage> = {}): AIMessage => ({ id, role: 'assistant', content: '网页答复', create_at: '2026-12-07T10:30:00Z', status: 'completed', sources: [], ...fields })
const ids = (value: AISharedView) => value.messages.map(item => item.id)

it('merges overlapping pages by stable IDs and retains older pages through a latest-page refresh', () => {
  const latest = page([message('latest', 3)], { total: 4, next_before: 3 })
  const expanded = mergeSharedPages(latest, page([message('older', 1), message('middle', 2)], { total: 4, next_before: 1 }), true)
  const refreshed = mergeSharedPages(expanded, latest)
  expect(ids(refreshed)).toEqual(['older', 'middle', 'latest'])
  expect(refreshed.next_before).toBe(1)
  expect(mergeSharedPages(refreshed, page([message('oldest')], { total: 4 }), true).next_before).toBe(0)
})

it('ignores an older revision without changing messages, context or pagination even for an old-page request', () => {
  const current = page([message('known')], { revision: 3, total: 8, next_before: 4 })
  const stale = page([message('known', 0, { content: '迟到的不同正文' }), message('stale')], { revision: 2, context: '旧进度', next_before: 0 })
  expect(mergeSharedPages(current, stale)).toBe(current)
  expect(mergeSharedPages(current, stale, true)).toBe(current)
})

it('accepts a newer revision and retains expanded old messages when the new messages are included in the latest page', () => {
  const current = page([message('expanded', 1), message('latest', 2)], { total: 5, next_before: 3 })
  const incoming = page([message('latest', 2), message('new', 3)], { revision: 2, context: '新进度', context_hash: 'new', total: 6, next_before: 4 })
  const merged = mergeSharedPages(current, incoming)
  expect(ids(merged)).toEqual(['expanded', 'latest', 'new'])
  expect(merged).toMatchObject({ revision: 2, context: '新进度', context_hash: 'new', total: 6, next_before: 3 })
})

it('reopens an overlapping range rather than skipping a gap when a newer latest page cannot contain every newly synced message', () => {
  const current = page([message('known', 1)], { total: 10, next_before: 5 })
  const incoming = page([message('last-new', 4)], { revision: 2, total: 14, next_before: 13 })
  expect(mergeSharedPages(current, incoming)).toMatchObject({ next_before: 13, total: 14 })
})

it('does not advance a stale offset across newly inserted history while accepting a newer old-page result', () => {
  const current = page([message('known', 4)], { total: 10, next_before: 5 })
  const incoming = page([message('older', 1), message('older-two', 2)], { revision: 2, total: 12, next_before: 3 })
  const merged = mergeSharedPages(current, incoming, true)
  expect(ids(merged)).toEqual(['older', 'older-two', 'known'])
  expect(merged.next_before).toBe(7)
})

it('keeps a fully expanded same-version record expanded when an earlier page request arrives late', () => {
  const current = page([message('old'), message('new', 1)], { total: 8 })
  expect(mergeSharedPages(current, page([message('new', 1)], { total: 8, next_before: 7 }), true).next_before).toBe(0)
})

it.each<Partial<SharedMessage>>([
  { content: '不同正文' }, { source: 'codex' }, { role: 'user' }, { create_at: '2026-12-07T11:00:00Z' },
])('rejects a conflicting stable ID without partially applying the incoming batch: %j', changed => {
  const known = Object.freeze(message('known'))
  const current = page([known], { total: 3, next_before: 2 })
  Object.freeze(current.messages)
  Object.freeze(current)
  const incoming = page([message('before-conflict', 1), message('known', 0, changed)], { revision: 2, context: '不应写入' })
  expect(() => mergeSharedPages(current, incoming)).toThrow('共享消息编号发生冲突')
  expect(ids(current)).toEqual(['known'])
  expect(current.context).toBe('原进度')
  expect(current.next_before).toBe(2)
})

it('deduplicates a repeated message and accepts equivalent timestamp formatting without changing the known value', () => {
  const known = message('known')
  const current = page([known])
  const merged = mergeSharedPages(current, page([message('known', 0, { create_at: '2026-12-07T18:00:00+08:00' }), known]))
  expect(merged.messages).toEqual([known])
  expect(merged.messages[0]).toBe(known)
  expect(() => mergeSharedPages(null, page([known, { ...known, content: '冲突' }]))).toThrow('共享消息编号发生冲突')
})

it('shows desktop messages, unsynced local states and attachments without repeating a web message already shared by the server', () => {
  const synced = message('web-answer', 2, { source: 'web', content: '[凭据已隐藏]' })
  const record = page([message('claude', 0), message('codex', 1, { source: 'codex' }), synced])
  const attachment = { name: 'notes.txt', media_type: 'text/plain' as const, data: '示例资料' }
  const sources = [{ path: 'fixture.go', line: 1, updated_at: '', excerpt: '示例' }]
  const merged = sharedMessages(record, [local('answer', { status: 'pending', content: '迟到正文', attachments: [attachment], sources }), local('pending', { status: 'pending', content: '' }), local('failed', { status: 'failed' }), local('unsynced')])
  expect(merged.map(item => item.id)).toEqual(['claude', 'codex', 'web-answer', 'web-failed', 'web-pending', 'web-unsynced'])
  expect(merged.find(item => item.id === 'web-answer')).toMatchObject({ status: 'completed', content: '[凭据已隐藏]', shared_source: 'web', attachments: [attachment], sources })
  expect(merged.filter(item => item.id === 'web-answer')).toHaveLength(1)
  expect(merged.find(item => item.id === 'claude')?.shared_source).toBe('claude')
  expect(merged.find(item => item.id === 'codex')?.shared_source).toBe('codex')
  expect(merged.find(item => item.id === 'web-pending')?.status).toBe('pending')
  expect(merged.find(item => item.id === 'web-failed')?.status).toBe('failed')
  expect(merged.find(item => item.id === 'web-unsynced')?.status).toBe('completed')
  expect(record.messages[2]).toBe(synced)
})

it('keeps local pending messages readable without a shared record and sorts equal-time questions before answers', () => {
  const sameTime = '2026-12-07T10:00:00Z'
  const merged = sharedMessages(page([message('a', 0), message('u', 0, { role: 'user' })]), [local('pending', { status: 'pending', content: '', create_at: '' })])
  expect(merged.map(item => item.id)).toEqual(['u', 'a', 'web-pending'])
  expect(sharedMessages(null, [local('pending', { status: 'pending', create_at: sameTime })])[0]).toMatchObject({ id: 'web-pending', shared_source: 'web', status: 'pending' })
  expect(sharedMessages(null)).toEqual([])
})

it('never replaces a different desktop source with a colliding local web ID', () => {
  const record = page([message('web-collision', 0, { source: 'codex' })])
  expect(sharedMessages(record, [local('collision', { content: '本地碰撞', attachments: [{ name: 'wrong.txt', media_type: 'text/plain', data: 'wrong' }] })])).toEqual([
    { id: 'web-collision', shared_source: 'codex', role: 'assistant', status: 'completed', content: '消息 web-collision', create_at: '2026-12-07T10:00:00Z', sources: [] },
  ])
})
