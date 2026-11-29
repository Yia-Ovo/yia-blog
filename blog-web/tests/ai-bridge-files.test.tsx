import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import { aiApi } from '../src/api/ai'
import { request } from '../src/api/http'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import * as attachmentTools from '../src/lib/aiAttachments'

let root: Root, container: HTMLDivElement
const thread = { id: 'original-file-thread-0001', title: '算法训练', updated_at: '2026-11-27T03:00:00Z', total_messages: 1, next_before: 0, messages: [{ id: 'existing-user', role: 'user', content: '原聊天', status: 'completed', sources: [] }] }
const overview = { model: 'fixture', private_knowledge_enabled: true, conversations: [], memory: '', daily_limit: 50, used: 0, knowledge_documents: 0 }
const bridge = (files_enabled: boolean | undefined = true, jobs: unknown[] = []) => ({ device_id: 'paired-device-0001', device_name: 'PC', online: false, thread_ids: [thread.id], jobs, files_enabled })
const reply = (data: unknown, code = 200, msg = '') => new Response(JSON.stringify({ code, data, msg }))
const metadata = (body: FormData) => {
  const file = body.get('file') as File
  return { id: body.get('id') as string, name: file.name, media_type: file.type || 'application/octet-stream', size: file.size, sha256: 'a'.repeat(64) }
}

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false } },
  })
  clearSession('user'); clearSession('admin'); setLocale('zh-CN')
  saveSession('admin', { token: 'file-owner-fixture', expire: '', data: { id: 1, role: 0, status: 1, avatar: '' } })
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => { await act(async () => root.unmount()); container.remove(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

const readBytes = (file: File) => new Promise<number[]>((resolve, reject) => {
  const reader = new FileReader()
  reader.onload = () => resolve(Array.from(new Uint8Array(reader.result as ArrayBuffer)))
  reader.onerror = () => reject(reader.error)
  reader.readAsArrayBuffer(file)
})
const click = async (text: string) => { await act(async () => Array.from(container.querySelectorAll('button')).find(button => button.textContent === text)!.click()) }
const submit = async () => { await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))) }
const changeQuestion = async (value: string) => {
  const input = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  await act(async () => { Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(input, value); input.dispatchEvent(new Event('input', { bubbles: true })) })
}
const chooseFiles = async (files: File[]) => {
  const input = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  Object.defineProperty(input, 'files', { configurable: true, value: files })
  await act(async () => { input.dispatchEvent(new Event('change', { bubbles: true })) })
}
const openOriginal = async () => {
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-import-rail nav button')!.click())
}
const normalFetch = (url: string, files_enabled: boolean | undefined = true, jobs: unknown[] = []) => {
  if (url.endsWith('/bridge')) return reply(bridge(files_enabled, jobs))
  if (url.includes('/overview')) return reply(overview)
  if (url.includes('/imports')) return reply([thread])
  if (url.includes('/import?')) return reply(thread)
  throw new Error('Unexpected request: ' + url)
}

it('uploads original documents and image bytes sequentially and queues a file-only message in the original chat', async () => {
  const files = [new File([new Uint8Array([0x25, 0x50, 0x44, 0x46, 0, 0xff])], '简历.pdf', { type: 'application/pdf' }), new File([new Uint8Array([0x50, 0x4b, 0, 1])], '报告.docx'), new File([new Uint8Array([0x89, 0x50, 0x4e, 0x47])], '截图.png', { type: 'image/png' })]
  const uploaded: ReturnType<typeof metadata>[] = [], jobs: unknown[] = [], requests: Record<string, unknown>[] = []
  let resolveQueued!: () => void
  const queued = new Promise<void>(resolve => { resolveQueued = resolve })
  let uploading = 0, peak = 0
  const modelPrepare = vi.spyOn(attachmentTools, 'prepareAttachment')
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/attachment')) {
      expect((options.headers as Record<string, string>)['Admin-Authorization']).toBe('Bearer file-owner-fixture')
      expect((options.headers as Record<string, string>)['Content-Type']).toBeUndefined()
      expect(options.body).toBeInstanceOf(FormData)
      const body = options.body as FormData, file = body.get('file') as File
      expect(body.get('thread_id')).toBe(thread.id)
      expect(file.name).toBe(files[uploaded.length]!.name)
      uploading++; peak = Math.max(peak, uploading)
      expect(await readBytes(file)).toEqual(await readBytes(files[uploaded.length]!))
      uploading--; const result = metadata(body); uploaded.push(result); return reply(result)
    }
    if (url.includes('/bridge/send')) {
      expect(uploaded).toHaveLength(3)
      const body = JSON.parse(options.body as string); requests.push(body)
      const job = { ...body, content: '请查看发送的附件。', executor: 'desktop', status: 'queued', attachments: uploaded, message: '' }; jobs.push(job); resolveQueued(); return reply(job)
    }
    return normalFetch(url, true, jobs)
  }))
  await openOriginal(); await chooseFiles(files)
  expect(container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')?.hasAttribute('accept')).toBe(false)
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(3)
  expect(container.querySelector<HTMLButtonElement>('.ai-send')?.disabled).toBe(false)
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })); await queued })
  expect(peak).toBe(1); expect(modelPrepare).not.toHaveBeenCalled()
  expect(requests).toHaveLength(1)
  expect(requests[0]).toMatchObject({ thread_id: thread.id, content: '', attachment_ids: uploaded.map(value => value.id) })
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)
  const pendingRecords = container.querySelector<HTMLDetailsElement>('.ai-bridge-pending')!
  expect(pendingRecords.open).toBe(false)
  expect(pendingRecords.querySelector('summary')?.textContent).toBe('待电脑处理记录（1）')
  await act(async () => pendingRecords.querySelector<HTMLElement>('summary')!.click())
  expect(pendingRecords.querySelector('li')?.textContent).toContain('简历.pdf · 报告.docx · 截图.png')
  expect(pendingRecords.querySelector('li')?.textContent).toContain('等待电脑处理')
  expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).endsWith('/ai/send'))).toBe(false)
})

it('retains file IDs after a lost upload and skips uploaded bytes when retrying a lost message receipt', async () => {
  const uploads: string[] = [], requests: Record<string, unknown>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/attachment')) {
      const body = options.body as FormData; uploads.push(body.get('id') as string)
      if (uploads.length === 1) throw new TypeError('upload receipt lost')
      return reply(metadata(body))
    }
    if (url.includes('/bridge/send')) {
      const body = JSON.parse(options.body as string); requests.push(body)
      if (requests.length === 1) throw new TypeError('message receipt lost')
      return reply({ ...body, executor: 'desktop', status: 'queued', message: '' })
    }
    return normalFetch(url)
  }))
  await openOriginal(); await chooseFiles([new File(['%PDF raw'], 'retry.pdf')]); await changeQuestion('查看这份文件')
  await submit()
  expect(requests).toHaveLength(0); expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('查看这份文件')
  await submit()
  expect(uploads).toHaveLength(2); expect(uploads[1]).toBe(uploads[0])
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('已上传，等待发送')
  await submit()
  expect(uploads).toHaveLength(2); expect(requests).toHaveLength(2); expect(requests[1]).toEqual(requests[0])
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)
})

it.each([false, true])('uploads retained file bytes under fresh IDs when only the question changes after an accepted message loses its receipt (unchanged retry: %s)', async unchangedRetry => {
  const bytes = [0x25, 0x50, 0x44, 0x46, 0, 0xff]
  const file = new File([new Uint8Array(bytes)], 'retained.pdf', { type: 'application/pdf' })
  const uploads: string[] = [], requests: { id: string; thread_id: string; content: string; attachment_ids: string[] }[] = []
  const stored = new Map<string, { attachment: ReturnType<typeof metadata>; thread: string; jobID: string; bytes: number[] }>()
  const jobs: { id: string; thread_id: string; content: string; attachment_ids: string[]; attachments: ReturnType<typeof metadata>[]; executor: string; status: string; message: string }[] = []
  const sendReached: (() => void)[] = []
  const sends = Array.from({ length: 3 }, () => new Promise<void>(resolve => { sendReached.push(resolve) }))
  const sendAt = async (index: number) => { await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })); await sends[index] }) }
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/attachment')) {
      const body = options.body as FormData, attachment = metadata(body)
      const uploadedBytes = await readBytes(body.get('file') as File)
      uploads.push(attachment.id)
      expect(uploadedBytes).toEqual(bytes)
      expect(attachment).toMatchObject({ name: file.name, media_type: file.type, size: file.size })
      stored.set(attachment.id, { attachment, thread: body.get('thread_id') as string, jobID: '', bytes: uploadedBytes })
      return reply(attachment)
    }
    if (url.includes('/bridge/send')) {
      const body = JSON.parse(options.body as string) as typeof requests[number]; requests.push(body)
      sendReached[requests.length - 1]!()
      const previous = jobs.find(value => value.id === body.id)
      if (previous) {
        if (previous.thread_id !== body.thread_id || previous.content !== body.content || JSON.stringify(previous.attachment_ids) !== JSON.stringify(body.attachment_ids)) return reply(null, 400, 'request ID already used')
        throw new TypeError('message receipt lost after acceptance')
      }
      // 对齐 Domain 的一次绑定：旧 job 的附件不能交给新 job。
      const files = body.attachment_ids.map(id => stored.get(id))
      if (files.some(value => !value || value.thread !== body.thread_id || (value.jobID && value.jobID !== body.id))) return reply(null, 403, 'Permission Error')
      for (const value of files) value!.jobID = body.id
      const job = { ...body, attachments: files.map(value => value!.attachment), executor: 'desktop', status: 'queued', message: '' }; jobs.push(job)
      if (jobs.length === 1) throw new TypeError('message receipt lost after acceptance')
      return reply(job)
    }
    return normalFetch(url, true, jobs)
  }))
  await openOriginal(); await chooseFiles([file]); await changeQuestion('原来的提问')
  await sendAt(0)
  expect(jobs).toHaveLength(1); expect(requests).toHaveLength(1); expect(uploads).toHaveLength(1)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('原来的提问')
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('retained.pdf')
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('已上传，等待发送')
  const originalJob = jobs[0]!, originalFileID = uploads[0]!
  if (unchangedRetry) {
    await sendAt(1)
    expect(uploads).toHaveLength(1); expect(requests[1]).toEqual(requests[0]); expect(jobs).toHaveLength(1)
    expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('原来的提问')
  }
  await changeQuestion('只修改提问，继续使用同一份文件')
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  await sendAt(unchangedRetry ? 2 : 1)
  expect(uploads).toHaveLength(2); expect(uploads[1]).not.toBe(originalFileID)
  expect(requests).toHaveLength(unchangedRetry ? 3 : 2); expect(requests[requests.length - 1]?.id).not.toBe(originalJob.id)
  expect(requests[requests.length - 1]).toMatchObject({ thread_id: thread.id, content: '只修改提问，继续使用同一份文件', attachment_ids: [uploads[1]] })
  expect(jobs).toHaveLength(2); expect(jobs.filter(value => value.id === originalJob.id)).toHaveLength(1)
  expect(stored.get(originalFileID)?.jobID).toBe(originalJob.id)
  expect(stored.get(uploads[1]!)?.jobID).toBe(jobs[1]?.id)
  expect(stored.get(originalFileID)?.bytes).toEqual(bytes); expect(stored.get(uploads[1]!)?.bytes).toEqual(bytes)
  expect(await readBytes(file)).toEqual(bytes)
  expect(container.querySelector('.ai-composer [role="alert"]')).toBeNull()
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('')
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)
})

it('retains successful uploads when another file has an invalid response and sends no partial attachment message', async () => {
  const uploads: { id: string; name: string }[] = [], requests: unknown[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/attachment')) {
      const body = options.body as FormData; uploads.push({ id: body.get('id') as string, name: (body.get('file') as File).name })
      return reply({ ...metadata(body), ...(uploads.length === 2 ? { id: 'wrong-file-id' } : {}) })
    }
    if (url.includes('/bridge/send')) { const body = JSON.parse(options.body as string); requests.push(body); return reply({ ...body, executor: 'desktop', status: 'queued', message: '' }) }
    return normalFetch(url)
  }))
  await openOriginal(); await chooseFiles([new File(['first'], 'first.txt'), new File(['second'], 'second.txt')]); await submit()
  expect(requests).toHaveLength(0); expect(uploads.map(value => value.name)).toEqual(['first.txt', 'second.txt'])
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toBe('上传响应不完整，请重新发送。')
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(2)
  await submit()
  expect(uploads.map(value => value.name)).toEqual(['first.txt', 'second.txt', 'second.txt'])
  expect(uploads[2]?.id).toBe(uploads[1]?.id); expect(requests).toHaveLength(1)
})

it.each([{ role: 1 as const, capability: true, message: '只有超管可以发送文件到电脑。' }, { role: 0 as const, capability: false, message: '电脑同步需要更新后才能发送文件。' }, { role: 0 as const, capability: undefined, message: '电脑接续暂时只支持文字，请使用网页聊天发送附件。' }])('blocks original file uploads for role=$role and capability=$capability even when a hidden picker is dispatched', async ({ role, capability, message }) => {
  saveSession('admin', { token: 'file-owner-fixture', expire: '', data: { id: 1, role, status: 1, avatar: '' } })
  vi.stubGlobal('fetch', vi.fn(async (url: string) => url.endsWith('/bridge') ? reply({ ...bridge(), files_enabled: capability }) : normalFetch(url)))
  await openOriginal()
  await act(async () => container.querySelector<HTMLElement>('[aria-label="添加附件"]')!.click())
  expect(container.querySelector('.ai-attach-options')?.textContent).toContain(message)
  expect(Array.from(container.querySelectorAll('.ai-attach-options button')).some(value => value.textContent === '照片或文件')).toBe(false)
  await chooseFiles([new File(['private'], 'private.pdf')])
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toBe(message)
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)
  expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/bridge/attachment') || String(url).includes('/bridge/send') || String(url).endsWith('/ai/send'))).toBe(false)
})

it('rejects oversized, invalid-name and too-many files before uploading', async () => {
  vi.stubGlobal('fetch', vi.fn(async (url: string) => normalFetch(url)))
  await openOriginal()
  for (const files of [[new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'large.pdf')], ...['../outside.txt', 'CON.txt', 'COM¹.pdf', '文'.repeat(81)].map(name => [new File(['data'], name)]), Array.from({ length: 4 }, (_, index) => new File(['data'], `file-${index}.txt`))]) {
    await chooseFiles(files)
    expect(container.querySelector('.ai-composer [role="alert"]')).not.toBeNull()
    expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)
  }
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  await act(async () => {
    for (const batch of [0, 1]) {
      Object.defineProperty(picker, 'files', { configurable: true, value: [new File(['data'], `raced-${batch}-a.txt`), new File(['data'], `raced-${batch}-b.txt`)] })
      picker.dispatchEvent(new Event('change', { bubbles: true }))
    }
  })
  expect(container.querySelectorAll('.ai-attachment-draft').length).toBeLessThanOrEqual(3)
  expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes('/bridge/attachment'))).toBe(false)
})

it('preserves an empty original file as an attachment rather than treating it as a missing message', async () => {
  let sent: Record<string, unknown> | undefined
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/attachment')) { const result = metadata(options.body as FormData); expect(result.size).toBe(0); return reply(result) }
    if (url.includes('/bridge/send')) { sent = JSON.parse(options.body as string); return reply({ ...sent, content: '附件', status: 'queued', executor: 'desktop', message: '' }) }
    return normalFetch(url)
  }))
  await openOriginal(); await chooseFiles([new File([], 'empty.txt')]); await submit()
  expect(sent?.content).toBe(''); expect(sent?.attachment_ids).toHaveLength(1)
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)
})

it('preserves file drafts in reading mode and requires sending or removing them before switching to a web copy', async () => {
  const createURL = vi.fn(() => 'blob:local-image-preview'), revokeURL = vi.fn()
  const FixtureURL = class extends URL {}
  Object.defineProperties(FixtureURL, { createObjectURL: { configurable: true, value: createURL }, revokeObjectURL: { configurable: true, value: revokeURL } })
  vi.stubGlobal('URL', FixtureURL)
  vi.stubGlobal('fetch', vi.fn(async (url: string) => normalFetch(url)))
  await openOriginal(); await chooseFiles([new File(['raw image'], 'photo.png', { type: 'image/png' })]); await changeQuestion('图片问题')
  expect(container.querySelector('.ai-attachment-draft img')?.getAttribute('src')).toBe('blob:local-image-preview')
  await click('专注阅读'); expect(container.querySelector('.ai-page')?.getAttribute('data-reading')).toBe('true')
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  await click('继续提问'); await click('新建网页副本')
  expect(container.querySelector('.ai-composer [role="alert"]')?.textContent).toBe('发送或移除附件后再切换聊天模式。')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('图片问题')
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  expect(container.querySelector('.ai-input-actions')?.textContent).toContain('Codex 原聊天')
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="移除附件 photo.png"]')!.click())
  expect(revokeURL).toHaveBeenCalledWith('blob:local-image-preview')
  await click('新建网页副本')
  expect(container.querySelector('.ai-input-actions')?.textContent).toContain('网页副本')
})

it('uses a new original message ID after replacing a file even when its displayed name is unchanged', async () => {
  const requests: Record<string, unknown>[] = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/attachment')) return reply(metadata(options.body as FormData))
    if (url.includes('/bridge/send')) { requests.push(JSON.parse(options.body as string)); throw new TypeError('receipt lost') }
    return normalFetch(url)
  }))
  await openOriginal(); await chooseFiles([new File(['first bytes'], 'same.pdf')]); await changeQuestion('同一个问题'); await submit()
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="移除附件 same.pdf"]')!.click())
  await chooseFiles([new File(['different bytes'], 'same.pdf')]); await submit()
  expect(requests).toHaveLength(2); expect(requests[1]?.id).not.toBe(requests[0]?.id)
  expect(requests[1]?.attachment_ids).not.toEqual(requests[0]?.attachment_ids)
})

it('keeps the submitted question locked until a pending original-file upload and message acceptance finish', async () => {
  let uploadReached!: () => void, sendReached!: () => void, resolveUpload!: (response: Response) => void
  const uploadStarted = new Promise<void>(resolve => { uploadReached = resolve }), sendStarted = new Promise<void>(resolve => { sendReached = resolve })
  const pendingUpload = new Promise<Response>(resolve => { resolveUpload = resolve })
  let uploaded: ReturnType<typeof metadata> | undefined, sent: Record<string, unknown> | undefined
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.includes('/bridge/attachment')) { uploaded = metadata(options.body as FormData); uploadReached(); return pendingUpload }
    if (url.includes('/bridge/send')) { sent = JSON.parse(options.body as string); sendReached(); return reply({ ...sent, attachments: [uploaded], executor: 'desktop', status: 'queued', message: '' }) }
    return normalFetch(url)
  }))
  await openOriginal(); await chooseFiles([new File(['original bytes'], 'slow.pdf')]); await changeQuestion('上传时锁定这条提问')
  await act(async () => { container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })); await uploadStarted })
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.disabled).toBe(true)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('上传时锁定这条提问')
  expect(container.querySelector<HTMLButtonElement>('.ai-send')?.disabled).toBe(true)
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(1)
  expect(sent).toBeUndefined()
  await act(async () => { resolveUpload(reply(uploaded)); await sendStarted })
  expect(sent?.content).toBe('上传时锁定这条提问')
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.disabled).toBe(false)
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('')
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)
})

it('lets a slow multipart upload continue beyond the normal request deadline while keeping normal requests bounded', async () => {
  vi.useFakeTimers()
  const signals: AbortSignal[] = []
  let resolveUpload!: (response: Response) => void
  const uploadResponse = new Promise<Response>(resolve => { resolveUpload = resolve })
  vi.stubGlobal('fetch', vi.fn(async (_url: string, options: RequestInit) => {
    signals.push(options.signal as AbortSignal)
    if (signals.length === 1) return uploadResponse
    return new Promise<Response>((_resolve, reject) => options.signal!.addEventListener('abort', () => reject(new DOMException('Cancelled', 'AbortError'))))
  }))
  const upload = aiApi.uploadBridgeAttachment('attachment-fixture-id', thread.id, new File(['raw'], 'file.pdf'))
  await vi.advanceTimersByTimeAsync(13000)
  expect(signals[0]?.aborted).toBe(false)
  resolveUpload(reply({ id: 'attachment-fixture-id' })); await upload
  const normal = request('/ordinary-request')
  const timedOut = expect(normal).rejects.toThrow('请求超时，请检查服务状态后重试。')
  await vi.advanceTimersByTimeAsync(12000); await timedOut
  expect(signals[1]?.aborted).toBe(true)
})
