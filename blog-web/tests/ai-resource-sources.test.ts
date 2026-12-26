import { expect, it } from 'vitest'
import type { AIMessage, AISource } from '../src/api/ai'
import { getAIResourceSources, getAIResourceSourceLabel, getAIResourceSourceURL, paginateAIResourceSources } from '../src/lib/aiResourceSources'

const source = (path: string, line = 0, excerpt = '完整正文'): AISource => ({ path, line, excerpt, updated_at: '2026-12-27T00:00:00Z' })
const message = (sources: AISource[]): AIMessage => ({ id: 'a', role: 'assistant', content: '原回答', status: 'completed', create_at: '', sources })

it('deduplicates exact paths and lines while preserving full first source', () => {
  const first = source('notes/ref.md', 7, '完整正文'.repeat(3000)), next = source('notes/ref.md', 8)
  const messages = [message([first, next]), message([{ ...first, excerpt: '后一次引用' }])]
  const original = structuredClone(messages), values = getAIResourceSources(messages)
  expect(values).toEqual([first, next]); expect(values[0]).toBe(first); expect(messages).toEqual(original)
})
it('keeps all 1000 sources reachable through six item pages', () => {
  const records = Array.from({ length: 1000 }, (_, i) => source('notes/' + i + '.md', i + 1))
  const values = getAIResourceSources([message(records), message(records)])
  expect(paginateAIResourceSources(values, 1)).toMatchObject({ page: 1, pages: 167, total: 1000 })
  expect(Array.from({ length: 167 }, (_, i) => paginateAIResourceSources(values, i + 1).items).flat()).toEqual(records)
  expect(paginateAIResourceSources(values, 999).items).toEqual(records.slice(996))
})
it('uses real names and only positive integer line numbers', () => {
  expect(getAIResourceSourceLabel(source('https://Example.COM/guides/%E6%96%87%E6%A1%A3%20Guide?title=Invented', 9))).toBe('example.com / 文档 Guide:9')
  expect(getAIResourceSourceLabel(source('D:\\work\\notes\\Reference.md', 12))).toBe('Reference.md:12')
  for (const line of [0, -1, 1.5, NaN, Infinity]) expect(getAIResourceSourceLabel(source('notes/ref.md', line))).toBe('ref.md')
  const label = getAIResourceSourceLabel(source('notes/' + '文档😀'.repeat(300) + '.md', 4))
  expect(Array.from(label).length).toBeLessThanOrEqual(46); expect(label.endsWith('.md:4')).toBe(true); expect(() => encodeURIComponent(label)).not.toThrow()
})
it('opens only absolute credential-free HTTP links', () => {
  expect(getAIResourceSourceURL(' HTTP://EXAMPLE.COM:80/a b?x=1#section ')).toBe('http://example.com/a%20b?x=1#section')
  for (const value of ['https://user:password@example.com/a', 'https://@example.com', 'javascript:alert(1)', 'file:///D:/a.md', '//example.com/a', 'D:\\a.md', 'https://', 'https://example.com/a\nb']) expect(getAIResourceSourceURL(value)).toBeNull()
})
it('clamps empty and invalid page inputs', () => {
  const values = Array.from({ length: 9 }, (_, i) => source('notes/' + i + '.md'))
  for (const page of [0, -3, 1.5, NaN, Infinity]) expect(paginateAIResourceSources(values, page).page).toBe(1)
  for (const size of [0, -1, 1.5, NaN, Infinity]) expect(paginateAIResourceSources(values, 1, size).items).toHaveLength(6)
  expect(paginateAIResourceSources([], 99)).toEqual({ items: [], page: 1, pages: 1, total: 0 })
})
