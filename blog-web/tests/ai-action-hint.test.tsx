import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import AIActionHint from '../src/components/AIActionHint'
import GlobalTooltip from '../src/components/GlobalTooltip'

afterEach(cleanup)

it('shows the themed hint on a disabled control without enabling submission', async () => {
  const submit = vi.fn()
  render(<><GlobalTooltip /><form onSubmit={event => { event.preventDefault(); submit() }}><AIActionHint label="发送"><button className="ai-send" type="submit" aria-label="发送" disabled>↑</button></AIActionHint></form></>)
  const button = screen.getByRole('button', { name: '发送' }) as HTMLButtonElement
  expect(button.disabled).toBe(true)
  expect(button.hasAttribute('title')).toBe(false)
  expect(screen.queryByRole('tooltip')).toBeNull()
  fireEvent.pointerOver(button)
  const hint = screen.getByRole('tooltip')
  expect(hint.textContent).toBe('发送')
  expect(button.getAttribute('aria-describedby')).toBe(hint.id)
  fireEvent.click(button)
  expect(submit).not.toHaveBeenCalled()
  fireEvent.pointerOut(button)
  await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull())
})

it('supports keyboard focus, Escape dismissal and the original submit action', () => {
  const submit = vi.fn()
  render(<><GlobalTooltip /><form onSubmit={event => { event.preventDefault(); submit() }}><AIActionHint label="发送"><button type="submit" aria-label="发送" aria-describedby="original-description">↑</button></AIActionHint></form></>)
  const button = screen.getByRole('button', { name: '发送' })
  fireEvent.focus(button)
  expect(button.getAttribute('aria-describedby')).toContain('original-description')
  expect(button.getAttribute('aria-describedby')).toContain(screen.getByRole('tooltip').id)
  fireEvent.keyDown(button, { key: 'Escape' })
  expect(screen.queryByRole('tooltip')).toBeNull()
  expect(button.getAttribute('aria-describedby')).toBe('original-description')
  fireEvent.blur(button); fireEvent.keyDown(button, { key: 'Tab' }); fireEvent.focus(button)
  expect(screen.getByRole('tooltip')).toBeTruthy()
  fireEvent.click(button)
  expect(submit).toHaveBeenCalledOnce()
  fireEvent.blur(button)
  expect(screen.queryByRole('tooltip')).toBeNull()
})

it('updates the visible hint when the send state changes', async () => {
  const { rerender } = render(<><GlobalTooltip /><AIActionHint label="发送"><button aria-label="发送">↑</button></AIActionHint></>)
  fireEvent.pointerOver(screen.getByRole('button', { name: '发送' }))
  rerender(<><GlobalTooltip /><AIActionHint label="正在回答…"><button aria-label="正在回答…" disabled>↑</button></AIActionHint></>)
  await waitFor(() => expect(screen.getByRole('tooltip').textContent).toBe('正在回答…'))
  expect((screen.getByRole('button', { name: '正在回答…' }) as HTMLButtonElement).disabled).toBe(true)
})
