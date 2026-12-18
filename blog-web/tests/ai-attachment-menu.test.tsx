import { act, createRef } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import AIAttachmentMenu from '../src/components/AIAttachmentMenu'

vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
const container = document.createElement('div')
document.body.append(container)
const root = createRoot(container)
const menuRef = createRef<HTMLDetailsElement>()
afterEach(async () => { await act(async () => root.render(null)); vi.restoreAllMocks() })

async function open(disabled = false) {
  await act(async () => root.render(<AIAttachmentMenu menuRef={menuRef} label="添加附件" disabled={disabled} onDisabled={() => {}}><button>照片或文件</button><button>拍照提问</button></AIAttachmentMenu>))
  vi.spyOn(menuRef.current!.querySelector('summary')!, 'getBoundingClientRect').mockReturnValue({ left: 24, right: 68, top: 500, bottom: 544, width: 44, height: 44, x: 24, y: 500, toJSON: () => ({}) })
  await act(async () => { menuRef.current!.open = true; menuRef.current!.dispatchEvent(new Event('toggle')) })
}

it('renders attachment choices outside the composer and closes on outside input', async () => {
  await open()
  const panel = document.querySelector('.ai-attach-options-floating')!
  expect(panel.parentElement).toBe(document.body)
  expect(menuRef.current!.querySelector('button')).toBeNull()
  expect(panel.querySelectorAll('button')).toHaveLength(2)
  await act(async () => document.body.dispatchEvent(new Event('pointerdown', { bubbles: true })))
  expect(document.querySelector('.ai-attach-options-floating')).toBeNull()
  expect(menuRef.current!.open).toBe(false)
})

it('restores the trigger after Escape and closes when sending becomes busy', async () => {
  await open()
  await act(async () => document.querySelector('.ai-attach-options-floating button')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })))
  expect(document.activeElement).toBe(menuRef.current!.querySelector('summary'))
  expect(document.querySelector('.ai-attach-options-floating')).toBeNull()
  await open()
  await act(async () => root.render(<AIAttachmentMenu menuRef={menuRef} label="添加附件" disabled onDisabled={() => {}}><button>照片或文件</button></AIAttachmentMenu>))
  expect(menuRef.current!.open).toBe(false)
  expect(document.querySelector('.ai-attach-options-floating')).toBeNull()
})

it('opens and navigates attachment choices from the keyboard without skipping the floating panel', async () => {
  await open()
  await act(async () => document.querySelector('.ai-attach-options-floating button')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })))
  const trigger = menuRef.current!.querySelector('summary')!
  await act(async () => trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true })))
  const choices = document.querySelectorAll('.ai-attach-options-floating button')
  expect(document.activeElement).toBe(choices[0])
  await act(async () => choices[0]!.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true })))
  expect(document.activeElement).toBe(choices[1])
  await act(async () => choices[1]!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })))
  expect(document.activeElement).toBe(trigger)
  expect(document.querySelector('.ai-attach-options-floating')).toBeNull()
})
