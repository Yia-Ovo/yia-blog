import type { ClipboardEvent } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { clampOutlineOffset, clipboardImages, restorePreviewFocus, shouldShowLatest } from '../src/lib/aiInteraction'
import { createAIPasteHandler } from '../src/lib/aiPasteHandler'

afterEach(() => { document.body.replaceChildren(); window.getSelection()?.removeAllRanges(); vi.restoreAllMocks() })

it('merges files and clipboard items once, excluding non-image files', () => {
  const image = new File(['pixels'], 'screenshot.png', { type: 'image/png', lastModified: 123 })
  const text = new File(['text'], 'note.txt', { type: 'text/plain' })
  const clipboard = { files: [image, text], items: [{ kind: 'file', type: 'image/png', getAsFile: () => image }] } as unknown as Pick<DataTransfer, 'files' | 'items'>
  expect(clipboardImages(clipboard)).toEqual([image])
  expect(clipboardImages(null)).toEqual([])
})

it('routes image paste through existing validation and leaves ordinary text paste untouched', async () => {
  const image = new File(['pixels'], 'screenshot.png', { type: 'image/png' })
  const onImages = vi.fn().mockResolvedValue(undefined)
  const handler = createAIPasteHandler({ attachments: [], bridgeAttachments: [], importUnavailable: false, originalMode: false, bridgeFilesEnabled: true, bridgeFileHint: '', blockedMessage: '', t: text => text, onImages, setAttachments: vi.fn(), setBridgeAttachments: vi.fn(), setError: vi.fn(), setPasteNoticeNames: vi.fn() })
  const textPrevent = vi.fn()
  handler({ preventDefault: textPrevent, clipboardData: { files: [], items: [], getData: () => '普通文字' } } as unknown as ClipboardEvent<HTMLTextAreaElement>)
  expect(textPrevent).not.toHaveBeenCalled()
  const imagePrevent = vi.fn()
  handler({ preventDefault: imagePrevent, clipboardData: { files: [image], items: [{ kind: 'file', type: 'image/png', getAsFile: () => image }], getData: () => '' } } as unknown as ClipboardEvent<HTMLTextAreaElement>)
  await Promise.resolve()
  expect(imagePrevent).toHaveBeenCalledOnce()
  expect(onImages).toHaveBeenCalledExactlyOnceWith([image])
})

it('uses separated latest-button thresholds and bounds desktop outline movement', () => {
  expect(shouldShowLatest(240, 400, false)).toBe(false)
  expect(shouldShowLatest(241, 400, false)).toBe(true)
  expect(shouldShowLatest(121, 400, true)).toBe(true)
  expect(shouldShowLatest(120, 400, true)).toBe(false)
  expect(shouldShowLatest(600, 1000, false)).toBe(false)
  expect(shouldShowLatest(601, 1000, false)).toBe(true)
  expect(clampOutlineOffset(-20, 768)).toBe(0)
  expect(clampOutlineOffset(10000, 768)).toBe(248)
  expect(clampOutlineOffset(10000, 180)).toBe(0)
})

it('restores preview focus and clears only selection inside the dialog', () => {
  const trigger = document.createElement('button'), outside = document.createElement('p'), dialog = document.createElement('dialog'), inside = document.createElement('p')
  outside.textContent = '外部正文'; inside.textContent = '预览内容'; dialog.append(inside); document.body.append(trigger, outside, dialog)
  const selection = window.getSelection()!
  const outsideRange = document.createRange(); outsideRange.selectNodeContents(outside); selection.addRange(outsideRange)
  restorePreviewFocus(dialog, trigger)
  expect(document.activeElement).toBe(trigger)
  expect(selection.toString()).toBe('外部正文')
  selection.removeAllRanges()
  const insideRange = document.createRange(); insideRange.selectNodeContents(inside); selection.addRange(insideRange)
  restorePreviewFocus(dialog, trigger)
  expect(selection.rangeCount).toBe(0)
})
