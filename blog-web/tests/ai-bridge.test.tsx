import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import * as attachmentTools from '../src/lib/aiAttachments'

let root: Root, container: HTMLDivElement
const local = { id: 'import-00000000001', title: '本地项目讨论', updated_at: '2026-11-07T08:00:00Z', total_messages: 1, next_before: 0, messages: [{ id: 'u1', role: 'user', status: 'completed', content: '项目问题', sources: [] }] }
const reply = (data: unknown) => new Response(JSON.stringify({ code: 200, data }))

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
const click = async (text: string) => { await act(async () => Array.from(container.querySelectorAll('button')).find(button => button.textContent === text)!.click()) }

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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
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
  expect(menu.textContent).toContain('电脑接续暂时只支持文字')
  expect(input.value).toBe('接着修改项目')
  expect(requests).toHaveLength(1); expect(vi.mocked(fetch).mock.calls).toHaveLength(readsBeforeMenu)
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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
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

it('defaults a saved web copy to its original Codex chat and preserves explicit web continuation', async () => {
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
    if (url.includes('/imports')) return reply([])
    if (url.includes('/import?')) return reply(original)
    if (url.includes('/conversation?')) { webReads++; return reply(legacy) }
    if (url.endsWith('/send')) { webRequests.push(JSON.parse(options.body as string)); return reply(legacy) }
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar nav[aria-label="历史对话"] button')!.click())
  expect(container.textContent).toContain('原聊天已有回答')
  expect(container.textContent).not.toContain('网页旧失败记录')
  expect(webReads).toBe(0); expect(container.querySelector('.ai-quota')).toBeNull()
  await changeQuestion('连接测试'); await submitQuestion()
  expect(pcRequests).toHaveLength(1)
  expect(pcRequests[0]).toMatchObject({ thread_id: local.id, content: '连接测试' })
  expect(webRequests).toHaveLength(0)
  await click('查看网页副本')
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

it('polls an original outside the recent list and does not clear bridge failures with web polling', async () => {
  vi.useFakeTimers()
  const attempts: Record<string, string>[] = []
  let originalContent = '原聊天第一条回答', originalReads = 0, webReads = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/send')) { attempts.push(JSON.parse(options.body as string)); return new Response(JSON.stringify({ code: 500, data: null })) }
    if (url.endsWith('/bridge')) return reply(paired())
    if (url.includes('/overview')) return reply(ownerOverview([legacy]))
    if (url.includes('/imports')) return reply([])
    if (url.includes('/import?')) { originalReads++; return reply({ ...local, messages: [{ ...local.messages[0], content: originalContent }] }) }
    if (url.includes('/conversation?')) { webReads++; return reply(legacy) }
    throw new Error('unexpected request: ' + url)
  }))
  await openView()
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar nav[aria-label="历史对话"] button')!.click())
  expect(originalReads).toBeGreaterThan(0); expect(container.textContent).toContain('原聊天第一条回答')
  await changeQuestion('继续原聊天'); await submitQuestion()
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toBe('服务暂时不可用，请稍后重试。')
  const before = originalReads; originalContent = '电脑同步的新回答'
  await act(async () => { await vi.advanceTimersByTimeAsync(5000) })
  expect(originalReads).toBeGreaterThan(before); expect(container.textContent).toContain('电脑同步的新回答')
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toBe('服务暂时不可用，请稍后重试。')
  expect(webReads).toBe(0)
  await submitQuestion()
  expect(attempts).toHaveLength(2); expect(attempts[1]).toEqual(attempts[0])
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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
  await changeQuestion('已排队的原聊天消息'); await submitQuestion()
  expect(requests).toHaveLength(1)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')!.value).toBe('')
  expect(container.querySelector('.ai-bridge-job')?.textContent).toContain('已排队的原聊天消息')
  expect(container.querySelector('.ai-bridge-job')?.textContent).toContain('等待电脑处理')
  expect(container.querySelector('.ai-composer [role="alert"]')).toBeNull()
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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
  const menu = container.querySelector<HTMLDetailsElement>('.ai-attach-menu')!
  const readsBeforeMenu = vi.mocked(fetch).mock.calls.length
  await act(async () => menu.querySelector<HTMLElement>('summary')!.click())
  expect(menu.open).toBe(true)
  expect(menu.textContent).toContain('电脑接续暂时只支持文字')
  expect(menu.textContent).toContain('网页副本由网站模型回答，不会同步到 Codex 原聊天。')
  expect(Array.from(menu.querySelectorAll('button')).some(button => button.textContent === '照片或文件')).toBe(false)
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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
  await changeQuestion('相同的提问'); await submitQuestion()
  await act(async () => container.querySelectorAll<HTMLButtonElement>('.ai-import-rail nav button')[1]!.click())
  await submitQuestion()
  expect(attempts).toHaveLength(2); expect(attempts[0]?.thread_id).toBe(local.id)
  expect(attempts[1]?.thread_id).toBe(other.id); expect(attempts[1]?.id).not.toBe(attempts[0]?.id)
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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
  await changeQuestion('正在编辑、尚未拿到回执的问题'); await submitQuestion()
  await click('专注阅读')
  expect(container.querySelector('.ai-page')?.getAttribute('data-reading')).toBe('true')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('正在编辑、尚未拿到回执的问题')
  expect(container.querySelector('pre code')?.textContent).toBe(code + '\n')
  await click('继续提问')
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
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
  const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
  Object.defineProperties(pane, {
    clientHeight: { configurable: true, value: 300 },
    scrollHeight: { configurable: true, get: () => container.querySelectorAll('.ai-message').length * 400 },
    scrollTop: { configurable: true, writable: true, value: 0 },
  })
  await act(async () => { pane.dispatchEvent(new Event('scroll')); pane.dispatchEvent(new Event('scroll')) })
  expect(olderReads).toBe(1)
  await act(async () => { resolveOlder(reply({ ...local, total_messages: 4, next_before: 0, messages: older })); await olderResponse })
  expect(container.querySelectorAll('.ai-message')).toHaveLength(4)
  expect(pane.scrollTop).toBe(800)
  expect(container.querySelector('.ai-jump-latest')?.textContent).toContain('最新消息')
})
