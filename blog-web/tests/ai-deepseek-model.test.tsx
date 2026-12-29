import { useRef, useState } from 'react'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIModelPicker from '../src/components/AIModelPicker'
import useAICloudChatRouting from '../src/hooks/useAICloudChatRouting'
import type { AIConversation, AIModelKey, AIModelOption, AIOverview } from '../src/api/ai'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

const deepseek: AIModelOption = { id: 'deepseek', name: 'DeepSeek', model: 'deepseek-fixture' }
const builtin: AIModelOption[] = [{ id: 'sol', name: 'Sol', model: 'sol-fixture' }, { id: 'cc', name: 'CC', model: 'cc-fixture' }]
const original: AIConversation = {
  id: 'deepseek-study-chat', title: '原训练聊天', context_mode: 'project', model_key: 'sol', update_at: '2026-12-29T10:00:00Z',
  origin_link_id: 'deepseek-trusted-link', study_id: 'deepseek-study-topic',
  messages: [{ id: 'original-answer', role: 'assistant', content: '第42题原选项与批改全文_END', status: 'completed', create_at: '', sources: [], model_key: 'sol' }],
}

function Picker({ options }: { options: AIModelOption[] }) {
  const [value, setValue] = useState<AIModelKey>('sol')
  return <><input aria-label="未发送草稿" defaultValue="保留正在编辑的问题" /><AIModelPicker value={value} options={options} label="选择模型" title="选择后续模型" unavailableLabel="模型未启用" disabled={false} onChange={setValue} /></>
}

function SharedStudyPicker() {
  const [modelKey, setModelKey] = useState<AIModelKey>('sol'), [conversation, setConversation] = useState(original)
  const [overview, setOverview] = useState<AIOverview | null>({ model: 'sol-fixture', models: [...builtin, deepseek], memory: '', daily_limit: 50, used: 0, knowledge_documents: 0, private_knowledge_enabled: true, conversations: [original] })
  const alive = useRef(true), conversationCache = useRef(new Map([[original.id, original]])), modelChoice = useRef<{ revision: number; pending: AIModelKey | null }>({ revision: 0, pending: null })
  const routing = useAICloudChatRouting({ alive, conversationCache, cacheConversation: next => { conversationCache.current.set(next.id, next); setConversation(next) }, setOverview, setModelKey, modelChoice, onError: vi.fn() })
  return <><input aria-label="未发送草稿" defaultValue="保留正在编辑的问题" /><AIModelPicker value={modelKey} options={overview?.models || []} label="选择模型" title="选择后续模型" unavailableLabel="模型未启用" disabled={routing.modelBusy} onChange={key => { void routing.selectChatModel(original.id, key, original.origin_link_id) }} /><output>{conversation.id}|{conversation.study_id}|{conversation.origin_link_id}|{conversation.messages?.map(message => message.content).join('')}</output></>
}

beforeEach(() => {
  setLocale('zh-CN')
  saveSession('admin', { token: 'deepseek-synthetic-token', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
})
afterEach(() => { cleanup(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks() })

it('reveals a server-added DeepSeek option and preserves its registered ID and the input draft', () => {
  const view = render(<Picker options={builtin} />)
  view.rerender(<Picker options={[...builtin, deepseek]} />)
  fireEvent.click(screen.getByRole('button', { name: '选择模型' }))
  fireEvent.click(screen.getByRole('option', { name: 'DeepSeek deepseek-fixture' }))
  expect(screen.getByRole('button', { name: '选择模型' }).getAttribute('data-model-key')).toBe('deepseek')
  expect(screen.getByRole('button', { name: '选择模型' }).textContent).toBe('deepseek-fixture')
  expect((screen.getByLabelText('未发送草稿') as HTMLInputElement).value).toBe('保留正在编辑的问题')
  fireEvent.click(screen.getByRole('button', { name: '选择模型' }))
  expect(screen.getByRole('option', { name: 'DeepSeek deepseek-fixture' }).getAttribute('aria-selected')).toBe('true')
  expect(screen.getByRole('option', { name: 'Sol sol-fixture' })).toBeTruthy()
})

it('persists DeepSeek on the same shared study chat without changing the topic, source or original answer', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ code: 200, data: { ...original, model_key: 'deepseek', messages: [], update_at: '2026-12-29T10:00:01Z' } }), { headers: { 'Content-Type': 'application/json' } })))
  render(<SharedStudyPicker />)
  fireEvent.click(screen.getByRole('button', { name: '选择模型' }))
  fireEvent.click(screen.getByRole('option', { name: 'DeepSeek deepseek-fixture' }))
  await waitFor(() => expect(screen.getByRole('button', { name: '选择模型' }).getAttribute('data-model-key')).toBe('deepseek'))
  expect(fetch).toHaveBeenCalledOnce()
  const [url, options] = vi.mocked(fetch).mock.calls[0]!
  expect(String(url)).toContain('/admin/ai/chat/model')
  expect(JSON.parse(options!.body as string)).toEqual({ conversation_id: original.id, model_key: 'deepseek', origin_link_id: original.origin_link_id })
  expect((options!.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer deepseek-synthetic-token')
  expect(screen.getByRole('status').textContent).toBe('deepseek-study-chat|deepseek-study-topic|deepseek-trusted-link|第42题原选项与批改全文_END')
  expect((screen.getByLabelText('未发送草稿') as HTMLInputElement).value).toBe('保留正在编辑的问题')
})
