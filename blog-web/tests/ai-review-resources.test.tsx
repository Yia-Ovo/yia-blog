import { useState } from 'react'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { aiApi, type AIAttachment, type AIConversation, type AIOverview } from '../src/api/ai'
import AIImagePreviewDialog from '../src/components/AIImagePreviewDialog'
import AIProjectResourcesDialog from '../src/components/AIProjectResourcesDialog'
import AILearningPanel from '../src/components/AILearningPanel'
import { setLocale } from '../src/i18n'

const overview: AIOverview = { model: 'Sol', memory: '', project_memory: '已确认接续点', daily_limit: 50, used: 0, knowledge_documents: 12, private_knowledge_enabled: true, conversations: [] }
beforeEach(() => {
  setLocale('zh-CN')
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { if (!this.open) return; this.open = false; this.dispatchEvent(new Event('close')) } },
  })
})
afterEach(() => { cleanup(); vi.restoreAllMocks() })

it('opens and closes project resources without changing conversation, draft or reading position', async () => {
  const send = vi.spyOn(aiApi, 'send').mockResolvedValue({} as AIConversation)
  vi.spyOn(aiApi, 'learning').mockResolvedValue({ records: [] })
  const changeMode = vi.fn(), refresh = vi.fn().mockResolvedValue(undefined)
  function Host() {
    const [open, setOpen] = useState(false), [draft, setDraft] = useState('B 的待发草稿')
    return <><h2>会话 B</h2><div data-testid="reading"><p>正在阅读 B</p></div><textarea aria-label="问题草稿" value={draft} onChange={event => setDraft(event.target.value)} /><button onClick={() => setOpen(true)}>查看项目资料</button>{open && <AIProjectResourcesDialog open overview={overview} mode="general" messages={[]} conversationId="B" disabled={false} onModeChange={changeMode} onRefresh={refresh} onClose={() => setOpen(false)} />}</>
  }
  render(<Host />)
  const pane = screen.getByTestId('reading'); pane.scrollTop = 180
  const trigger = screen.getByRole('button', { name: '查看项目资料' }); trigger.focus()
  await act(async () => trigger.click())
  expect(screen.getByText('项目资料与记忆')).toBeTruthy()
  expect((screen.getByRole('textbox', { name: '问题草稿' }) as HTMLTextAreaElement).value).toBe('B 的待发草稿')
  fireEvent.click(screen.getByRole('button', { name: '关闭项目资料' }))
  expect(screen.queryByText('项目资料与记忆')).toBeNull()
  expect(screen.getByText('会话 B')).toBeTruthy()
  expect(pane.scrollTop).toBe(180)
  expect(document.activeElement).toBe(trigger)
  expect(changeMode).not.toHaveBeenCalled()
  expect(send).not.toHaveBeenCalled()
})

it('closes image preview once and returns focus to its trigger', async () => {
  const close = vi.fn()
  const image: AIAttachment = { name: 'photo.png', media_type: 'image/png', data: 'cGl4ZWxz' }
  const trigger = document.createElement('button'); document.body.append(trigger); trigger.focus()
  render(<AIImagePreviewDialog value={image} onClose={close} />)
  await act(async () => fireEvent.click(screen.getByRole('button', { name: '关闭图片' })))
  expect(close).toHaveBeenCalledOnce()
  expect(document.activeElement).toBe(trigger)
  trigger.remove()
})

it('cancels a learning save when switching conversation and discards its late reply', async () => {
  vi.spyOn(aiApi, 'learning').mockResolvedValue({ records: [] })
  let resolve!: (value: { id: string; conversation_id: string; question: string; answer: string; correction: string; next_step: string }) => void
  const save = vi.spyOn(aiApi, 'saveLearning').mockImplementation(() => new Promise(done => { resolve = done }))
  const { rerender } = render(<AILearningPanel conversationId="A" messages={[]} />)
  await act(async () => { await Promise.resolve() })
  fireEvent.change(screen.getByRole('textbox', { name: '学习题目' }), { target: { value: 'A 的题目' } })
  fireEvent.click(screen.getByRole('button', { name: '保存学习记录' }))
  expect(save).toHaveBeenCalledOnce()
  await act(async () => rerender(<AILearningPanel conversationId="B" messages={[]} />))
  expect(save.mock.calls[0]![1]!.aborted).toBe(true)
  await act(async () => resolve({ id: 'saved-A', conversation_id: 'A', question: 'A 的题目', answer: '', correction: '', next_step: '' }))
  expect(screen.queryByText('A 的题目')).toBeNull()
  expect((screen.getByRole('textbox', { name: '学习题目' }) as HTMLTextAreaElement).value).toBe('')
  expect(screen.queryByText('学习记录已保存。')).toBeNull()
})
