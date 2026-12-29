import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import NoticeToast from '../src/components/NoticeToast'
import { dismissNotice, getNotice, notify, pauseNotice, requestNoticeDismiss, resumeNotice } from '../src/stores/notice'
import { setLocale } from '../src/i18n'

let hidden = false
beforeEach(() => {
  vi.useFakeTimers(); hidden = false; setLocale('zh-CN'); dismissNotice()
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
})
afterEach(() => { cleanup(); dismissNotice(); setLocale('zh-CN'); vi.useRealTimers(); vi.restoreAllMocks() })
function advance(ms: number) { act(() => { vi.advanceTimersByTime(ms) }) }
function show(text = '已退出登录。', kind: 'success' | 'error' = 'success') { act(() => notify(text, kind)); return getNotice()! }
function pointer(element: HTMLElement, name: 'pointerover' | 'pointerout', pointerType: 'mouse' | 'touch') {
  const event = new Event(name, { bubbles: true }); Object.defineProperty(event, 'pointerType', { value: pointerType }); fireEvent(element, event)
}

it('shows success for 2.2 seconds then leaves briefly before removing the notice', () => {
  render(<NoticeToast />); show()
  const close = screen.getByRole('button', { name: '关闭提示' }) as HTMLButtonElement
  expect(close.disabled).toBe(false)
  advance(2199); expect(screen.getByRole('status').dataset.state).toBe('visible')
  advance(1); expect(screen.getByRole('status').dataset.state).toBe('leaving')
  expect(close.disabled).toBe(true)
  advance(179); expect(screen.getByRole('status')).toBeTruthy()
  advance(1); expect(screen.queryByRole('status')).toBeNull()
})
it('gives errors four seconds and keeps their alert semantics and explicit close action', () => {
  render(<NoticeToast />); show('请求过于频繁，请稍后重试。', 'error')
  expect(screen.getByRole('alert').textContent).toContain('请求过于频繁')
  advance(3999); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
  advance(180); expect(screen.queryByRole('alert')).toBeNull()
})
it('restarts a replacement notice and old exit callbacks cannot remove it', () => {
  render(<NoticeToast />); const first = show(); advance(2200)
  const second = show(); expect(second.id).not.toBe(first.id)
  advance(180); expect(getNotice()?.id).toBe(second.id)
  advance(2019); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
it('ignores delayed pause, resume and dismiss requests from an older notice', () => {
  const first = show(); const second = show('第二条提示')
  pauseNotice(first.id, 'hover'); resumeNotice(first.id, 'hover'); requestNoticeDismiss(first.id)
  expect(getNotice()?.id).toBe(second.id); advance(2200); expect(getNotice()?.phase).toBe('leaving')
})
it('keeps remaining time until every overlapping pause reason is released', () => {
  const item = show(); advance(500)
  pauseNotice(item.id, 'hover'); pauseNotice(item.id, 'focus'); advance(6000)
  resumeNotice(item.id, 'hover'); advance(3000); expect(getNotice()?.phase).toBe('visible')
  resumeNotice(item.id, 'focus'); advance(1699); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
it('pauses mouse hovering and keyboard reading independently without taking focus', () => {
  render(<><NoticeToast /><button>页面操作</button></>); show()
  const toast = screen.getByRole('status'), close = screen.getByRole('button', { name: '关闭提示' }), outside = screen.getByRole('button', { name: '页面操作' })
  expect(document.activeElement).not.toBe(close)
  advance(600); pointer(toast, 'pointerover', 'mouse'); act(() => close.focus()); advance(5000)
  pointer(toast, 'pointerout', 'mouse'); advance(4000); expect(getNotice()?.phase).toBe('visible')
  act(() => outside.focus()); advance(1599); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
it('does not leave a touch-generated hover pause after a mobile tap', () => {
  render(<NoticeToast />); show(); pointer(screen.getByRole('status'), 'pointerover', 'touch')
  advance(2200); expect(getNotice()?.phase).toBe('leaving')
})
it('preserves remaining visible time while the page is hidden', () => {
  render(<NoticeToast />); show(); advance(500)
  hidden = true; fireEvent(document, new Event('visibilitychange')); advance(5000); expect(getNotice()?.phase).toBe('visible')
  hidden = false; fireEvent(document, new Event('visibilitychange')); advance(1699); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
it('cleans hover and focus pauses when the toast view unmounts', () => {
  const view = render(<NoticeToast />); show(); advance(500)
  pointer(screen.getByRole('status'), 'pointerover', 'mouse'); act(() => screen.getByRole('button', { name: '关闭提示' }).focus())
  view.unmount(); advance(1700); expect(getNotice()?.phase).toBe('leaving')
  advance(180); expect(getNotice()).toBeNull()
})
it('manual close fades out and a later notice remains unaffected', () => {
  render(<NoticeToast />); show(); fireEvent.click(screen.getByRole('button', { name: '关闭提示' }))
  expect(getNotice()?.phase).toBe('leaving'); advance(80)
  const next = show('新的提示'); advance(100); expect(getNotice()?.id).toBe(next.id)
  act(() => dismissNotice()); advance(5000); expect(getNotice()).toBeNull()
})
it('updates translated text without restarting the lifetime or replacing the close control', () => {
  render(<NoticeToast />); const item = show(); const close = screen.getByRole('button', { name: '关闭提示' }); advance(500)
  act(() => setLocale('en')); expect(getNotice()?.id).toBe(item.id)
  expect(screen.getByRole('status').textContent).not.toContain('已退出登录。')
  expect(screen.getByRole('button')).toBe(close); advance(1700); expect(getNotice()?.phase).toBe('leaving')
})
