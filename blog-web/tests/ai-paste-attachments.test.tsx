import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'

let root: Root, container: HTMLDivElement
const thread = {
  id: 'paste-thread-0001',
  title: '长文分析',
  updated_at: '2026-12-22T10:00:00Z',
  total_messages: 1,
  next_before: 0,
  messages: [{ id: 'existing-user', role: 'user', content: '原聊天', status: 'completed', sources: [] }],
}
const overview = {
  model: 'fixture',
  private_knowledge_enabled: true,
  conversations: [],
  memory: '',
  daily_limit: 50,
  used: 0,
  knowledge_documents: 0,
}
const bridge = {
  device_id: 'paired-device-0001',
  device_name: 'PC',
  online: true,
  thread_ids: [thread.id],
  jobs: [],
  files_enabled: true,
}
const reply = (data: unknown, code = 200, msg = '') => new Response(JSON.stringify({ code, data, msg }))

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  clearSession('user')
  clearSession('admin')
  setLocale('zh-CN')
  saveSession('admin', { token: 'paste-owner-fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount())
  container.remove()
  clearSession('admin')
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const setQuestion = async (value: string) => {
  const input = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
}

const pasteText = async (text: string) => {
  const input = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  const event = new Event('paste', { bubbles: true, cancelable: true }) as Event & { clipboardData: { getData: (type: string) => string } }
  Object.defineProperty(event, 'clipboardData', {
    configurable: true,
    value: { getData: (type: string) => type === 'text/plain' ? text : '' },
  })
  await act(async () => { input.dispatchEvent(event) })
  return event
}

it('auto-packages pasted text over 4000 runes into .md or .txt in web chat while keeping short draft text', async () => {
  const sentPayloads: Record<string, unknown>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
    if (url.endsWith('/bridge')) return reply(bridge)
    if (url.includes('/overview')) return reply(overview)
    if (url.includes('/imports')) return reply([thread])
    if (url.includes('/link/list')) return reply({ links: [] })
    if (url.endsWith('/ai/send')) {
      const payload = JSON.parse(String(options?.body || '{}')) as Record<string, unknown>
      sentPayloads.push(payload)
      return reply({
        id: payload.conversation_id,
        title: '新建对话',
        context_mode: 'general',
        update_at: '2026-12-22T10:01:00Z',
        messages: [{ id: 'msg-1', role: 'user', content: payload.content, attachments: payload.attachments, status: 'completed', sources: [] }],
      })
    }
    throw new Error('Unexpected request: ' + url)
  }))

  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await setQuestion('帮我总结重点：')

  // 不超过 4000 字时保持普通粘贴行为，不自动封装。
  const shortEvent = await pasteText('字'.repeat(4000))
  expect(shortEvent.defaultPrevented).toBe(false)
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)

  // 超过 4000 字的 Markdown 内容自动封装为 .md 附件，并保留已有草稿。
  const mdText = '# 会议纪要\n\n' + '内容'.repeat(2100)
  const mdEvent = await pasteText(mdText)
  expect(mdEvent.defaultPrevented).toBe(true)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('帮我总结重点：')
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('pasted-text-1.md')
  expect(container.textContent).toContain('粘贴内容超过 4000 字，已自动封装为附件 pasted-text-1.md。')

  // 再粘贴一段纯文本，自动封装为 .txt。
  const txtText = '普通记录'.repeat(1100)
  const txtEvent = await pasteText(txtText)
  expect(txtEvent.defaultPrevented).toBe(true)
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(2)
  expect(container.textContent).toContain('pasted-text-1.txt')

  // 移除 .txt 后状态提示同步消失。
  await act(async () => {
    container.querySelector<HTMLButtonElement>('[aria-label="移除附件 pasted-text-1.txt"]')?.click()
  })
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  expect(container.textContent).not.toContain('已自动封装为附件')

  // 发送时带上草稿和封装后的 .md 文件。
  await act(async () => {
    container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
  })
  expect(sentPayloads).toHaveLength(1)
  expect(sentPayloads[0]).toMatchObject({
    content: '帮我总结重点：',
    attachments: [{ name: 'pasted-text-1.md', media_type: 'text/plain', data: mdText }],
  })
})

it('packages pasted long text over 4000 runes into a real File attachment in Codex original chat', async () => {
  const uploadedFiles: { name: string; type: string; text: string }[] = []
  let resolveQueued!: () => void
  const queued = new Promise<void>(resolve => { resolveQueued = resolve })
  vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
    if (url.endsWith('/bridge')) return reply(bridge)
    if (url.includes('/overview')) return reply(overview)
    if (url.includes('/imports')) return reply([thread])
    if (url.includes('/import?')) return reply(thread)
    if (url.includes('/link/list')) return reply({ links: [] })
    if (url.includes('/bridge/attachment')) {
      const form = options?.body as FormData
      const file = form.get('file') as File
      const text = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader()
        reader.onload = () => resolve(String(reader.result || ''))
        reader.onerror = () => reject(reader.error)
        reader.readAsText(file)
      })
      uploadedFiles.push({ name: file.name, type: file.type, text })
      return reply({
        id: form.get('id'),
        name: file.name,
        media_type: file.type || 'text/plain',
        size: file.size,
        sha256: 'b'.repeat(64),
      })
    }
    if (url.includes('/bridge/send')) {
      const body = JSON.parse(String(options?.body || '{}')) as Record<string, unknown>
      resolveQueued()
      return reply({ ...body, executor: 'desktop', status: 'queued', attachments: [], message: '' })
    }
    throw new Error('Unexpected request: ' + url)
  }))

  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())

  // Codex 原聊天支持最大 5 MB 原文件，超过 12000 字也能封装为单个文件上传。
  const longLog = 'log-line\n'.repeat(2000)
  const pasteEvent = await pasteText(longLog)
  expect(pasteEvent.defaultPrevented).toBe(true)
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('pasted-text-1.txt')

  await act(async () => {
    container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await queued
  })
  expect(uploadedFiles).toHaveLength(1)
  expect(uploadedFiles[0]).toEqual({ name: 'pasted-text-1.txt', type: 'text/plain', text: longLog })
})
