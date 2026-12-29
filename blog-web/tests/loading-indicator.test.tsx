import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import StatePanel from '../src/components/StatePanel'
import LoadingIndicator from '../src/components/LoadingIndicator'

afterEach(cleanup)
it('keeps one live status region for the original loading message', () => {
  render(<div role="status"><LoadingIndicator label="正在读取对话…" /></div>)
  expect(screen.getAllByRole('status')).toHaveLength(1)
  expect(screen.getByRole('status').textContent).toBe('正在读取对话')
  const status = screen.getByRole('status')
  expect(status.querySelector('.loading-indicator-label')?.nextElementSibling?.getAttribute('aria-hidden')).toBe('true')
})
it('does not reset an existing focused draft while the loading message changes', () => {
  const view = render(<><div role="status"><LoadingIndicator label="正在读取对话…" /></div><input aria-label="草稿" defaultValue="未发送的问题" /></>)
  const field = screen.getByRole('textbox') as HTMLInputElement; field.value = '正在编辑的原文'; field.focus()
  view.rerender(<><div role="status"><LoadingIndicator label="正在切换对话…" /></div><input aria-label="草稿" defaultValue="未发送的问题" /></>)
  expect(screen.getByRole('textbox')).toBe(field); expect(field.value).toBe('正在编辑的原文'); expect(document.activeElement).toBe(field)
  expect(screen.getByRole('status').textContent).toBe('正在切换对话')
})
it('removes trailing literal dots in translated labels without changing the original loading message', () => {
  const message = 'Loading conversation...'
  render(<div role="status"><LoadingIndicator label={message} /></div>)
  expect(screen.getByRole('status').textContent).toBe('Loading conversation')
  expect(message).toBe('Loading conversation...')
})
it('preserves loading-panel semantics while replacing the old clock decoration', () => {
  render(<StatePanel kind="loading" title="正在读取对话…" />)
  expect(screen.getAllByRole('status')).toHaveLength(1)
  expect(screen.getByRole('status').getAttribute('aria-busy')).toBe('true')
  expect(screen.getByRole('heading').textContent).toBe('正在读取对话…')
})
