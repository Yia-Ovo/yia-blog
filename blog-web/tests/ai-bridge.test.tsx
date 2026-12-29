import { act, useState } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { AIWorkspaceLayoutContext } from '../src/components/AIWorkspaceLayoutContext'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import * as attachmentTools from '../src/lib/aiAttachments'

let root: Root, container: HTMLDivElement
const local = { id: 'import-00000000001', title: '本地项目讨论', updated_at: '2026-11-07T08:00:00Z', total_messages: 1, next_before: 0, messages: [{ id: 'u1', role: 'user', status: 'completed', content: '项目问题', sources: [] }] }
const reply = (data: unknown, code = 200) => new Response(JSON.stringify({ code, data }))

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  saveSession('admin', { token: 'owner-fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => { await act(async () => root.unmount()); container.remove(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })
const click = async (text: string) => { await act(async () => Array.from(document.querySelectorAll('button')).find(button => button.textContent === text)!.click()) }

it('keeps original-chat requests on the bridge route and retains their ID after a lost response', async () => {
  const requests: Record<string, string>[] = []
  const jobs: Record<string, string>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    expect((options.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer owner-fixture')
    if (url.includes('/bridge/send')) {
      const request = JSON.parse(options.body as string); requests.push(request)
      if (requests.length === 1) throw new TypeError('response lost')
      jobs.push({ ...request, status: 'queued', message: '' }); return reply(jobs[0])
    }
    if (url.endsWith('/bridge')) return reply({ device_id: 'device-00000000001', device_name: 'PC', online: false, thread_ids: [local.id], jobs })
    if (url.includes('/overview')) return reply({ model: 'gpt-6.1-sol', daily_limit: 50, used: 0, private_knowledge_enabled: true, knowledge_documents: 0, memory: '', conversations: [] })
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  expect(container.textContent).toContain('Codex 原聊天')
  expect(container.querySelector('.ai-quota')).toBeNull()
  expect(container.textContent).toContain('电脑离线，将由服务器回复')
  const input = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  await act(async () => { Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, '接着修改项目'); input.dispatchEvent(new Event('input', { bubbles: true })) })
  await act(async () => input.form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  const menu = container.querySelector<HTMLDetailsElement>('.ai-attach-menu')!
  const readsBeforeMenu = vi.mocked(fetch).mock.calls.length
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  expect(menu.open).toBe(true)
  expect(document.querySelector('.ai-attach-options')?.textContent).toContain('电脑接续暂时只支持文字')
  expect(input.value).toBe('接着修改项目')
  expect(requests).toHaveLength(1); expect(vi.mocked(fetch).mock.calls).toHaveLength(readsBeforeMenu)
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
  await act(async () => document.querySelector<HTMLButtonElement>('.ai-model-picker-options [data-model-key="default"]')!.click())
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toContain('上次发送结果尚未确认')
  expect(container.querySelector('[aria-label="选择模型"]')?.getAttribute('data-model-key')).toBe('codex')
  expect(requests).toHaveLength(1)
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  await click('切换到网页副本')
  expect(menu.open).toBe(false)
  expect(container.textContent).toContain('网页副本 · 不会同步到 Codex 原聊天')
  expect(input.value).toBe('接着修改项目')
  await click('在 Codex 原聊天继续')
  await act(async () => input.form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  expect(requests).toHaveLength(2); expect(requests[1]).toEqual(requests[0])
  expect(requests[0]).toMatchObject({ thread_id: local.id, content: '接着修改项目' })
  expect(input.value).toBe(''); expect(container.textContent).toContain('等待电脑处理')
})

it('shows server replies in the original timeline and preserves them after PC reconnects or replaces its snapshot', async () => {
  vi.useFakeTimers()
  const requests: Record<string, string>[] = []
  const jobs: Record<string, string>[] = []
  let online = false, originalText = '电脑已同步的旧问题'
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) {
      const request = JSON.parse(options.body as string); requests.push(request)
      const job = { ...request, executor: requests.length === 1 ? 'api' : 'desktop', status: requests.length === 1 ? 'running' : 'queued', message: '', created_at: '2026-11-24T03:00:00Z', updated_at: '2026-11-24T03:00:00Z' }
      jobs.push(job); return reply(job)
    }
    if (url.endsWith('/bridge')) return reply({ ...paired(jobs), online })
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply({ ...local, messages: [{ ...local.messages[0], content: originalText, create_at: '2026-11-24T01:00:00Z' }] })
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  await changeQuestion('我手机上的离线问题'); await submitQuestion()
  expect(requests).toHaveLength(1)
  expect(container.textContent).toContain('服务器回复')
  expect(container.querySelector('.ai-waiting')).not.toBeNull()
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  expect(container.querySelectorAll('.ai-bridge-job')).toHaveLength(0)
  jobs[0] = { ...jobs[0], status: 'completed', answer: '离线回答已保留，**无需重复执行**。', updated_at: '2026-11-24T03:00:10Z' }
  online = true; originalText = '电脑重新同步后的记录'
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(container.textContent).toContain('电脑重新同步后的记录')
  expect(container.querySelector('.ai-answer strong')?.textContent).toBe('无需重复执行')
  expect(container.querySelectorAll('.ai-message-assistant')).toHaveLength(1)
  expect(container.querySelector('.ai-waiting')).toBeNull()
  await changeQuestion('电脑上线后的新问题'); await submitQuestion()
  expect(requests).toHaveLength(2)
  expect(requests[1]).toMatchObject({ thread_id: local.id, content: '电脑上线后的新问题' })
  expect(requests[1]!.id).not.toBe(requests[0]!.id)
  expect(container.textContent).toContain('无需重复执行')
  expect(container.textContent).toContain('等待电脑处理')
})

it('uses the persisted executor when the online indicator changes and keeps API answers scoped to their thread', async () => {
  const apiJob = { id: 'offline-0000000001', thread_id: local.id, content: '已由服务器接收的问题', executor: 'api', status: 'completed', answer: '这是本会话保留的 API 回答', message: '', created_at: '2026-11-24T03:00:00Z', updated_at: '2026-11-24T03:00:10Z' }
  const otherJob = { ...apiJob, id: 'offline-0000000002', thread_id: 'other-thread-00001', answer: '另一个会话的私人回答' }
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply({ ...paired([apiJob, otherJob]), online: true })
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  expect(container.textContent).toContain('电脑在线')
  expect(container.textContent).toContain('服务器回复')
  expect(container.textContent).toContain('这是本会话保留的 API 回答')
  expect(container.textContent).not.toContain('另一个会话的私人回答')
  expect(container.textContent).not.toContain('已同步原会话')
})

it('does not generate a pairing code until the owner explicitly requests one', async () => {
  let pairs = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/bridge/pair')) { pairs++; return reply({ code: '1.one-time-pair-fixture', expires_at: '2026-11-08T02:00:00Z' }) }
    if (url.includes('/overview')) return reply({ model: 'gpt-6.1-sol', daily_limit: 50, used: 0, private_knowledge_enabled: true, knowledge_documents: 0, memory: '', conversations: [] })
    if (url.includes('/imports')) return reply([])
    return reply(null)
  }))
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  expect(pairs).toBe(0); await click('连接电脑'); await click('生成配对码')
  expect(pairs).toBe(1); expect(container.querySelector<HTMLInputElement>('#ai-pair-code')!.value).toBe('1.one-time-pair-fixture')
})

const legacy = {
  id: 'web-000000000001', title: '算法训练', context_mode: 'project',
  origin_import_id: local.id, update_at: local.updated_at,
  messages: [
    { id: 'web-u1', role: 'user', status: 'completed', content: '网页旧问题', sources: [] },
    { id: 'web-a1', role: 'assistant', status: 'failed', content: '网页旧失败记录', sources: [] },
  ],
}
const ownerOverview = (conversations: unknown[] = []) => ({
  model: 'gpt-6.1-sol', daily_limit: 50, used: 3,
  private_knowledge_enabled: true, knowledge_documents: 0, memory: '', conversations,
})
const paired = (jobs: unknown[] = [], thread_ids = [local.id]) => ({
  device_id: 'device-00000000001', device_name: 'PC', online: false, thread_ids, jobs,
})
const openView = async () => { await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>)) }
const changeQuestion = async (value: string) => {
  const input = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, value)
    input.dispatchEvent(new Event('input', { bubbles: true }))
  })
}
const submitQuestion = async () => {
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
}

it('opens each history source directly and preserves explicit continuation between web and Codex', async () => {
  const pcRequests: Record<string, string>[] = [], webRequests: Record<string, string>[] = [], jobs: Record<string, string>[] = []
  let webReads = 0
  const original = { ...local, title: '算法训练', messages: [{ ...local.messages[0], content: '原聊天已有回答' }] }
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) {
      const request = JSON.parse(options.body as string); pcRequests.push(request)
      const job = { ...request, status: 'queued', message: '' }; jobs.push(job); return reply(job)
    }
    if (url.endsWith('/bridge')) return reply(paired(jobs))
    if (url.includes('/overview')) return reply(ownerOverview([legacy]))
    if (url.includes('/imports')) return reply([original])
    if (url.includes('/import?')) return reply(original)
    if (url.includes('/conversation?')) { webReads++; return reply(legacy) }
    if (url.endsWith('/send')) { webRequests.push(JSON.parse(options.body as string)); return reply(legacy) }
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!.click())
  expect(container.textContent).toContain('原聊天已有回答')
  expect(container.textContent).not.toContain('网页旧失败记录')
  expect(webReads).toBe(0); expect(container.querySelector('.ai-quota')).toBeNull()
  await changeQuestion('连接测试'); await submitQuestion()
  expect(pcRequests).toHaveLength(1)
  expect(pcRequests[0]).toMatchObject({ thread_id: local.id, content: '连接测试' })
  expect(webRequests).toHaveLength(0)
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="web"]')!.click())
  expect(container.textContent).toContain('网页旧失败记录')
  expect(container.textContent).not.toContain('原聊天已有回答')
  expect(container.querySelector('.ai-quota')).not.toBeNull()
  await changeQuestion('只在网页继续'); await submitQuestion()
  expect(webRequests).toHaveLength(1)
  expect(webRequests[0]).toMatchObject({ conversation_id: legacy.id, import_id: local.id, content: '只在网页继续' })
  expect(pcRequests).toHaveLength(1)
  await click('在 Codex 原聊天继续')
  expect(container.textContent).toContain('原聊天已有回答')
  expect(container.textContent).not.toContain('网页旧失败记录')
})

it('waits for a confirmed original directory and keeps polling it after refresh failures', async () => {
  vi.useFakeTimers()
  const attempts: Record<string, string>[] = []
  let originalContent = '原聊天第一条回答', originalReads = 0, webReads = 0, verified = false
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) { attempts.push(JSON.parse(options.body as string)); return new Response(JSON.stringify({ code: 500, data: null })) }
    if (url.endsWith('/bridge')) return reply(paired())
    if (url.includes('/overview')) return reply(ownerOverview([legacy]))
    if (url.includes('/imports')) return verified ? reply([local]) : reply(null, 500)
    if (url.includes('/import?')) { originalReads++; return reply({ ...local, messages: [{ ...local.messages[0], content: originalContent }] }) }
    if (url.includes('/conversation?')) { webReads++; return reply(legacy) }
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  expect(container.querySelector('.ai-sidebar button[data-history-source="web"]')).toBeNull()
  expect(container.textContent).toContain('本地会话目录同步中')
  expect(originalReads).toBe(0)
  verified = true
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!.click())
  verified = false
  expect(originalReads).toBeGreaterThan(0); expect(container.textContent).toContain('原聊天第一条回答')
  await changeQuestion('继续原聊天'); await submitQuestion()
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toBe('服务暂时不可用，请稍后重试。')
  const before = originalReads; originalContent = '电脑同步的新回答'
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(originalReads).toBeGreaterThan(before); expect(container.textContent).toContain('电脑同步的新回答')
  expect(container.querySelector('.ai-composer [role="alert"]')).toBeNull()
  expect(webReads).toBe(0)
  await submitQuestion()
  expect(attempts).toHaveLength(2); expect(attempts[1]).toEqual(attempts[0])
})

it('shows the same local validation error again after the short notice has been dismissed', async () => {
  vi.useFakeTimers()
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/overview')) return reply({ model: 'gpt-6.1-sol', daily_limit: 50, used: 0, private_knowledge_enabled: false, knowledge_documents: 0, memory: '', conversations: [] })
    if (url.includes('/imports')) return reply([])
    return reply(null)
  }))
  await openView()
  await changeQuestion('问'.repeat(4001))
  await submitQuestion()
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toContain('问题最多 4000 字。')
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(container.querySelector('.ai-composer [role="alert"]')).toBeNull()
  await submitQuestion()
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toContain('问题最多 4000 字。')
})

it('retains an accepted queued message when the subsequent status refresh fails', async () => {
  let bridgeReads = 0
  const requests: Record<string, string>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) { const request = JSON.parse(options.body as string); requests.push(request); return reply({ ...request, status: 'queued', message: '' }) }
    if (url.endsWith('/bridge')) { if (++bridgeReads > 1) throw new TypeError('status refresh lost'); return reply(paired()) }
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  await changeQuestion('已排队的原聊天消息'); await submitQuestion()
  expect(requests).toHaveLength(1)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('')
  const pending = container.querySelector<HTMLDetailsElement>('.ai-bridge-pending')!
  expect(pending.open).toBe(false)
  expect(pending.querySelector('summary')?.textContent).toBe('待电脑处理记录（1）')
  await act(async () => pending.querySelector<HTMLElement>('summary')!.click())
  expect(pending.querySelector('li')?.textContent).toContain('已排队的原聊天消息')
  expect(pending.querySelector('li')?.textContent).toContain('等待电脑处理')
  expect(container.querySelector('.ai-composer [role="alert"]')).toBeNull()
})

it.each(['success', 'failure'])('keeps an accepted task when an older bridge poll returns a late %s', async outcome => {
  vi.useFakeTimers()
  let bridgeReads = 0
  let resolveOld!: (response: Response) => void, rejectOld!: (reason: unknown) => void
  const old = new Promise<Response>((resolve, reject) => { resolveOld = resolve; rejectOld = reject })
  const requests: Record<string, string>[] = [], jobs: Record<string, string>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) {
      const request = JSON.parse(options.body as string); requests.push(request)
      const job = { ...request, executor: 'api', status: 'running', message: '', created_at: '2026-12-12T01:00:00Z', updated_at: '2026-12-12T01:00:00Z' }
      jobs.push(job); return reply(job)
    }
    if (url.endsWith('/bridge')) {
      if (++bridgeReads === 2) return old
      return reply({ ...paired(jobs), online: jobs.length > 0 })
    }
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(bridgeReads).toBe(2)
  await changeQuestion('已经确认接收的新任务'); await submitQuestion()
  expect(bridgeReads).toBe(3)
  await act(async () => {
    if (outcome === 'success') resolveOld(reply(paired()))
    else rejectOld(new TypeError('late status failure'))
  })
  expect(requests).toHaveLength(1)
  expect(container.querySelector('.ai-bridge-open')?.textContent).toBe('电脑在线')
  expect(container.textContent).toContain('已经确认接收的新任务')
  expect(container.querySelector('.ai-waiting')).not.toBeNull()
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  expect(container.textContent).not.toContain('暂时无法读取电脑连接')
  expect(container.querySelector('.ai-composer [role="alert"]')).toBeNull()
})

it.each(['disabled', 'unmounted'])('cancels a manual bridge refresh when the workspace becomes %s', async change => {
  let bridgeReads = 0, sent = false
  let resolveManual!: (response: Response) => void, manualSignal: AbortSignal | undefined
  const manual = new Promise<Response>(resolve => { resolveManual = resolve })
  const completed = { id: 'web-manual-00001', title: '独立网页聊天', context_mode: 'general', model_key: 'default', messages: [] }
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/revoke')) return reply(null)
    if (url.endsWith('/bridge')) {
      if (++bridgeReads === 2) { manualSignal = options.signal as AbortSignal; return manual }
      return reply(paired())
    }
    if (url.endsWith('/send')) { sent = true; return reply(completed) }
    if (url.includes('/conversation')) return reply(completed)
    if (url.includes('/overview')) return reply({ ...ownerOverview(), private_knowledge_enabled: !sent })
    if (url.includes('/imports')) return reply([local])
    throw new Error('unexpected request: ' + url)
  }))
  await openView(); await click('电脑离线'); await click('解除电脑配对')
  expect(manualSignal?.aborted).toBe(false)
  if (change === 'disabled') { await changeQuestion('关闭项目能力后的网页问题'); await submitQuestion() }
  else await act(async () => root.unmount())
  expect(manualSignal?.aborted).toBe(true)
  await act(async () => resolveManual(reply({ ...paired(), online: true })))
  expect(container.querySelector('.ai-bridge-open')).toBeNull()
  expect(container.textContent).not.toContain('电脑在线')
})

it('allows reading unpaired original history but blocks sending without falling back to the website model', async () => {
  let posts = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (options.method === 'POST') posts++
    if (url.endsWith('/bridge')) return reply({ device_id: '', online: false, thread_ids: [], jobs: [] })
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  expect(container.textContent).toContain('项目问题'); await changeQuestion('不能发送的消息')
  expect(container.querySelector<HTMLButtonElement>('.ai-send')!.disabled).toBe(true)
  expect(container.textContent).toContain('请先连接电脑'); await submitQuestion(); expect(posts).toBe(0)
})

it('blocks original-chat attachments and preserves drafts in the explicitly chosen web copy', async () => {
  const prepare = vi.spyOn(attachmentTools, 'prepareAttachment').mockResolvedValue({ name: 'main.go', media_type: 'text/plain', data: 'package main' })
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply(paired())
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  const menu = container.querySelector<HTMLDetailsElement>('.ai-attach-menu')!
  const readsBeforeMenu = vi.mocked(fetch).mock.calls.length
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  expect(menu.open).toBe(true)
  expect(document.querySelector('.ai-attach-options')?.textContent).toContain('电脑接续暂时只支持文字')
  expect(document.querySelector('.ai-attach-options')?.textContent).toContain('网页副本由网站模型回答，不会同步到 Codex 原聊天。')
  expect(Array.from(document.querySelectorAll('.ai-attach-options button')).some(button => button.textContent === '照片或文件')).toBe(false)
  expect(vi.mocked(fetch).mock.calls).toHaveLength(readsBeforeMenu)
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  const attach = async () => {
    Object.defineProperty(picker, 'files', { configurable: true, value: [new File(['package main'], 'main.go')] })
    await act(async () => { picker.dispatchEvent(new Event('change', { bubbles: true })) })
  }
  await attach(); expect(prepare).not.toHaveBeenCalled()
  expect(container.textContent).toContain('电脑接续暂时只支持文字')
  await click('切换到网页副本'); expect(menu.open).toBe(false); await attach()
  expect(prepare).toHaveBeenCalledOnce(); expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('main.go')
  const originalButton = Array.from(container.querySelectorAll('button')).find(button => button.textContent === '在 Codex 原聊天继续')!
  expect(originalButton.disabled).toBe(true); await act(async () => originalButton.click())
  expect(container.querySelector('.ai-attachment-draft')).not.toBeNull()
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="移除附件 main.go"]')!.click())
  await click('在 Codex 原聊天继续')
  expect(container.textContent).toContain('项目问题'); expect(container.querySelector('.ai-quota')).toBeNull()
})

it('changes the request ID when the same text is sent to a different original chat', async () => {
  const other = { ...local, id: 'import-00000000002', title: '另一个原聊天' }
  const attempts: Record<string, string>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) { attempts.push(JSON.parse(options.body as string)); throw new TypeError('response lost') }
    if (url.endsWith('/bridge')) return reply(paired([], [local.id, other.id]))
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local, other])
    if (url.includes('/import?')) return reply(url.includes(other.id) ? other : local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  await changeQuestion('相同的提问'); await submitQuestion()
  await act(async () => container.querySelectorAll<HTMLButtonElement>('button[data-history-source="codex"]')[1]!.click())
  await submitQuestion()
  expect(attempts).toHaveLength(2); expect(attempts[0]?.thread_id).toBe(local.id)
  expect(attempts[1]?.thread_id).toBe(other.id); expect(attempts[1]?.id).not.toBe(attempts[0]?.id)
})

it('keeps synchronized messages in the chat and folds completed receipts into the connection dialog', async () => {
  vi.useFakeTimers()
  const question = '原聊天真实同步的问题'
  const answer = '原聊天真实同步的回答'
  const snapshot = { ...local, total_messages: 2, messages: [
    { ...local.messages[0], id: 'real-user', content: question, create_at: '2026-11-27T00:00:00Z' },
    { ...local.messages[0], id: 'real-assistant', role: 'assistant', content: '**' + answer + '**', create_at: '2026-11-27T00:00:01Z' },
  ] }
  const completed = { id: 'legacy-completed', thread_id: local.id, content: question, status: 'completed', message: '成功附加诊断不应重复展示', created_at: '2026-11-27T00:00:00Z', updated_at: '2026-11-27T00:00:01Z' }
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply(paired([completed]))
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([snapshot])
    if (url.includes('/import?')) return reply(snapshot)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  expect(container.querySelector('.ai-bridge-history')).toBeNull()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
  expect(pane.querySelectorAll('.ai-message')).toHaveLength(2)
  expect(pane.querySelector('.ai-message-user > p')?.textContent).toBe(question)
  expect(pane.querySelector('.ai-message-assistant .ai-answer strong')?.textContent).toBe(answer)
  expect(pane.querySelectorAll('.ai-bridge-job')).toHaveLength(0)
  expect(pane.textContent).not.toContain('已同步原会话')
  const readsBeforeDialog = vi.mocked(fetch).mock.calls.length
  await click('电脑离线')
  const dialog = container.querySelector<HTMLDialogElement>('.ai-bridge-dialog')!
  expect(dialog.open).toBe(true)
  const history = dialog.querySelector<HTMLDetailsElement>('.ai-bridge-history')!
  expect(history.open).toBe(false)
  expect(history.querySelector('summary')?.textContent).toBe('最近同步记录（1）')
  await act(async () => history.querySelector<HTMLElement>('summary')!.click())
  expect(history.open).toBe(true)
  expect(history.querySelectorAll('ol > li')).toHaveLength(1)
  expect(history.querySelector('li > p')?.textContent).toBe(question)
  expect(history.querySelectorAll('small')).toHaveLength(1)
  expect(history.querySelector('small')?.textContent).toBe('已同步原会话')
  expect(history.textContent).not.toContain(completed.message)
  expect(vi.mocked(fetch).mock.calls).toHaveLength(readsBeforeDialog)
})

it('groups pending tasks and scopes review and completed receipts to the selected original chat', async () => {
  vi.useFakeTimers()
  const states = [
    { status: 'queued', label: '等待电脑处理' }, { status: 'claimed', label: '电脑已领取' },
    { status: 'running', label: '电脑正在回答' }, { status: 'failed', label: '任务未完成' },
    { status: 'uncertain', label: '执行状态待本机核对' },
  ]
  const active = states.map(item => ({ id: 'active-' + item.status, thread_id: local.id, executor: 'desktop', status: item.status, content: '尚需处理 ' + item.status, message: item.status === 'failed' ? '失败原因仍然可见' : '', created_at: '2026-11-27T00:00:00Z', updated_at: '2026-11-27T00:00:01Z' }))
  const completed = Array.from({ length: 15 }, (_, index) => ({ id: 'completed-' + index, thread_id: local.id, executor: 'desktop', status: 'completed', content: '已完成问题 ' + index, message: '不展示的成功诊断', created_at: new Date(Date.UTC(2026, 10, 27, 0, index)).toISOString(), updated_at: new Date(Date.UTC(2026, 10, 27, 0, index, 1)).toISOString() }))
  const other = { ...completed[0], id: 'other-completed', thread_id: 'other-original-0001', content: '其他原聊天的完成回执' }
  const api = { ...completed[0], id: 'api-completed', executor: 'api', content: 'API 问题不属于电脑同步记录', answer: 'API 回答仍在当前主聊天' }
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply(paired([...active, ...completed, other, api]))
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
  const tasks = Array.from(pane.querySelectorAll('.ai-bridge-job'))
  expect(tasks).toHaveLength(0)
  const pending = pane.querySelector<HTMLDetailsElement>('.ai-bridge-pending')!
  expect(pending.open).toBe(false)
  expect(pending.querySelector('summary')?.textContent).toBe('待电脑处理记录（3）')
  await act(async () => pending.querySelector<HTMLElement>('summary')!.click())
  const waitingRows = Array.from(pending.querySelectorAll('ol > li'))
  expect(waitingRows).toHaveLength(3)
  for (const [index, item] of active.slice(0, 3).reverse().entries()) {
    expect(waitingRows[index]?.querySelector('p')?.textContent).toBe(item.content)
    expect(waitingRows[index]?.querySelector('small')?.textContent).toBe(states.find(state => state.status === item.status)?.label)
  }
  expect(pane.textContent).not.toContain('失败原因仍然可见')
  expect(pane.textContent).toContain(local.messages[0]!.content)
  expect(pane.textContent).toContain(api.answer)
  expect(tasks.map(task => task.textContent).join('')).not.toContain('已完成问题')
  const readsBeforeDialog = vi.mocked(fetch).mock.calls.length
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 2')
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-open')!.click())
  const review = container.querySelector<HTMLDetailsElement>('.ai-bridge-dialog .ai-bridge-review')!
  expect(review.open).toBe(false)
  expect(review.querySelector('summary')?.textContent).toBe('待核对记录（2）')
  await act(async () => review.querySelector<HTMLElement>('summary')!.click())
  expect(review.querySelectorAll('ol > li')).toHaveLength(2)
  expect(review.textContent).toContain('尚需处理 failed')
  expect(review.textContent).toContain('尚需处理 uncertain')
  expect(review.textContent).toContain('失败原因仍然可见')
  const history = container.querySelector<HTMLDetailsElement>('.ai-bridge-dialog .ai-bridge-history')!
  expect(history.open).toBe(false)
  expect(history.querySelector('summary')?.textContent).toBe('最近同步记录（10）')
  await act(async () => history.querySelector<HTMLElement>('summary')!.click())
  const records = Array.from(history.querySelectorAll('ol > li'))
  expect(records).toHaveLength(10)
  expect(records.map(record => record.querySelector('p')?.textContent)).toEqual([
    '已完成问题 14', '已完成问题 13', '已完成问题 12', '已完成问题 11', '已完成问题 10',
    '已完成问题 9', '已完成问题 8', '已完成问题 7', '已完成问题 6', '已完成问题 5',
  ])
  expect(records.every(record => record.querySelectorAll('small').length === 1 && record.querySelector('small')?.textContent === '已同步原会话')).toBe(true)
  expect(history.textContent).not.toContain(other.content)
  expect(history.textContent).not.toContain(api.content)
  expect(history.textContent).not.toContain(api.answer)
  expect(history.textContent).not.toContain('不展示的成功诊断')
  expect(vi.mocked(fetch).mock.calls).toHaveLength(readsBeforeDialog)
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="关闭电脑连接"]')!.click())
  await click('新建网页副本')
  expect(container.querySelector('.ai-bridge-history')).toBeNull()
  expect(container.querySelector('.ai-bridge-review')).toBeNull()
  expect(container.querySelector('.ai-bridge-review-count')).toBeNull()
  expect(container.querySelector('.ai-bridge-pending')).toBeNull()
})

it('keeps sixteen historical desktop receipts out of the chat while all failed questions and diagnostics remain readable', async () => {
  const reviewJobs = Array.from({ length: 10 }, (_, index) => ({
    id: 'historical-' + index, thread_id: local.id, executor: 'desktop', status: index < 8 ? 'failed' : 'uncertain',
    content: '旧问题 ' + index, message: index < 8 ? '任务超时请求停止，请在本机检查 ' + index : '待电脑核对 ' + index,
    attachments: [{ id: 'old-file-' + index, name: `原文件-${index}.pdf`, media_type: 'application/pdf', size: 4, sha256: 'a'.repeat(64) }],
    created_at: '2026-11-26T00:00:00Z', updated_at: '2026-11-26T00:00:01Z',
  }))
  const completed = Array.from({ length: 6 }, (_, index) => ({ ...reviewJobs[0], id: 'completed-old-' + index, content: '已完成旧问题 ' + index, status: 'completed', message: '不重复展示的成功说明' }))
  const other = { ...reviewJobs[0], id: 'foreign-review', thread_id: 'other-original-0001', content: '其他聊天的待核对问题' }
  const api = { ...reviewJobs[0], id: 'api-history', executor: 'api', status: 'completed', content: '网站模型的真实问题', answer: '网站模型的真实回答保持可见' }
  const jobs = [...reviewJobs, ...completed, other, api]
  const before = JSON.stringify(jobs)
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply(paired(jobs))
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
  expect(pane.querySelector('.ai-bridge-job')).toBeNull()
  expect(pane.querySelector('.ai-bridge-pending')).toBeNull()
  expect(pane.textContent).toContain(local.messages[0]!.content)
  expect(pane.textContent).toContain(api.answer)
  expect(pane.textContent).not.toContain('旧问题')
  expect(pane.textContent).not.toContain('任务超时请求停止')
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 10')
  const readsBeforeDialog = vi.mocked(fetch).mock.calls.length
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-open')!.click())
  const review = container.querySelector<HTMLDetailsElement>('.ai-bridge-review')!
  expect(review.open).toBe(false)
  expect(review.querySelector('summary')?.textContent).toBe('待核对记录（10）')
  await act(async () => review.querySelector<HTMLElement>('summary')!.click())
  expect(review.querySelectorAll('ol > li')).toHaveLength(10)
  for (const job of reviewJobs) {
    expect(review.textContent).toContain(job.content)
    expect(review.textContent).toContain(job.message)
    expect(review.textContent).toContain(job.attachments[0]!.name)
  }
  expect(review.textContent).toContain('任务未完成')
  expect(review.textContent).toContain('执行状态待本机核对')
  expect(review.textContent).not.toContain(other.content)
  expect(review.textContent).not.toContain(api.content)
  expect(review.querySelectorAll('.ai-bridge-review-actions button')).toHaveLength(reviewJobs.length * 2)
  expect(container.querySelector('.ai-bridge-history summary')?.textContent).toBe('最近同步记录（6）')
  expect(vi.mocked(fetch).mock.calls).toHaveLength(readsBeforeDialog)
  expect(JSON.stringify(jobs)).toBe(before)
})

it('moves a failed pending question into review without clearing a file draft or retrying the task', async () => {
  vi.useFakeTimers()
  const jobs = [{ id: 'current-job-00001', thread_id: local.id, executor: 'desktop', status: 'running', content: '待处理的真实问题', message: '电脑正在处理这段对话，稍后继续', attachments: [{ id: 'current-file-0001', name: '原附件.pdf', media_type: 'application/pdf', size: 4, sha256: 'a'.repeat(64) }], created_at: local.updated_at, updated_at: local.updated_at }]
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply({ ...paired(jobs), files_enabled: true })
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  await changeQuestion('还未发送的草稿')
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  Object.defineProperty(picker, 'files', { configurable: true, value: [new File(['draft bytes'], '新草稿.pdf', { type: 'application/pdf' })] })
  await act(async () => picker.dispatchEvent(new Event('change', { bubbles: true })))
  const pending = container.querySelector<HTMLDetailsElement>('.ai-bridge-pending')!
  expect(pending.open).toBe(false)
  expect(pending.querySelector('summary')?.textContent).toBe('待电脑处理记录（1）')
  await act(async () => pending.querySelector<HTMLElement>('summary')!.click())
  expect(pending.textContent).toContain(jobs[0]!.content)
  expect(pending.textContent).toContain(jobs[0]!.message)
  expect(pending.textContent).toContain('原附件.pdf')
  jobs[0] = { ...jobs[0]!, status: 'failed', message: '任务超时请求停止，请在本机检查' }
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(container.querySelector('.ai-bridge-pending')).toBeNull()
  expect(container.querySelector('.ai-bridge-review-count')?.textContent).toBe('待核对 1')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('还未发送的草稿')
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('新草稿.pdf')
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-open')!.click())
  const review = container.querySelector<HTMLDetailsElement>('.ai-bridge-review')!
  await act(async () => review.querySelector<HTMLElement>('summary')!.click())
  expect(review.textContent).toContain('待处理的真实问题')
  expect(review.textContent).toContain('原附件.pdf')
  expect(review.textContent).toContain('任务超时请求停止，请在本机检查')
  expect(vi.mocked(fetch).mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
})

it('keeps successful bridge file capability when directory polling fails and preserves the original request ID', async () => {
  vi.useFakeTimers()
  let failDirectory = false, filesEnabled = false
  const requests: Record<string, string>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) {
      const body = JSON.parse(options.body as string); requests.push(body)
      if (requests.length === 1) throw new TypeError('receipt lost')
      return reply({ ...body, status: 'queued', executor: 'desktop', message: '' })
    }
    if (url.endsWith('/bridge')) return reply({ ...paired(), files_enabled: filesEnabled })
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return failDirectory ? reply(null, 500) : reply([local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  await changeQuestion('轮询后保留的原问题'); await submitQuestion()
  expect(requests).toHaveLength(1)
  await act(async () => container.querySelector<HTMLElement>('.ai-attach-menu summary')!.click())
  expect(document.querySelector('.ai-attach-options')?.textContent).toContain('电脑同步需要更新')
  failDirectory = true; filesEnabled = true
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('轮询后保留的原问题')
  expect(document.querySelector('.ai-attach-options')?.textContent).toContain('照片或文件')
  expect(document.querySelector('.ai-attach-options')?.textContent).not.toContain('切换到网页副本')
  expect(requests).toHaveLength(1)
  await submitQuestion()
  expect(requests).toHaveLength(2)
  expect(requests[1]).toEqual(requests[0])
})

it('keeps a successful updated directory when bridge polling fails without clearing the question draft', async () => {
  vi.useFakeTimers()
  let failBridge = false
  const updated = { ...local, id: 'new-original-00001', title: '刚同步的新聊天' }
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return failBridge ? reply(null, 500) : reply({ ...paired(), files_enabled: true })
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply(failBridge ? [local, updated] : [local])
    if (url.includes('/import?')) return reply(local)
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  await changeQuestion('目录刷新仍保留的草稿')
  failBridge = true
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(container.querySelector('.ai-sidebar nav[aria-label="历史对话"]')?.textContent).toContain(updated.title)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('目录刷新仍保留的草稿')
  expect(container.querySelector('.ai-import-banner')?.textContent).toContain('暂时无法读取电脑连接')
  expect(vi.mocked(fetch).mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
})

it('preserves the draft and original request receipt when entering and leaving reading mode', async () => {
  const requests: Record<string, string>[] = []
  const code = '\t\tfor left := 0; left + veryLongWindowLength <= len(values); left++ {\n\t\t\t// 长代码的内容与缩进仍完整保留\n\t\t}'
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) { requests.push(JSON.parse(options.body as string)); throw new TypeError('receipt lost') }
    if (url.endsWith('/bridge')) return reply(paired())
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply({ ...local, messages: [{ ...local.messages[0], role: 'assistant', content: '```go\n' + code + '\n```' }] })
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  await changeQuestion('正在编辑、尚未拿到回执的问题'); await submitQuestion()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-reading-toggle[aria-label="专注阅读"]')!.click())
  expect(container.querySelector('.ai-page')?.getAttribute('data-reading')).toBe('true')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('正在编辑、尚未拿到回执的问题')
  expect(container.querySelector('pre code')?.textContent).toBe(code + '\n')
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-reading-toggle[aria-label="继续提问"]')!.click())
  expect(container.querySelector('.ai-page')?.hasAttribute('data-reading')).toBe(false)
  await submitQuestion()
  expect(requests).toHaveLength(2); expect(requests[1]).toEqual(requests[0])
})

it('loads older messages once near the top and preserves the message position while prepending', async () => {
  let olderReads = 0
  let resolveOlder!: (response: Response) => void
  const olderResponse = new Promise<Response>(resolve => { resolveOlder = resolve })
  const newest = [{ ...local.messages[0], id: 'new-1', content: '当前第一页' }, { ...local.messages[0], id: 'new-2', content: '当前第二页' }]
  const older = [{ ...local.messages[0], id: 'old-1', content: '更早的第一条' }, { ...local.messages[0], id: 'old-2', content: '更早的第二条' }]
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply(paired())
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) {
      if (new URL(url, 'http://localhost').searchParams.get('before') === '2') { olderReads++; return olderResponse }
      return reply({ ...local, total_messages: 4, next_before: 2, messages: newest })
    }
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('button[data-history-source="codex"]')!.click())
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
  Object.defineProperties(pane, {
    clientHeight: { configurable: true, value: 300 },
    scrollHeight: { configurable: true, get: () => container.querySelectorAll('.ai-message').length * 400 },
    scrollTop: { configurable: true, writable: true, value: 200 },
  })
  await act(async () => {
    pane.dispatchEvent(new WheelEvent('wheel', { bubbles: true })); pane.dispatchEvent(new Event('scroll'))
    pane.scrollTop = 0; pane.dispatchEvent(new Event('scroll')); pane.dispatchEvent(new Event('scroll'))
  })
  expect(olderReads).toBe(1)
  await act(async () => { resolveOlder(reply({ ...local, total_messages: 4, next_before: 0, messages: older })); await olderResponse })
  expect(container.querySelectorAll('.ai-message')).toHaveLength(4)
  expect(pane.scrollTop).toBe(800)
  expect(container.querySelector('.ai-jump-latest')).toBeNull()
  await act(async () => { pane.dispatchEvent(new WheelEvent('wheel', { bubbles: true })); pane.scrollTop = 850; pane.dispatchEvent(new Event('scroll')) })
  expect(container.querySelector('.ai-jump-latest')).toBeNull()
  await act(async () => { pane.dispatchEvent(new WheelEvent('wheel', { bubbles: true })); pane.scrollTop = 940; pane.dispatchEvent(new Event('scroll')) })
  expect(container.querySelector('.ai-jump-latest')?.textContent).toContain('最新消息')
})

it('keeps the mobile records icon in the toolbar after hiding the processing notice', async () => {
  vi.stubGlobal('matchMedia', vi.fn((query: string) => ({ matches: query === '(max-width: 760px)', media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  const current = { id: 'mobile-running-01', thread_id: local.id, executor: 'desktop', status: 'running', content: '待电脑处理的原文', message: '', created_at: local.updated_at, updated_at: local.updated_at }
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply({ ...paired([current]), online: true })
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    if (url.includes('/link/list')) return reply({ links: [] })
    return reply(null)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!.click())
  await changeQuestion('保留原草稿')
  const trigger = container.querySelector<HTMLButtonElement>('.ai-chat-toolbar .ai-bridge-open-compact')!
  expect(trigger).not.toBeNull(); expect(trigger.closest('.ai-workspace-tools')).toBeNull()
  expect(container.querySelectorAll('#ai-bridge-dialog')).toHaveLength(1)
  await click('收起提示（保留状态）')
  expect(container.querySelector('.ai-bridge-live-status')).toBeNull()
  expect(container.querySelector('.ai-chat-toolbar .ai-bridge-open-compact')).toBe(trigger)
  await act(async () => trigger.click())
  expect(container.querySelector<HTMLDialogElement>('#ai-bridge-dialog')?.open).toBe(true)
  expect(container.querySelector('.ai-bridge-pending-records')?.textContent).toContain(current.content)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('保留原草稿')
  expect(vi.mocked(fetch).mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
})

it('keeps style and focus actions reachable from the narrow mobile menu without losing the draft', async () => {
  vi.stubGlobal('matchMedia', vi.fn((query: string) => ({ matches: ['(max-width: 760px)', '(max-width: 360px)'].includes(query), media: query, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/bridge')) return reply({ ...paired(), online: true })
    if (url.includes('/overview')) return reply(ownerOverview())
    if (url.includes('/imports')) return reply([local])
    if (url.includes('/import?')) return reply(local)
    if (url.includes('/link/list')) return reply({ links: [] })
    return reply(null)
  }))
  function View() {
    const [focusMode, setFocusMode] = useState(true)
    return <AIWorkspaceLayoutContext.Provider value={{ focusMode, setFocusMode }}><AIView /></AIWorkspaceLayoutContext.Provider>
  }
  await act(async () => root.render(<MemoryRouter><View /></MemoryRouter>))
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!.click())
  await changeQuestion('窄屏未发送草稿')
  expect(container.querySelector('.ai-chat-toolbar > .ai-style-toggle')).toBeNull()
  const menu = container.querySelector<HTMLDetailsElement>('.ai-workspace-tools')!
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  const style = menu.querySelector<HTMLButtonElement>('.ai-style-toggle')!, previous = style.dataset.style
  expect(style.textContent).toMatch(/冰青|素雅/)
  await act(async () => style.click())
  expect(menu.open).toBe(false); expect(style.dataset.style).not.toBe(previous)
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  await click('退出专注')
  expect(menu.open).toBe(false); expect(container.querySelector('.ai-page')?.getAttribute('data-focus')).toBeNull()
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  await click('进入专注')
  expect(menu.open).toBe(false); expect(container.querySelector('.ai-page')?.getAttribute('data-focus')).toBe('true')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('窄屏未发送草稿')
  expect(vi.mocked(fetch).mock.calls.some(([, options]) => options?.method === 'POST')).toBe(false)
})
