import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { aiApi, type AILearningRecord, type AIMessage } from '../src/api/ai'
import AILearningPanel from '../src/components/AILearningPanel'
import { setLocale } from '../src/i18n'

beforeEach(() => { setLocale('zh-CN'); vi.spyOn(window, 'confirm').mockReturnValue(true); vi.spyOn(aiApi, 'learning').mockResolvedValue({ records: [] }) })
afterEach(() => { cleanup(); vi.restoreAllMocks() })
async function open(messages: AIMessage[] = [], conversationId = 'learning_conversation_0001') {
  render(<AILearningPanel conversationId={conversationId} messages={messages} />)
  await act(async () => { await Promise.resolve() })
}
const fill = (name: string, value: string) => fireEvent.change(screen.getByRole('textbox', { name }), { target: { value } })
const saveButton = () => screen.getByRole('button', { name: '保存学习记录' })

it.each([
  ['学习题目', 4000], ['我的回答', 12000], ['纠错与薄弱点', 8000], ['下一步与接续点', 2000],
] as const)('rejects overlong %s before sending and preserves the full draft', async (field, limit) => {
  const save = vi.spyOn(aiApi, 'saveLearning').mockResolvedValue({} as AILearningRecord)
  await open(); fill('学习题目', '题目')
  const text = '🚀'.repeat(limit + 1); fill(field, text)
  fireEvent.click(saveButton())
  expect(screen.getByRole('alert').textContent).toContain(field + '最多 ' + limit + ' 字')
  expect((screen.getByRole('textbox', { name: field }) as HTMLTextAreaElement).value).toBe(text)
  expect(save).not.toHaveBeenCalled()
})

it('accepts 4000 Unicode question characters and a 12000-character latest answer without truncation', async () => {
  const question = '🚀'.repeat(4000), answer = '🚀'.repeat(12000)
  const save = vi.spyOn(aiApi, 'saveLearning').mockImplementation(async record => ({ ...record, updated_at: '2026-12-26T07:00:00Z' }))
  await open([{ id: 'question', role: 'user', content: question, status: 'completed', create_at: '', sources: [] }, { id: 'answer', role: 'assistant', content: answer, status: 'completed', create_at: '', sources: [] }])
  fireEvent.click(screen.getByRole('button', { name: '采用当前最新问答' }))
  expect((screen.getByRole('textbox', { name: '学习题目' }) as HTMLTextAreaElement).value).toBe(question)
  expect((screen.getByRole('textbox', { name: '我的回答' }) as HTMLTextAreaElement).value).toBe(answer)
  await act(async () => fireEvent.click(saveButton()))
  expect(save.mock.calls[0]![0]).toMatchObject({ question, answer })
  expect(save.mock.calls[0]![0]).not.toHaveProperty('updated_at')
})

it.each(['90.5', '-1', '101'])('rejects non-integer or out-of-range score %s before sending', async score => {
  const save = vi.spyOn(aiApi, 'saveLearning').mockResolvedValue({} as AILearningRecord)
  await open(); fill('学习题目', '题目')
  fireEvent.change(screen.getByRole('spinbutton', { name: '评分（可选）' }), { target: { value: score } })
  fireEvent.click(saveButton())
  expect(screen.getByRole('alert').textContent).toContain('评分须为 0 到 100 的整数')
  expect(save).not.toHaveBeenCalled()
})

it('reads updated_at, edits and deletes the same persisted record without sending response metadata', async () => {
  const record: AILearningRecord = { id: 'learning_record_0001', conversation_id: 'learning_conversation_0001', question: '原题目', answer: '原回答', correction: '订正', score: 0, next_step: '复测', review_at: '2026-12-27T07:00:00Z', updated_at: '2026-12-26T07:00:00Z' }
  vi.mocked(aiApi.learning).mockResolvedValue({ records: [record] })
  const save = vi.spyOn(aiApi, 'saveLearning').mockImplementation(async value => ({ ...value, updated_at: '2026-12-26T08:00:00Z' }))
  const remove = vi.spyOn(aiApi, 'deleteLearning').mockResolvedValue(null)
  const { container } = render(<AILearningPanel conversationId={record.conversation_id} messages={[]} />)
  await act(async () => { await Promise.resolve() })
  expect(container.querySelector('time')?.getAttribute('datetime')).toBe(record.updated_at)
  fireEvent.click(screen.getByRole('button', { name: '编辑学习记录' })); fill('学习题目', '新题目')
  await act(async () => fireEvent.click(saveButton()))
  expect(save.mock.calls[0]![0]).toMatchObject({ id: record.id, conversation_id: record.conversation_id, question: '新题目', answer: record.answer, correction: record.correction, score: 0, next_step: record.next_step })
  expect(save.mock.calls[0]![0]).not.toHaveProperty('updated_at')
  expect(save.mock.calls[0]![0]).not.toHaveProperty('scoreText')
  expect(container.querySelector('time')?.getAttribute('datetime')).toBe('2026-12-26T08:00:00Z')
  await act(async () => fireEvent.click(screen.getByRole('button', { name: '删除学习记录' })))
  expect(remove).toHaveBeenCalledWith(record.id, expect.any(AbortSignal))
  expect(container.querySelector('.ai-learning-records li')).toBeNull()
})

it('saves a standalone record with an empty conversation source and integer score 100', async () => {
  const save = vi.spyOn(aiApi, 'saveLearning').mockImplementation(async record => ({ ...record, updated_at: '2026-12-26T07:00:00Z' }))
  await open([], ''); fill('学习题目', '独立题目')
  fireEvent.change(screen.getByRole('spinbutton', { name: '评分（可选）' }), { target: { value: '100' } })
  await act(async () => fireEvent.click(saveButton()))
  expect(aiApi.learning).toHaveBeenCalledWith(undefined, expect.any(AbortSignal))
  expect(save.mock.calls[0]![0]).toMatchObject({ conversation_id: '', question: '独立题目', score: 100 })
})
