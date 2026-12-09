import '../src/i18n/ai'
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIBridgeAttachmentDraft from '../src/components/AIBridgeAttachmentDraft'
import { setLocale } from '../src/i18n'

let root: Root | null, container: HTMLDivElement
let createURL: ReturnType<typeof vi.fn>, revokeURL: ReturnType<typeof vi.fn>
let removed: ReturnType<typeof vi.fn>, submitted: ReturnType<typeof vi.fn>
const originalShowModal = Object.getOwnPropertyDescriptor(HTMLDialogElement.prototype, 'showModal')
const originalClose = Object.getOwnPropertyDescriptor(HTMLDialogElement.prototype, 'close')
const photo = (type = 'image/png', name = 'photo.png') => new File(['original image bytes'], name, { type })

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  setLocale('zh-CN')
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false; this.dispatchEvent(new Event('close')) } },
  })
  let serial = 0
  createURL = vi.fn(() => `blob:local-original-${++serial}`)
  revokeURL = vi.fn()
  const FixtureURL = class extends URL {}
  Object.defineProperties(FixtureURL, {
    createObjectURL: { configurable: true, value: createURL },
    revokeObjectURL: { configurable: true, value: revokeURL },
  })
  vi.stubGlobal('URL', FixtureURL)
  vi.stubGlobal('fetch', vi.fn(async () => { throw new Error('Local previews must not request or upload a file') }))
  removed = vi.fn(); submitted = vi.fn()
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})

afterEach(async () => {
  if (root) await act(async () => root!.unmount())
  container.remove(); vi.unstubAllGlobals(); vi.restoreAllMocks()
  if (originalShowModal) Object.defineProperty(HTMLDialogElement.prototype, 'showModal', originalShowModal)
  else delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).showModal
  if (originalClose) Object.defineProperty(HTMLDialogElement.prototype, 'close', originalClose)
  else delete (HTMLDialogElement.prototype as Partial<HTMLDialogElement>).close
})

async function render(file: File, disabled = false) {
  await act(async () => root!.render(<form onSubmit={event => { event.preventDefault(); submitted() }}>
    <AIBridgeAttachmentDraft value={{ id: 'selected-file-0001', file }} disabled={disabled} onRemove={removed} />
  </form>))
}
const modal = () => container.querySelector<HTMLDialogElement>('.ai-draft-image-dialog')!
const thumbnail = () => container.querySelector<HTMLButtonElement>('.ai-attachment-preview')!
const open = async () => { await act(async () => thumbnail().click()) }
const close = async () => { await act(async () => modal().querySelector<HTMLButtonElement>('[aria-label="关闭图片"]')!.click()) }

it.each([['image/png', 'photo.png'], ['image/jpeg', 'photo.jpg'], ['image/webp', 'photo.webp']])('opens the selected original %s locally without uploading, submitting or removing it', async (type, name) => {
  const file = photo(type, name)
  await render(file)
  expect(createURL).toHaveBeenCalledExactlyOnceWith(file)
  expect(thumbnail().getAttribute('aria-label')).toBe(`查看图片 ${name}`)
  expect(thumbnail().type).toBe('button')
  expect(modal().open).toBe(false)
  expect(modal().querySelector('img')).toBeNull()
  const src = thumbnail().querySelector('img')!.getAttribute('src')
  await open()
  expect(modal().open).toBe(true)
  expect(modal().querySelector('img')?.getAttribute('src')).toBe(src)
  expect(modal().querySelector('img')?.getAttribute('alt')).toBe(name)
  expect(createURL).toHaveBeenCalledTimes(1)
  expect(fetch).not.toHaveBeenCalled()
  expect(submitted).not.toHaveBeenCalled()
  expect(removed).not.toHaveBeenCalled()
})

it('keeps the same selected file available after closing and cancelling the image viewer', async () => {
  await render(photo()); await open(); await close()
  expect(modal().open).toBe(false)
  expect(modal().querySelector('img')).toBeNull()
  expect(thumbnail().querySelector('img')?.getAttribute('src')).toBe('blob:local-original-1')
  expect(revokeURL).not.toHaveBeenCalled()
  await open()
  await act(async () => {
    // jsdom does not implement Escape's native cancel/default-close behavior.
    const dialog = modal(), cancelled = new Event('cancel', { cancelable: true })
    dialog.dispatchEvent(cancelled)
    if (!cancelled.defaultPrevented) dialog.close()
  })
  expect(modal().open).toBe(false)
  expect(modal().querySelector('img')).toBeNull()
  await open()
  expect(modal().querySelector('img')?.getAttribute('src')).toBe('blob:local-original-1')
  expect(createURL).toHaveBeenCalledTimes(1)
  expect(revokeURL).not.toHaveBeenCalled()
  expect(removed).not.toHaveBeenCalled()
  expect(submitted).not.toHaveBeenCalled()
})

it('still lets the user inspect a selected image while attachment removal is disabled', async () => {
  await render(photo(), true)
  expect(container.querySelector<HTMLButtonElement>('[aria-label="移除附件 photo.png"]')?.disabled).toBe(true)
  expect(thumbnail().disabled).toBe(false)
  await open(); expect(modal().open).toBe(true)
  await close(); expect(modal().open).toBe(false)
  expect(removed).not.toHaveBeenCalled()
  expect(fetch).not.toHaveBeenCalled()
})

it.each(['application/pdf', 'text/plain', 'image/svg+xml', ''])('does not create a local image viewer entry for a %s attachment', async type => {
  await render(new File(['file bytes'], 'notes.txt', { type }))
  expect(container.querySelector('.ai-attachment-preview')).toBeNull()
  expect(container.querySelector('.ai-attachment-draft')?.textContent).toContain('notes.txt')
  expect(modal().open).toBe(false)
  expect(createURL).not.toHaveBeenCalled()
  expect(fetch).not.toHaveBeenCalled()
})

it('closes the old viewer and releases its URL when the file is replaced under the same draft ID', async () => {
  await render(photo()); await open()
  const next = photo('image/jpeg', 'replacement.jpg')
  await render(next)
  expect(modal().open).toBe(false)
  expect(modal().querySelector('img')).toBeNull()
  expect(revokeURL).toHaveBeenCalledExactlyOnceWith('blob:local-original-1')
  expect(thumbnail().getAttribute('aria-label')).toBe('查看图片 replacement.jpg')
  await open()
  expect(modal().querySelector('img')?.getAttribute('src')).toBe('blob:local-original-2')
  await render(new File(['pdf bytes'], 'replacement.pdf', { type: 'application/pdf' }))
  expect(modal().open).toBe(false)
  expect(container.querySelector('.ai-attachment-preview')).toBeNull()
  expect(revokeURL.mock.calls).toEqual([['blob:local-original-1'], ['blob:local-original-2']])
})

it('releases the selected image and closes its modal when the draft leaves the page', async () => {
  await render(photo()); await open()
  const dialog = modal()
  await act(async () => root!.unmount()); root = null
  expect(dialog.open).toBe(false)
  expect(container.querySelector('.ai-draft-image-dialog')).toBeNull()
  expect(revokeURL).toHaveBeenCalledExactlyOnceWith('blob:local-original-1')
})

it('closes on a backdrop click while keeping clicks inside the viewer harmless', async () => {
  await render(photo()); await open()
  vi.spyOn(modal(), 'getBoundingClientRect').mockReturnValue({ left: 20, top: 30, right: 300, bottom: 400 } as DOMRect)
  await act(async () => modal().dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: 100, clientY: 100 })))
  expect(modal().open).toBe(true)
  await act(async () => modal().querySelector<HTMLImageElement>('img')!.click())
  expect(modal().open).toBe(true)
  await act(async () => modal().dispatchEvent(new MouseEvent('click', { bubbles: true, clientX: 5, clientY: 5 })))
  expect(modal().open).toBe(false)
  expect(thumbnail().querySelector('img')).not.toBeNull()
  expect(revokeURL).not.toHaveBeenCalled()
})
