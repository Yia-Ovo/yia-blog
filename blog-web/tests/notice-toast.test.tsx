import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import NoticeToast from '../src/components/NoticeToast'
import { dismissNotice, getNotice, notify, pauseNotice, requestNoticeDismiss, resumeNotice, type NoticeKind } from '../src/stores/notice'
import { setLocale } from '../src/i18n'

let hidden = false
beforeEach(() => {
  vi.useFakeTimers(); hidden = false; setLocale('zh-CN'); dismissNotice()
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
})
afterEach(() => { cleanup(); dismissNotice(); setLocale('zh-CN'); vi.useRealTimers(); vi.restoreAllMocks() })
function advance(ms: number) { act(() => { vi.advanceTimersByTime(ms) }) }
function show(text = '已退出登录。', kind: NoticeKind = 'success') { act(() => notify(text, kind)); return getNotice()! }
function pointer(element: HTMLElement, name: 'pointerover' | 'pointerout', pointerType: 'mouse' | 'touch') {
  const event = new Event(name, { bubbles: true }); Object.defineProperty(event, 'pointerType', { value: pointerType }); fireEvent(element, event)
}

it('shows success for 3 seconds then leaves briefly before removing the notice', () => {
  render(<NoticeToast />); show()
  expect(screen.queryByRole('button')).toBeNull()
  expect(screen.getByRole('status').style.getPropertyValue('--notice-breathe')).toBe('3000ms')
  advance(2999); expect(screen.getByRole('status').dataset.state).toBe('visible')
  advance(1); expect(screen.getByRole('status').dataset.state).toBe('leaving')
  advance(179); expect(screen.getByRole('status')).toBeTruthy()
  advance(1); expect(screen.queryByRole('status')).toBeNull()
})
it('gives errors four seconds and keeps their alert semantics without a close control', () => {
  render(<NoticeToast />); show('请求过于频繁，请稍后重试。', 'error')
  expect(screen.getByRole('alert').textContent).toContain('请求过于频繁')
  expect(screen.getByRole('alert').style.getPropertyValue('--notice-breathe')).toBe('4000ms')
  expect(screen.queryByRole('button')).toBeNull()
  advance(3999); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
  advance(180); expect(screen.queryByRole('alert')).toBeNull()
})
it('marks logout notices with the logout glyph and no close control', () => {
  render(<NoticeToast />); show('已退出登录。', 'logout')
  const toast = screen.getByRole('status')
  expect(toast.classList.contains('logout')).toBe(true)
  expect(toast.querySelector('.notice-toast-mark')?.innerHTML).toContain('M9 4H3v16h6')
  expect(screen.queryByRole('button')).toBeNull()
  expect(toast.style.getPropertyValue('--notice-breathe')).toBe('3000ms')
  advance(3000); expect(getNotice()?.phase).toBe('leaving')
})
it('restarts a replacement notice and old exit callbacks cannot remove it', () => {
  render(<NoticeToast />); const first = show(); advance(3000)
  const second = show(); expect(second.id).not.toBe(first.id)
  advance(180); expect(getNotice()?.id).toBe(second.id)
  advance(2819); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
it('ignores delayed pause, resume and dismiss requests from an older notice', () => {
  const first = show(); const second = show('第二条提示')
  pauseNotice(first.id, 'hover'); resumeNotice(first.id, 'hover'); requestNoticeDismiss(first.id)
  expect(getNotice()?.id).toBe(second.id); advance(3000); expect(getNotice()?.phase).toBe('leaving')
})
it('keeps remaining time until every overlapping pause reason is released', () => {
  const item = show(); advance(500)
  pauseNotice(item.id, 'hover'); pauseNotice(item.id, 'focus'); advance(6000)
  resumeNotice(item.id, 'hover'); advance(3000); expect(getNotice()?.phase).toBe('visible')
  resumeNotice(item.id, 'focus'); advance(2499); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
it('pauses mouse hovering without taking page focus', () => {
  render(<><NoticeToast /><button>页面操作</button></>); show()
  const toast = screen.getByRole('status')
  expect(document.activeElement).toBe(document.body)
  advance(600); pointer(toast, 'pointerover', 'mouse'); advance(5000)
  pointer(toast, 'pointerout', 'mouse'); expect(document.activeElement).toBe(document.body)
  advance(2399); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
it('does not leave a touch-generated hover pause after a mobile tap', () => {
  render(<NoticeToast />); show(); pointer(screen.getByRole('status'), 'pointerover', 'touch')
  advance(3000); expect(getNotice()?.phase).toBe('leaving')
})
it('preserves remaining visible time while the page is hidden', () => {
  render(<NoticeToast />); show(); advance(500)
  hidden = true; fireEvent(document, new Event('visibilitychange')); advance(5000); expect(getNotice()?.phase).toBe('visible')
  hidden = false; fireEvent(document, new Event('visibilitychange')); advance(2499); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
it('cleans hover pauses when the toast view unmounts', () => {
  const view = render(<NoticeToast />); show(); advance(500)
  pointer(screen.getByRole('status'), 'pointerover', 'mouse')
  view.unmount(); advance(2500); expect(getNotice()?.phase).toBe('leaving')
  advance(180); expect(getNotice()).toBeNull()
})
it('updates translated text without restarting the lifetime or replacing the notice', () => {
  render(<NoticeToast />); const item = show(); const toast = screen.getByRole('status'); advance(500)
  act(() => setLocale('en')); expect(getNotice()?.id).toBe(item.id)
  expect(screen.getByRole('status').textContent).not.toContain('已退出登录。')
  expect(screen.getByRole('status')).toBe(toast)
  advance(2499); expect(getNotice()?.phase).toBe('visible')
  advance(1); expect(getNotice()?.phase).toBe('leaving')
})
