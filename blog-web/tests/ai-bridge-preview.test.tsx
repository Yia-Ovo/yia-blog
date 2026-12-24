import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { aiApi, type AIBridgeAttachment, type AIBridgeJob, type AIImportedThread, type AIMessage } from '../src/api/ai'
import AIView from '../src/views/AIView'
import { mergeOriginalBridgeMessages } from '../src/lib/aiBridgeMessages'
import { clearSession, saveSession, sessions } from '../src/stores/session'
import { setLocale } from '../src/i18n'

let root: Root, container: HTMLDivElement
let createURL: ReturnType<typeof vi.fn>, revokeURL: ReturnType<typeof vi.fn>
const image: AIBridgeAttachment = { id: 'preview-image-0001', name: 'IMG_5153.png', media_type: 'image/png', size: 4, sha256: 'a'.repeat(64) }
const document: AIBridgeAttachment = { id: 'preview-document-0001', name: '说明.pdf', media_type: 'application/pdf', size: 2500, sha256: 'b'.repeat(64) }
const message: AIMessage = { id: 'native-existing', role: 'user', content: '原聊天', status: 'completed', create_at: '2026-11-27T03:00:00Z', sources: [] }
const thread: AIImportedThread = { id: 'preview-original-thread-0001', title: '原聊天图片', updated_at: message.create_at, total_messages: 1, next_before: 0, messages: [message] }
const overview = { model: 'fixture', private_knowledge_enabled: true, conversations: [], memory: '', daily_limit: 50, used: 0, knowledge_documents: 0 }
const job = (values: Partial<AIBridgeJob> = {}): AIBridgeJob => ({ id: 'preview-job-0001', thread_id: thread.id, content: '请看这张图片', status: 'queued', executor: 'desktop', message: '', created_at: '2026-11-27T03:01:00Z', updated_at: '2026-11-27T03:01:00Z', attachments: [image], ...values })
const reply = (data: unknown, code = 200, msg = '') => new Response(JSON.stringify({ code, data, msg }), { headers: { 'Content-Type': 'application/json' } })
const raster = (mediaType = 'image/png') => new Response(new Uint8Array([0x89, 0x50, 0x4e, 0x47]), { headers: { 'Content-Type': mediaType } })
const login = (token: string) => ({ token, expire: '', data: { id: 1, role: 0 as const, status: 1 as const, avatar: '' } })

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false; this.dispatchEvent(new Event('close')) } },
  })
  clearSession('user'); clearSession('admin'); setLocale('zh-CN'); saveSession('admin', login('preview-owner-fixture'))
  createURL = vi.fn(() => `blob:private-preview-${createURL.mock.calls.length}`); revokeURL = vi.fn()
  const FixtureURL = class extends URL {}
  Object.defineProperties(FixtureURL, { createObjectURL: { configurable: true, value: createURL }, revokeObjectURL: { configurable: true, value: revokeURL } })
  vi.stubGlobal('URL', FixtureURL)
  container = window.document.createElement('div'); window.document.body.append(container); root = createRoot(container)
})
afterEach(async () => { await act(async () => root.unmount()); container.remove(); clearSession('admin'); vi.unstubAllGlobals(); vi.restoreAllMocks(); vi.useRealTimers() })

function commonReply(url: string, histories: AIImportedThread[] = [thread], jobs: AIBridgeJob[] = []) {
  if (url.endsWith('/bridge')) return reply({ device_id: 'preview-device-0001', device_name: 'PC', online: false, files_enabled: true, thread_ids: histories.map(value => value.id), jobs })
  if (url.includes('/overview')) return reply(overview)
  if (url.includes('/imports')) return reply(histories)
  if (url.includes('/import?')) return reply(histories.find(value => value.id === new URL(url, 'https://fixture.invalid').searchParams.get('id')))
  throw new Error('Unexpected request: ' + url)
}
const openOriginal = async (index = 0) => {
  await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
  await act(async () => container.querySelectorAll<HTMLButtonElement>('button[data-history-source="codex"]')[index]!.click())
}
const clickPreview = async () => { await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-thumbnail')!.click()) }
const closePreview = async () => { await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-image-dialog [aria-label="关闭图片"]')!.click()) }
const readBlob = async (blob: Blob): Promise<number[]> => {
  if (typeof blob.arrayBuffer === 'function') {
    return Array.from(new Uint8Array(await blob.arrayBuffer()))
  }
  return new Promise<number[]>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(Array.from(new Uint8Array(reader.result as ArrayBuffer)))
    reader.onerror = () => reject(reader.error)
    reader.readAsArrayBuffer(blob)
  })
}

it('fetches private raster bytes through the admin POST endpoint and keeps original bytes opt-in', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => raster()))
  const thumbnail = await aiApi.previewBridgeAttachment(thread.id, image.id)
  expect(thumbnail.type).toBe('image/png')
  expect(await readBlob(thumbnail)).toEqual([0x89, 0x50, 0x4e, 0x47])
  await aiApi.previewBridgeAttachment(thread.id, image.id, true)
  const calls = vi.mocked(fetch).mock.calls
  expect(calls).toHaveLength(2)
  expect(calls[0]?.[0]).toBe('/api/blog/v1/admin/ai/bridge/attachment/preview')
  expect(calls[0]?.[1]).toMatchObject({ method: 'POST', credentials: 'omit', headers: { Accept: 'image/jpeg,image/png,application/json', 'Admin-Authorization': 'Bearer preview-owner-fixture', 'Content-Type': 'application/json' } })
  expect((calls[0]?.[1]?.headers as Record<string, string>).Authorization).toBeUndefined()
  expect(JSON.parse(calls[0]?.[1]?.body as string)).toEqual({ thread_id: thread.id, attachment_id: image.id, original: false })
  expect(JSON.parse(calls[1]?.[1]?.body as string).original).toBe(true)
})

it('handles preview JSON errors and clears only the expired admin identity', async () => {
  saveSession('user', { token: 'separate-user-fixture', expire: '', data: { id: 2, status: 1, avatar: '' } })
  vi.stubGlobal('fetch', vi.fn(async () => reply(null, 403)))
  await expect(aiApi.previewBridgeAttachment(thread.id, image.id)).rejects.toMatchObject({ code: 403 })
  expect(sessions.admin?.token).toBe('preview-owner-fixture')
  vi.mocked(fetch).mockResolvedValueOnce(reply(null, 401))
  await expect(aiApi.previewBridgeAttachment(thread.id, image.id)).rejects.toMatchObject({ code: 401 })
  expect(sessions.admin).toBeNull()
  expect(sessions.user?.token).toBe('separate-user-fixture')
})

it.each(['image/svg+xml', 'image/webp', 'image/gif', 'text/html'])('rejects unsupported preview bytes advertised as %s', async mediaType => {
  vi.stubGlobal('fetch', vi.fn(async () => new Response('<not-a-raster>', { headers: { 'Content-Type': mediaType } })))
  await expect(aiApi.previewBridgeAttachment(thread.id, image.id)).rejects.toMatchObject({ code: 0 })
})

it('matches sent files only by client request ID and keeps repeated questions separate', () => {
  const first = job(), second = job({ id: 'preview-job-0002', attachments: [{ ...image, id: 'another-image-0001' }] })
  const native: AIMessage = { ...message, id: 'native-sent', content: first.content, client_request_id: first.id, create_at: first.created_at }
  const merged = mergeOriginalBridgeMessages([native], [first, second])!
  expect(merged).toHaveLength(2)
  expect(merged[0]).toMatchObject({ id: native.id, client_request_id: first.id, bridge_attachments: [image] })
  expect(merged[1]).toMatchObject({ client_request_id: second.id, bridge_attachments: second.attachments })
  expect(native.bridge_attachments).toBeUndefined()
})

it('does not invent completed image messages when the full imported snapshot cannot associate a legacy receipt', () => {
  const ambiguous = { ...message, content: '附件 IMG_5153.png 已保存' }
  const merged = mergeOriginalBridgeMessages([ambiguous, { ...ambiguous, id: 'ambiguous-copy' }], [job({ status: 'completed' })])!
  expect(merged).toHaveLength(2)
  expect(merged.every(value => !value.bridge_attachments)).toBe(true)
})

it('keeps unmatched terminal image and file receipts folded when native linkage is unavailable', () => {
  const old = job({ created_at: '2026-11-26T03:01:00Z', status: 'completed' })
  const failed = job({ id: 'failed-image-job', status: 'failed', turn_id: 'native-ambiguous-turn' })
  const historicalFile = job({ id: 'failed-old-file-job', status: 'failed', attachments: [document] })
  const uncertain = job({ id: 'uncertain-image-job', status: 'uncertain', turn_id: 'native-redacted-turn' })
  const beforeStart = job({ id: 'failed-before-start', status: 'failed' })
  const merged = mergeOriginalBridgeMessages([message], [old, failed, historicalFile, uncertain, beforeStart])!
  expect(merged).toEqual([message])
})

it('retains an accepted local image when completion arrives before its native snapshot', () => {
  const completed = job({ status: 'completed' })
  const beforeSync = mergeOriginalBridgeMessages([message], [completed], new Set([completed.id]))!
  expect(beforeSync).toHaveLength(2)
  expect(beforeSync[1]).toMatchObject({ client_request_id: completed.id, bridge_attachments: [image] })
  const native = { ...message, id: 'native-completed-image', client_request_id: completed.id, bridge_attachments: [image] }
  const afterSync = mergeOriginalBridgeMessages([message, native], [completed], new Set([completed.id]))!
  expect(afterSync).toHaveLength(2)
  expect(afterSync[1]?.id).toBe(native.id)
})

it('keeps sent thumbnails under their user question, opens the original on click, and preserves them through sync and refresh', async () => {
  vi.useFakeTimers()
  let jobs: AIBridgeJob[] = [], history = thread
  const previewRequests: { thread_id: string; attachment_id: string; original: boolean }[] = []
  let uploaded = image
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith('/attachment/preview')) { previewRequests.push(JSON.parse(options.body as string)); return raster() }
    if (url.endsWith('/bridge/attachment')) {
      const body = options.body as FormData, file = body.get('file') as File
      uploaded = { ...image, id: body.get('id') as string, name: file.name, size: file.size }
      return reply(uploaded)
    }
    if (url.endsWith('/bridge/send')) {
      const body = JSON.parse(options.body as string)
      const accepted = job({ ...body, attachments: [uploaded] }); jobs = [accepted]; return reply(accepted)
    }
    return commonReply(url, [history], jobs)
  }))
  await openOriginal()
  const picker = container.querySelector<HTMLInputElement>('[aria-label="选择附件"]')!
  Object.defineProperty(picker, 'files', { configurable: true, value: [new File(['raw-image'], image.name, { type: 'image/png' })] })
  await act(async () => picker.dispatchEvent(new Event('change', { bubbles: true })))
  const field = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  await act(async () => { Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(field, '请看这张发送后的图片'); field.dispatchEvent(new Event('input', { bubbles: true })) })
  const draftURL = container.querySelector<HTMLImageElement>('.ai-attachment-preview img')!.src
  const requestsBeforePreview = vi.mocked(fetch).mock.calls.length
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-attachment-preview')!.click())
  const draftDialog = container.querySelector<HTMLDialogElement>('.ai-draft-image-dialog')!
  expect(draftDialog.open).toBe(true)
  expect(draftDialog.querySelector('img')!.src).toBe(draftURL)
  expect(vi.mocked(fetch).mock.calls).toHaveLength(requestsBeforePreview)
  await act(async () => draftDialog.querySelector<HTMLButtonElement>('[aria-label="关闭图片"]')!.click())
  expect(draftDialog.open).toBe(false)
  expect(field.value).toBe('请看这张发送后的图片')
  expect(revokeURL).not.toHaveBeenCalledWith(draftURL)
  await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
  const sentRows = () => Array.from(container.querySelectorAll('.ai-message-user')).filter(value => value.querySelector('p')?.textContent === '请看这张发送后的图片')
  expect(sentRows()).toHaveLength(1)
  const thumbnail = sentRows()[0]!.querySelector<HTMLImageElement>('.ai-bridge-thumbnail img')!
  expect(thumbnail.getAttribute('src')).toMatch(/^blob:private-preview-/)
  expect(sentRows()[0]!.querySelector('figcaption')?.textContent).toContain(image.name)
  expect(container.querySelectorAll('.ai-attachment-draft')).toHaveLength(0)
  expect(revokeURL).toHaveBeenCalledWith(draftURL)
  expect(container.querySelector<HTMLDetailsElement>('.ai-bridge-pending')?.open).toBe(false)
  expect(container.querySelector('.ai-bridge-job')).toBeNull()
  expect(previewRequests).toEqual([{ thread_id: thread.id, attachment_id: uploaded.id, original: false }])
  const thumbnailURL = thumbnail.src
  await clickPreview()
  const dialog = container.querySelector<HTMLDialogElement>('.ai-bridge-image-dialog')!
  expect(dialog.open).toBe(true)
  expect(dialog.getAttribute('aria-label')).toBe(`查看图片 ${image.name}`)
  const originalURL = dialog.querySelector('img')!.src
  expect(originalURL).not.toBe(thumbnailURL)
  expect(previewRequests[1]).toEqual({ thread_id: thread.id, attachment_id: uploaded.id, original: true })
  await closePreview()
  expect(revokeURL).toHaveBeenCalledWith(originalURL)
  expect(revokeURL).not.toHaveBeenCalledWith(thumbnailURL)
  history = { ...thread, total_messages: 2, messages: [message, { ...message, id: 'native-accepted', content: jobs[0]!.content, client_request_id: jobs[0]!.id, bridge_attachments: [uploaded], create_at: jobs[0]!.created_at }] }
  jobs = [{ ...jobs[0]!, status: 'completed' }]
  await act(async () => vi.advanceTimersByTimeAsync(5000))
  expect(sentRows()).toHaveLength(1)
  expect(sentRows()[0]!.querySelector<HTMLImageElement>('.ai-bridge-thumbnail img')?.src).toBe(thumbnailURL)
  expect(previewRequests).toHaveLength(2)
  expect(container.querySelector('.ai-bridge-pending')).toBeNull()
  const syncedHistory = history
  history = { ...thread, next_before: 1, total_messages: 3, messages: [{ ...message, id: 'latest-page-user', content: '下一页更新后的问题', create_at: '2026-11-27T03:03:00Z' }] }
  await act(async () => vi.advanceTimersByTimeAsync(5000))
  expect(sentRows()).toHaveLength(0)
  expect(container.querySelector('.ai-bridge-thumbnail')).toBeNull()
  expect(revokeURL).toHaveBeenCalledWith(thumbnailURL)
  history = syncedHistory
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-bridge-open')!.click())
  expect(container.querySelector<HTMLDetailsElement>('.ai-bridge-history')?.open).toBe(false)
  await act(async () => root.unmount()); root = createRoot(container)
  expect(revokeURL).toHaveBeenCalledWith(thumbnailURL)
  await openOriginal()
  expect(sentRows()).toHaveLength(1)
  expect(sentRows()[0]!.querySelector<HTMLImageElement>('.ai-bridge-thumbnail img')?.src).toMatch(/^blob:private-preview-/)
  expect(previewRequests[2]).toEqual({ thread_id: thread.id, attachment_id: uploaded.id, original: false })
})

it('shows unsupported image types and documents as compact filename/type rows without fetching them', async () => {
  const received = job({ attachments: [document, { ...image, id: 'webp-file-0001', name: 'photo.webp', media_type: 'image/webp' }] })
  vi.stubGlobal('fetch', vi.fn(async (url: string) => commonReply(url, [thread], [received])))
  await openOriginal()
  const files = container.querySelectorAll('.ai-message-user .ai-bridge-file')
  expect(files).toHaveLength(2)
  expect(files[0]?.textContent).toContain('说明.pdf')
  expect(files[0]?.textContent).toContain('PDF · 3 KB')
  expect(files[1]?.textContent).toContain('WEBP')
  expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).endsWith('/attachment/preview'))).toBe(false)
  expect(container.querySelector<HTMLDetailsElement>('.ai-bridge-pending')?.open).toBe(false)
})

it('discards thumbnail responses after switching threads and revokes loaded thumbnails when the account changes', async () => {
  const second = { ...thread, id: 'preview-second-thread-0001', title: '另一个聊天', messages: [message] }
  const withImage = { ...thread, messages: [{ ...message, client_request_id: 'imported-preview-request', bridge_attachments: [image] }] }
  let resolvePreview!: (response: Response) => void, pendingSignal!: AbortSignal
  let defer = true
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith('/attachment/preview')) {
      if (!defer) return raster()
      pendingSignal = options.signal as AbortSignal
      return new Promise<Response>(resolve => { resolvePreview = resolve })
    }
    return commonReply(url, [withImage, second])
  }))
  await openOriginal()
  expect(createURL).not.toHaveBeenCalled()
  await act(async () => container.querySelectorAll<HTMLButtonElement>('button[data-history-source="codex"]')[1]!.click())
  expect(pendingSignal.aborted).toBe(true)
  await act(async () => resolvePreview(raster()))
  expect(createURL).not.toHaveBeenCalled()
  defer = false
  await act(async () => container.querySelectorAll<HTMLButtonElement>('button[data-history-source="codex"]')[0]!.click())
  const loaded = container.querySelector<HTMLImageElement>('.ai-bridge-thumbnail img')!.src
  await act(async () => saveSession('admin', login('new-preview-owner-fixture')))
  expect(revokeURL).toHaveBeenCalledWith(loaded)
  expect(container.querySelector('.ai-bridge-thumbnail')).toBeNull()
})

it('discards a delayed original after closing the dialog and preserves its thumbnail until unmount', async () => {
  const history = { ...thread, messages: [{ ...message, client_request_id: 'native-preview-request', bridge_attachments: [image] }] }
  let resolveOriginal!: (response: Response) => void, originalSignal!: AbortSignal
  vi.stubGlobal('fetch', vi.fn(async (url: string, options: RequestInit) => {
    if (url.endsWith('/attachment/preview')) {
      if (!JSON.parse(options.body as string).original) return raster()
      originalSignal = options.signal as AbortSignal
      return new Promise<Response>(resolve => { resolveOriginal = resolve })
    }
    return commonReply(url, [history])
  }))
  await openOriginal()
  const thumbnailURL = container.querySelector<HTMLImageElement>('.ai-bridge-thumbnail img')!.src
  await clickPreview(); await closePreview()
  expect(originalSignal.aborted).toBe(true)
  await act(async () => resolveOriginal(raster()))
  expect(createURL).toHaveBeenCalledTimes(1)
  expect(revokeURL).not.toHaveBeenCalledWith(thumbnailURL)
})

it('keeps filenames visible when preview loading fails and lets the user retry without resending the message', async () => {
  let previews = 0
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.endsWith('/attachment/preview')) return ++previews === 1 ? reply(null, 400, '附件预览已过期。') : raster()
    return commonReply(url, [thread], [job()])
  }))
  await openOriginal()
  const caption = container.querySelector('figcaption')!
  expect(caption.textContent).toContain(image.name)
  expect(caption.textContent).toContain('附件预览已过期。')
  await act(async () => caption.querySelector<HTMLButtonElement>('.ai-bridge-preview-retry')!.click())
  expect(container.querySelector<HTMLImageElement>('.ai-bridge-thumbnail img')?.src).toMatch(/^blob:private-preview-/)
  expect(previews).toBe(2)
  expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).endsWith('/bridge/send'))).toBe(false)
})

it('downloads non-image bridge files in verified chunks with transient chunk retry on click', async () => {
  const bytes = new Uint8Array([0x00, 0x01, 0x02, 0x03, 0x04, 0x05])
  // sha256(bytes) = 17e88db187afd62c16e5debf3e6527cd006bc012bc90b51a810cd80c2d511f43
  const video: AIBridgeAttachment = {
    id: 'download-video-0001',
    name: 'ScreenRecording.mp4',
    media_type: 'video/mp4',
    size: bytes.length,
    sha256: '17e88db187afd62c16e5debf3e6527cd006bc012bc90b51a810cd80c2d511f43',
  }
  const downloadRequests: { thread_id: string; attachment_id: string; offset: number; limit: number }[] = []
  let failOnce = true
  vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
    if (url.endsWith('/attachment/download')) {
      const body = JSON.parse(options?.body as string)
      downloadRequests.push(body)
      if (failOnce) {
        failOnce = false
        throw new TypeError('network hiccup')
      }
      const slice = bytes.slice(body.offset, body.offset + body.limit)
      return new Response(slice, { headers: { 'Content-Type': 'application/octet-stream' } })
    }
    return commonReply(url, [thread], [job({ attachments: [video] })])
  }))
  const anchorClick = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
  await openOriginal()
  expect(downloadRequests).toHaveLength(0)
  await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="下载文件 ScreenRecording.mp4"]')!.click())
  await vi.waitFor(() => {
    expect(downloadRequests).toHaveLength(2)
    expect(anchorClick).toHaveBeenCalledTimes(1)
  })
  expect(downloadRequests[0]).toEqual({ thread_id: thread.id, attachment_id: video.id, offset: 0, limit: bytes.length })
  expect(createURL).toHaveBeenCalledTimes(1)
  const downloaded = createURL.mock.calls[0]?.[0] as Blob
  expect(await readBlob(downloaded)).toEqual(Array.from(bytes))
})

it('opens large bridge images with fast HD display preview first and loads original bytes only on demand', async () => {
  const bigImage: AIBridgeAttachment = { ...image, id: 'preview-big-img-0001', name: 'IMG_5372.png', size: 2 * 1024 * 1024 }
  const history = { ...thread, messages: [{ ...message, client_request_id: 'native-big-preview', bridge_attachments: [bigImage] }] }
  const requests: Array<{ thread_id: string; attachment_id: string; original: boolean; variant?: string }> = []
  vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
    if (url.endsWith('/attachment/preview')) {
      const body = JSON.parse(options?.body as string)
      requests.push(body)
      return raster(body.variant === 'display' ? 'image/jpeg' : 'image/png')
    }
    return commonReply(url, [history])
  }))
  await openOriginal()
  const thumbURL = container.querySelector<HTMLImageElement>('.ai-bridge-thumbnail img')!.src
  expect(requests).toEqual([{ thread_id: thread.id, attachment_id: bigImage.id, original: false }])

  // 点击 > 300 KiB 大图时默认先拉 display 高清展示图，而不是直接拖 2 MB 原图。
  await clickPreview()
  const dialog = container.querySelector<HTMLDialogElement>('.ai-bridge-image-dialog')!
  expect(dialog.open).toBe(true)
  expect(requests[1]).toEqual({ thread_id: thread.id, attachment_id: bigImage.id, original: false, variant: 'display' })
  const displayURL = dialog.querySelector('img')!.src
  expect(displayURL).not.toBe(thumbURL)
  const loadOriginalBtn = dialog.querySelector<HTMLButtonElement>('.ai-bridge-load-original')!
  expect(loadOriginalBtn).not.toBeNull()
  expect(loadOriginalBtn.textContent).toContain('查看原图')

  // 手动点击「查看原图」才拉 original: true 原始字节，加载后隐藏按钮。
  await act(async () => loadOriginalBtn.click())
  expect(requests[2]).toEqual({ thread_id: thread.id, attachment_id: bigImage.id, original: true })
  const originalURL = dialog.querySelector('img')!.src
  expect(originalURL).not.toBe(displayURL)
  expect(dialog.querySelector('.ai-bridge-load-original')).toBeNull()

  // 关闭弹窗同时释放 display 和 original 的 Blob URL，缩略图保留。
  await closePreview()
  expect(revokeURL).toHaveBeenCalledWith(displayURL)
  expect(revokeURL).toHaveBeenCalledWith(originalURL)
  expect(revokeURL).not.toHaveBeenCalledWith(thumbURL)
})
