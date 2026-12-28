import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { prepareAttachment, AI_FILE_ACCEPT } from '../src/lib/aiAttachments'
import { readPDFAttachment } from '../src/lib/aiPdfAttachments'

const mock = vi.hoisted(() => ({ getDocument: vi.fn(), destroy: vi.fn(), cleanup: vi.fn() }))
vi.mock('pdfjs-dist', () => ({ GlobalWorkerOptions: {}, getDocument: mock.getDocument }))

function documentWith(pages: string[]) {
  mock.getDocument.mockReturnValue({ promise: Promise.resolve({ numPages: pages.length, getPage: vi.fn(async (number: number) => ({ getTextContent: async () => ({ items: [{ str: pages[number - 1], hasEOL: true }] }), cleanup: mock.cleanup })) }), destroy: mock.destroy })
}
beforeEach(() => { vi.clearAllMocks(); documentWith(['Go 后端开发', '项目与测试']) })
afterEach(() => { vi.useRealTimers() })

it('offers PDF selection and sends extracted multi-page text through the existing text contract', async () => {
  expect(AI_FILE_ACCEPT.split(',')).toContain('.pdf')
  expect(AI_FILE_ACCEPT.split(',')).toContain('application/pdf')
  const file = new File(['%PDF-1.7'], '我的简历.pdf', { type: 'application/pdf' })
  expect(await prepareAttachment(file)).toEqual({ name: '我的简历.pdf.txt', media_type: 'text/plain', data: 'Go 后端开发\n\n项目与测试' })
  expect(mock.cleanup).toHaveBeenCalledTimes(2)
  expect(mock.destroy).toHaveBeenCalledOnce()
  expect(mock.getDocument.mock.calls[0]?.[0]).toMatchObject({ useSystemFonts: false })
})

it('rejects oversized PDFs before loading the parser', async () => {
  await expect(prepareAttachment(new File([new Uint8Array(5 * 1024 * 1024 + 1)], 'large.pdf'))).rejects.toThrow('5 MB')
  expect(mock.getDocument).not.toHaveBeenCalled()
})

it.each([[Array(21).fill('page'), '20 页'], [['字'.repeat(8001)], '8000 字'], [['', ' '], '没有可读取'], [['a\0b'], '文字无法读取']])('rejects unusable PDF contents and releases the parser', async (pages, message) => {
  documentWith(pages as string[])
  await expect(readPDFAttachment(new ArrayBuffer(4), 'resume.pdf')).rejects.toThrow(message as string)
  expect(mock.destroy).toHaveBeenCalledOnce()
})

it('does not expose parser errors from corrupt or password-protected files', async () => {
  mock.getDocument.mockReturnValue({ promise: Promise.reject(new Error('internal document metadata')), destroy: mock.destroy })
  await expect(readPDFAttachment(new ArrayBuffer(4), 'resume.pdf')).rejects.toThrow('确认文件完整且未加密')
  expect(mock.destroy).toHaveBeenCalledOnce()
})

it('cancels pending PDF parsing promptly and destroys the parser once', async () => {
  mock.getDocument.mockReturnValue({ promise: new Promise(() => {}), destroy: mock.destroy })
  const controller = new AbortController()
  const promise = readPDFAttachment(new ArrayBuffer(4), 'pending.pdf', controller.signal)
  const rejection = expect(promise).rejects.toMatchObject({ name: 'AbortError' })
  controller.abort()
  await rejection
  expect(mock.destroy).toHaveBeenCalledOnce()
})

it('times out an unresponsive PDF parser without truncating or leaking resources', async () => {
  vi.useFakeTimers()
  mock.getDocument.mockReturnValue({ promise: new Promise(() => {}), destroy: mock.destroy })
  const promise = readPDFAttachment(new ArrayBuffer(4), 'pending.pdf')
  const rejection = expect(promise).rejects.toThrow('PDF 解析超时')
  await vi.advanceTimersByTimeAsync(15000)
  await rejection
  expect(mock.destroy).toHaveBeenCalledOnce()
})
