import type { ClipboardEvent } from 'react'
import { expect, it, vi } from 'vitest'
import type { AIAttachment } from '../src/api/ai'
import { clipboardFiles } from '../src/lib/aiInteraction'
import { createAIPasteHandler } from '../src/lib/aiPasteHandler'

type Options = Parameters<typeof createAIPasteHandler>[0]
type FileItem = { kind: string; type: string; getAsFile: () => File | null }
type Clipboard = { files?: File[]; items?: FileItem[]; getData?: (format: string) => string }

function setup(overrides: Partial<Options> = {}) {
  const onFiles = vi.fn().mockResolvedValue(undefined)
  const setAttachments = vi.fn()
  const setBridgeAttachments = vi.fn()
  const setError = vi.fn()
  const setPasteNoticeNames = vi.fn()
  const options: Options = {
    attachments: [], bridgeAttachments: [], importUnavailable: false, originalMode: false,
    bridgeFilesEnabled: true, bridgeFileHint: '', blockedMessage: '', t: text => text,
    onFiles, setAttachments, setBridgeAttachments, setError, setPasteNoticeNames, ...overrides,
  }
  return { handler: createAIPasteHandler(options), onFiles, setAttachments, setBridgeAttachments, setError, setPasteNoticeNames }
}

function pasteEvent(clipboard: Clipboard) {
  const preventDefault = vi.fn()
  const event = { preventDefault, clipboardData: { getData: () => '', ...clipboard } } as unknown as ClipboardEvent<HTMLTextAreaElement>
  return { event, preventDefault }
}

const fileItem = (file: File): FileItem => ({ kind: 'file', type: file.type, getAsFile: () => file })

it('adds a screenshot once when files and items expose the same image with different metadata', () => {
  const image = new File(['pixels'], 'screenshot.png', { type: 'image/png', lastModified: 123 })
  const representation = new File(['pixels'], 'clipboard.png', { type: 'image/png', lastModified: 456 })
  const getAsFile = vi.fn(() => representation)
  const { handler, onFiles } = setup()
  const { event, preventDefault } = pasteEvent({ files: [image], items: [{ kind: 'file', type: 'image/png', getAsFile }] })
  handler(event)
  expect(preventDefault).toHaveBeenCalledOnce()
  expect(onFiles).toHaveBeenCalledExactlyOnceWith([image])
  expect(onFiles.mock.calls[0]?.[0][0]).toBe(image)
  expect(getAsFile).not.toHaveBeenCalled()
})

it('preserves different images whose names, types, sizes and timestamps match', () => {
  const first = new File(['A'], 'image.png', { type: 'image/png', lastModified: 123 })
  const second = new File(['B'], 'image.png', { type: 'image/png', lastModified: 123 })
  const { handler, onFiles } = setup()
  handler(pasteEvent({ files: [first, second], items: [fileItem(first), fileItem(second)] }).event)
  const added = onFiles.mock.calls[0]?.[0] as File[]
  expect(added).toHaveLength(2)
  expect(added[0]).toBe(first)
  expect(added[1]).toBe(second)
})

it('retains deliberate duplicate entries in the canonical file list', () => {
  const image = new File(['pixels'], 'image.png', { type: 'image/png' })
  const { handler, onFiles } = setup()
  handler(pasteEvent({ files: [image, image], items: [fileItem(image)] }).event)
  expect(onFiles).toHaveBeenCalledExactlyOnceWith([image, image])
})

it('retains the same file deliberately pasted in separate events', () => {
  const image = new File(['pixels'], 'image.png', { type: 'image/png' })
  const { handler, onFiles } = setup()
  handler(pasteEvent({ files: [image] }).event)
  handler(pasteEvent({ files: [image] }).event)
  expect(onFiles).toHaveBeenCalledTimes(2)
  expect(onFiles.mock.calls[0]?.[0][0]).toBe(image)
  expect(onFiles.mock.calls[1]?.[0][0]).toBe(image)
})

it.each([
  ['report.pdf', 'application/pdf'],
  ['report.docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'],
  ['report.xlsx', 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet'],
  ['note.txt', 'text/plain'],
  ['source.ts', ''],
])('routes pasted %s file items to existing attachment validation', (name, type) => {
  const file = new File(['original content'], name, { type })
  const { handler, onFiles, setAttachments } = setup()
  const { event, preventDefault } = pasteEvent({ files: [], items: [fileItem(file)] })
  handler(event)
  expect(preventDefault).toHaveBeenCalledOnce()
  expect(onFiles).toHaveBeenCalledExactlyOnceWith([file])
  expect(setAttachments).not.toHaveBeenCalled()
})

it('uses actual pasted files without adding a clipboard image preview or filename text', () => {
  const pdf = new File(['PDF'], 'report.pdf', { type: 'application/pdf' })
  const preview = new File(['pixels'], 'preview.png', { type: 'image/png' })
  const { handler, onFiles, setAttachments } = setup()
  handler(pasteEvent({ files: [pdf], items: [fileItem(preview)], getData: () => 'report.pdf' }).event)
  expect(onFiles).toHaveBeenCalledExactlyOnceWith([pdf])
  expect(setAttachments).not.toHaveBeenCalled()
})

it('ignores string items and unavailable file items in the fallback representation', () => {
  const file = new File(['code'], 'source.ts')
  const clipboard = {
    items: [
      { kind: 'string', type: 'text/plain', getAsFile: vi.fn(() => file) },
      { kind: 'file', type: '', getAsFile: () => null },
      fileItem(file),
    ],
  } as unknown as Pick<DataTransfer, 'files' | 'items'>
  expect(clipboardFiles(clipboard)).toEqual([file])
  expect(clipboardFiles(null)).toEqual([])
  expect(clipboardFiles({} as Pick<DataTransfer, 'files' | 'items'>)).toEqual([])
})

it('provides a stable name for an unnamed screenshot while retaining its size and metadata', () => {
  const image = new File(['pixels'], '', { type: 'image/jpeg', lastModified: 123 })
  const files = clipboardFiles({ files: [image] } as unknown as Pick<DataTransfer, 'files' | 'items'>)
  expect(files).toHaveLength(1)
  expect(files[0]?.name).toBe('pasted-image-1.jpg')
  expect(files[0]?.size).toBe(image.size)
  expect(files[0]?.type).toBe(image.type)
  expect(files[0]?.lastModified).toBe(image.lastModified)
})

it('consumes blocked file paste and reports the busy state without adding files', () => {
  const file = new File(['text'], 'note.txt', { type: 'text/plain' })
  const { handler, onFiles, setError, setPasteNoticeNames, setAttachments } = setup({ blockedMessage: '正在处理附件…', t: text => `translated:${text}` })
  const { event, preventDefault } = pasteEvent({ files: [file] })
  handler(event)
  expect(preventDefault).toHaveBeenCalledOnce()
  expect(onFiles).not.toHaveBeenCalled()
  expect(setAttachments).not.toHaveBeenCalled()
  expect(setError).toHaveBeenCalledExactlyOnceWith('translated:正在处理附件…')
  expect(setPasteNoticeNames).toHaveBeenCalledExactlyOnceWith([])
})

it('keeps unavailable imported chats from accepting pasted files', () => {
  const file = new File(['text'], 'note.txt', { type: 'text/plain' })
  const { handler, onFiles, setAttachments } = setup({ importUnavailable: true })
  const { event, preventDefault } = pasteEvent({ files: [file] })
  handler(event)
  expect(preventDefault).toHaveBeenCalledOnce()
  expect(onFiles).not.toHaveBeenCalled()
  expect(setAttachments).not.toHaveBeenCalled()
})

it('leaves short text native when the clipboard omits files and items', () => {
  const { handler, onFiles, setAttachments, setBridgeAttachments, setError } = setup()
  const { event, preventDefault } = pasteEvent({ getData: () => '普通文字' })
  handler(event)
  expect(preventDefault).not.toHaveBeenCalled()
  expect(onFiles).not.toHaveBeenCalled()
  expect(setAttachments).not.toHaveBeenCalled()
  expect(setBridgeAttachments).not.toHaveBeenCalled()
  expect(setError).not.toHaveBeenCalled()
})

it('continues packaging complete long text when the clipboard omits files and items', () => {
  const text = '原'.repeat(4001)
  const { handler, onFiles, setAttachments, setPasteNoticeNames } = setup()
  const { event, preventDefault } = pasteEvent({ getData: () => text })
  handler(event)
  expect(preventDefault).toHaveBeenCalledOnce()
  expect(onFiles).not.toHaveBeenCalled()
  expect(setAttachments).toHaveBeenCalledOnce()
  const append = setAttachments.mock.calls[0]?.[0] as (current: AIAttachment[]) => AIAttachment[]
  expect(append([])).toEqual([{ name: 'pasted-text-1.txt', media_type: 'text/plain', data: text }])
  expect(setPasteNoticeNames).toHaveBeenCalledExactlyOnceWith(['pasted-text-1.txt'])
})
