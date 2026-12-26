import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIProjectResourcesDialog from '../src/components/AIProjectResourcesDialog'
import AIResourceMemoryPanel from '../src/components/AIResourceMemoryPanel'
import { aiApi, type AIMessage, type AIOverview } from '../src/api/ai'
import { aiStudyApi, type AIStudySnapshot } from '../src/api/aiStudy'
import { setLocale } from '../src/i18n'

const overview: AIOverview = { model: 'Sol', memory: '', daily_limit: 50, used: 0, knowledge_documents: 1081, private_knowledge_enabled: true, conversations: [] }
const props = { open: true, overview, mode: 'project' as const, conversationId: 'chat_A', disabled: false, onModeChange: vi.fn(), onRefresh: vi.fn(), onClose: vi.fn() }
const msg = (id: string, role: 'user' | 'assistant', content: string, status: AIMessage['status'] = 'completed'): AIMessage => ({ id, role, content, status, create_at: '', sources: [] })
beforeEach(() => {
  setLocale('zh-CN')
  vi.spyOn(aiApi, 'learning').mockResolvedValue({ records: [] })
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { if (!this.open) return; this.open = false; this.dispatchEvent(new Event('close')) } },
  })
})
afterEach(() => { cleanup(); vi.restoreAllMocks() })

it('paginates citation count separately from all associated documents and expands original source', async () => {
  const sources = Array.from({ length: 13 }, (_, i) => ({ path: 'https://example.com/doc-' + i, line: 0, excerpt: '第' + i + '份资料原文', updated_at: '' }))
  render(<AIProjectResourcesDialog {...props} messages={[{ ...msg('a', 'assistant', '回复'), sources }]} />)
  expect(screen.getByText('已关联 1081 份资料')).toBeTruthy()
  expect(screen.getByText('当前会话引用 13 条资料')).toBeTruthy()
  expect(document.querySelectorAll('.ai-resources-source-list > li')).toHaveLength(6)
  expect(screen.queryByText('https://example.com/doc-0:0')).toBeNull()
  fireEvent.click(screen.getByRole('button', { name: '下一页' }))
  expect(screen.getByText('第 2 / 3 页')).toBeTruthy()
  fireEvent.click(screen.getByRole('button', { name: '下一页' }))
  expect(document.querySelectorAll('.ai-resources-source-list > li')).toHaveLength(1)
  expect(screen.getByText('第12份资料原文')).toBeTruthy()
})

it('switches two sections with keyboard without learning requests or memory writes', async () => {
  const send = vi.spyOn(aiApi, 'send'), setMemory = vi.spyOn(aiApi, 'setMemory')
  render(<AIProjectResourcesDialog {...props} messages={[]} />)
  expect(screen.getAllByRole('tab')).toHaveLength(2)
  expect(screen.queryByRole('tab', { name: '学习' })).toBeNull()
  expect(screen.queryByRole('textbox', { name: '学习题目' })).toBeNull()
  fireEvent.keyDown(screen.getByRole('tab', { name: '资料' }), { key: 'End' })
  expect(screen.getByRole('tab', { name: '记忆' }).getAttribute('aria-selected')).toBe('true')
  expect(document.activeElement).toBe(screen.getByRole('tab', { name: '记忆' }))
  expect(screen.queryByRole('textbox', { name: '长期记忆' })).toBeNull()
  expect(screen.queryByRole('button', { name: '保存记忆' })).toBeNull()
  fireEvent.keyDown(screen.getByRole('tab', { name: '记忆' }), { key: 'ArrowRight' })
  expect(screen.getByRole('tab', { name: '资料' }).getAttribute('aria-selected')).toBe('true')
  expect(document.activeElement).toBe(screen.getByRole('tab', { name: '资料' }))
  expect(aiApi.learning).not.toHaveBeenCalled()
  expect(send).not.toHaveBeenCalled(); expect(setMemory).not.toHaveBeenCalled(); expect(props.onModeChange).not.toHaveBeenCalled()
})

it('clamps the source page when citation history changes', () => {
  const sources = Array.from({ length: 7 }, (_, i) => ({ path: 'notes/' + i + '.md', line: 0, excerpt: '原文', updated_at: '' }))
  const { rerender } = render(<AIProjectResourcesDialog {...props} messages={[{ ...msg('a', 'assistant', '回复'), sources }]} />)
  fireEvent.click(screen.getByRole('button', { name: '下一页' }))
  rerender(<AIProjectResourcesDialog {...props} messages={[{ ...msg('a', 'assistant', '回复'), sources: sources.slice(0, 1) }]} />)
  expect(document.querySelectorAll('.ai-resources-source-list > li')).toHaveLength(1)
  expect(screen.queryByRole('button', { name: '下一页' })).toBeNull()
})

it('shows completed conversation originals without pretending an unbound conversation is shared memory', () => {
  const raw = '原始题干与全部选项'.repeat(600) + '原文末尾不可丢'
  const read = vi.spyOn(aiStudyApi, 'snapshot'), write = vi.spyOn(aiApi, 'setMemory')
  render(<AIResourceMemoryPanel messages={[msg('q', 'user', '题干原文'), msg('a', 'assistant', raw), msg('q2', 'user', '未完成题'), msg('a2', 'assistant', '未完成回复', 'pending')]} />)
  expect(screen.getByText('当前会话尚未关联共享训练记忆')).toBeTruthy()
  expect(screen.getByText(raw)).toBeTruthy()
  expect(screen.queryByText('未完成回复')).toBeNull()
  expect(screen.queryByText('服务器已确认保存训练记忆')).toBeNull()
  expect(read).not.toHaveBeenCalled(); expect(write).not.toHaveBeenCalled()
})

it('reads persisted original turns and omits old summary and generated truncated pending text', async () => {
  const snapshot: AIStudySnapshot = { origin_link_id: 'link_original_0001', project_id: 'yia-blog', study_id: 'yia-blog:gx-police-ai-exam', revision: 2, summary: '旧摘要不作为原文', progress: '旧进度不作为原文', pending_question: '【最近已完成问答接续参考；摘短】', archive_sha256: '', updated_at: '2026-12-27T00:00:00Z', model: 'gpt-6.1-sol', recent_turns: [{ request_id: 'req_original_0001', conversation_id: 'chat_A', question: '完整165题含选项ABCDE', answer: '完整批改原文末尾', completed_at: '2026-12-27T00:00:00Z' }] }
  vi.spyOn(aiStudyApi, 'snapshot').mockResolvedValue(snapshot)
  const write = vi.spyOn(aiStudyApi, 'save')
  render(<AIResourceMemoryPanel originLinkId={snapshot.origin_link_id} studyId={snapshot.study_id} adminToken="synthetic-token" messages={[]} />)
  await waitFor(() => expect(screen.getByText('服务器保存的问答原文')).toBeTruthy())
  expect(screen.getByText('完整165题含选项ABCDE')).toBeTruthy(); expect(screen.getByText('完整批改原文末尾')).toBeTruthy()
  expect(screen.queryByText('旧摘要不作为原文')).toBeNull(); expect(screen.queryByText(snapshot.pending_question)).toBeNull()
  expect(write).not.toHaveBeenCalled()
})

it('preserves original question whitespace and pairs each completed question once', () => {
  const question = '  原始题干\n\nA. 选项一\nB. 选项二  '
  const { container } = render(<AIResourceMemoryPanel messages={[
    { ...msg('q', 'user', question), client_request_id: 'request_A' },
    { ...msg('wrong', 'assistant', '其他请求回复'), client_request_id: 'request_B' },
    { ...msg('a', 'assistant', '本题完整回复'), client_request_id: 'request_A' },
    msg('extra', 'assistant', '不能重复匹配上一题'),
  ]} />)
  expect(container.querySelector('details > p')?.textContent).toBe(question)
  expect(screen.getByText('本题完整回复')).toBeTruthy()
  expect(screen.queryByText('其他请求回复')).toBeNull()
  expect(screen.queryByText('不能重复匹配上一题')).toBeNull()
})

it('aborts a pending memory read when the dialog closes', async () => {
  const read = vi.spyOn(aiStudyApi, 'snapshot').mockImplementation(() => new Promise(() => {}))
  const { rerender } = render(<AIProjectResourcesDialog {...props} messages={[]} originLinkId="link_original_0001" studyId="yia-blog:gx-police-ai-exam" adminToken="synthetic-token" />)
  await act(async () => { await Promise.resolve() })
  rerender(<AIProjectResourcesDialog {...props} open={false} messages={[]} originLinkId="link_original_0001" studyId="yia-blog:gx-police-ai-exam" adminToken="synthetic-token" />)
  expect(read.mock.calls[0]?.[2]?.aborted).toBe(true)
})
