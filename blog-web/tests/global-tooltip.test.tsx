import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import GlobalTooltip from '../src/components/GlobalTooltip'

const originalShow = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'showPopover')
const originalHide = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'hidePopover')

it('hides an open workspace-menu hint while preserving other expanded details hints', async () => {
  render(<><GlobalTooltip /><details className="ai-workspace-tools"><summary data-tooltip="会话控制">工具菜单</summary><div>菜单内容</div></details><details open><summary data-tooltip="完整说明">普通说明</summary></details></>)
  const menu = screen.getByText('工具菜单'), other = screen.getByText('普通说明')
  fireEvent.pointerOver(menu); expect(screen.getByRole('tooltip').textContent).toBe('会话控制')
  act(() => { (menu.closest('details') as HTMLDetailsElement).open = true })
  await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull())
  fireEvent.pointerOver(menu); expect(screen.queryByRole('tooltip')).toBeNull()
  fireEvent.pointerOver(other); expect(screen.getByRole('tooltip').textContent).toBe('完整说明')
})
afterEach(() => {
  cleanup(); vi.restoreAllMocks(); vi.unstubAllGlobals()
  if (originalShow) Object.defineProperty(HTMLElement.prototype, 'showPopover', originalShow)
  else Reflect.deleteProperty(HTMLElement.prototype, 'showPopover')
  if (originalHide) Object.defineProperty(HTMLElement.prototype, 'hidePopover', originalHide)
  else Reflect.deleteProperty(HTMLElement.prototype, 'hidePopover')
})

it('keeps SVG child hover stable and does not enable a disabled button', async () => {
  const click = vi.fn()
  render(<><GlobalTooltip /><button disabled data-tooltip="无法发送" aria-label="发送" onClick={click}><svg><path data-testid="glyph" /></svg></button></>)
  const button = screen.getByRole('button'), glyph = screen.getByTestId('glyph')
  fireEvent.pointerOver(glyph)
  const bubble = screen.getByRole('tooltip')
  expect(bubble.textContent).toBe('无法发送')
  fireEvent.pointerOut(glyph, { relatedTarget: button }); fireEvent.pointerOver(button)
  expect(screen.getByRole('tooltip')).toBe(bubble)
  fireEvent.click(button); expect(click).not.toHaveBeenCalled()
  fireEvent.pointerOut(button, { relatedTarget: document.body })
  await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull())
})

it('keeps the visible hint cursor in sync with its owner without changing static text cursors', async () => {
  function Fixture({ disabled = false }: { disabled?: boolean }) {
    return <><GlobalTooltip /><style>{`.tooltip-cursor-owner { cursor: pointer; } .tooltip-cursor-owner:disabled { cursor: default; }`}</style><button className="tooltip-cursor-owner" disabled={disabled} data-tooltip="控件说明">操作</button><span data-tooltip="文字说明" style={{ cursor: 'text' }}>静态文字</span></>
  }
  const { rerender } = render(<Fixture />)
  const button = screen.getByRole('button')
  fireEvent.pointerOver(button)
  const bubble = screen.getByRole('tooltip')
  expect(bubble.style.cursor).toBe('pointer')
  rerender(<Fixture disabled />)
  await waitFor(() => expect(bubble.style.cursor).toBe('default'))
  expect(screen.getByRole('tooltip')).toBe(bubble)
  fireEvent.pointerOver(screen.getByText('静态文字'))
  expect(screen.getByRole('tooltip').textContent).toBe('文字说明')
  expect(screen.getByRole('tooltip').style.cursor).toBe('text')
})

it('shows chart descriptions when the tooltip owner is an SVG element', () => {
  render(<><GlobalTooltip /><svg role="img" aria-label="请求趋势"><rect data-testid="bar" data-tooltip="5 req · 5xx:0 · 429:0" /></svg></>)
  const bar = screen.getByTestId('bar')
  fireEvent.pointerOver(bar)
  const bubble = screen.getByRole('tooltip')
  expect(bubble.textContent).toBe('5 req · 5xx:0 · 429:0')
  expect(bar.getAttribute('aria-describedby')).toBe(bubble.id)
})

it('lets Escape reach the menu and does not reopen when the menu restores focus', () => {
  const escape = vi.fn()
  render(<><GlobalTooltip /><button data-tooltip="选择模型" aria-describedby="original" onKeyDown={event => { if (event.key === 'Escape') { escape(); event.currentTarget.focus() } }}>模型</button></>)
  const button = screen.getByRole('button')
  fireEvent.focusIn(button)
  const id = screen.getByRole('tooltip').id
  expect(button.getAttribute('aria-describedby')).toBe('original ' + id)
  button.setAttribute('aria-describedby', 'original ' + id + ' later-description')
  fireEvent.keyDown(button, { key: 'Escape' })
  expect(escape).toHaveBeenCalledOnce()
  expect(screen.queryByRole('tooltip')).toBeNull()
  expect(button.getAttribute('aria-describedby')).toBe('original later-description')
  fireEvent.focusIn(button)
  expect(screen.queryByRole('tooltip')).toBeNull()
  fireEvent.keyDown(button, { key: 'Tab' }); fireEvent.focusIn(button)
  expect(screen.getByRole('tooltip')).toBeTruthy()
})

it('keeps touch focus quiet and restores hints for keyboard navigation', () => {
  render(<><GlobalTooltip /><button data-tooltip="模型说明">模型</button></>)
  const button = screen.getByRole('button')
  const event = new Event('pointerdown', { bubbles: true }); Object.defineProperty(event, 'pointerType', { value: 'touch' })
  act(() => button.dispatchEvent(event)); fireEvent.focusIn(button)
  expect(screen.queryByRole('tooltip')).toBeNull()
  fireEvent.keyDown(button, { key: 'Tab' }); fireEvent.focusIn(button)
  expect(screen.getByRole('tooltip').textContent).toBe('模型说明')
})

it('keeps React replacement descriptions and restores the active tooltip association', async () => {
  const { rerender } = render(<><GlobalTooltip /><button data-tooltip="完整说明" aria-describedby="original-description">模型</button></>)
  const button = screen.getByRole('button')
  fireEvent.pointerOver(button)
  const id = screen.getByRole('tooltip').id
  rerender(<><GlobalTooltip /><button data-tooltip="完整说明" aria-describedby="new-description">模型</button></>)
  await waitFor(() => expect(button.getAttribute('aria-describedby')).toBe('new-description ' + id))
  fireEvent.keyDown(button, { key: 'Escape' })
  expect(button.getAttribute('aria-describedby')).toBe('new-description')
})

it('updates translated descriptions and clears a reused control on route changes', async () => {
  const { rerender, unmount } = render(<><GlobalTooltip scope="route_A" /><button data-tooltip="原文说明">模型</button></>)
  const button = screen.getByRole('button')
  fireEvent.pointerOver(button)
  rerender(<><GlobalTooltip scope="route_A" /><button data-tooltip="Original description">模型</button></>)
  await waitFor(() => expect(screen.getByRole('tooltip').textContent).toBe('Original description'))
  rerender(<><GlobalTooltip scope="route_B" /><button data-tooltip="Original description">模型</button></>)
  expect(screen.queryByRole('tooltip')).toBeNull(); expect(button.hasAttribute('aria-describedby')).toBe(false)
  fireEvent.pointerOver(button); expect(screen.getByRole('tooltip')).toBeTruthy()
  unmount(); expect(button.hasAttribute('aria-describedby')).toBe(false)
  fireEvent.pointerOver(button); expect(screen.queryByRole('tooltip')).toBeNull()
})

it('keeps modal hints inside the open dialog and removes them on close or target removal', async () => {
  const { rerender } = render(<><GlobalTooltip /><dialog open><button data-tooltip="弹窗说明">关闭</button></dialog></>)
  const button = screen.getByRole('button')
  vi.spyOn(button.closest('dialog')!, 'getBoundingClientRect').mockReturnValue({ left: 0, top: 0, width: 600, height: 500, right: 600, bottom: 500, x: 0, y: 0, toJSON: () => ({}) })
  fireEvent.pointerOver(button)
  expect(screen.getByRole('tooltip').parentElement).toBe(button.closest('dialog'))
  button.closest('dialog')!.open = false
  await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull())
  rerender(<><GlobalTooltip /><button data-tooltip="页面说明">页面按钮</button></>)
  fireEvent.pointerOver(screen.getByRole('button'))
  rerender(<GlobalTooltip />)
  await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull())
})

it('clamps the bubble to a short visual viewport and permits scrolling its text', () => {
  vi.stubGlobal('visualViewport', Object.assign(new EventTarget(), { width: 180, height: 80, offsetLeft: 20, offsetTop: 200 }))
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    const tooltip = this.getAttribute('role') === 'tooltip'
    return { left: tooltip ? 0 : 170, top: tooltip ? 0 : 242, width: tooltip ? 100 : 40, height: tooltip ? 30 : 30, right: tooltip ? 100 : 210, bottom: tooltip ? 30 : 272, x: 0, y: 0, toJSON: () => ({}) }
  })
  render(<><GlobalTooltip /><button data-tooltip="完整多行说明">模型</button></>)
  fireEvent.pointerOver(screen.getByRole('button'))
  const bubble = screen.getByRole('tooltip')
  expect(bubble.style.left).toBe('92px'); expect(bubble.style.top).toBe('208px')
  expect(Number.parseFloat(bubble.style.top) + Number.parseFloat(bubble.style.maxHeight)).toBeLessThan(242)
  expect(bubble.style.maxWidth).toBe('164px'); expect(bubble.style.maxHeight).toBe('26px')
  fireEvent.pointerDown(bubble); expect(screen.getByRole('tooltip')).toBe(bubble)
  fireEvent.scroll(bubble); expect(screen.getByRole('tooltip')).toBe(bubble)
  fireEvent.scroll(window); expect(screen.queryByRole('tooltip')).toBeNull()
})

it('uses the native top layer without stealing focus and closes it with the hint', () => {
  const show = vi.fn(), hide = vi.fn()
  Object.defineProperty(HTMLElement.prototype, 'showPopover', { configurable: true, value: show })
  Object.defineProperty(HTMLElement.prototype, 'hidePopover', { configurable: true, value: hide })
  render(<><GlobalTooltip /><button data-tooltip="模型说明">模型</button></>)
  const button = screen.getByRole('button')
  act(() => button.focus())
  expect(screen.getByRole('tooltip').getAttribute('popover')).toBe('manual')
  expect(show).toHaveBeenCalledOnce(); expect(document.activeElement).toBe(button)
  fireEvent.keyDown(button, { key: 'Escape' })
  expect(hide).toHaveBeenCalledOnce(); expect(document.activeElement).toBe(button)
})

it('removes the popover attribute when native display fails and falls back to the portal', async () => {
  const show = vi.fn(() => { throw new Error('synthetic unsupported display') })
  Object.defineProperty(HTMLElement.prototype, 'showPopover', { configurable: true, value: show })
  Object.defineProperty(HTMLElement.prototype, 'hidePopover', { configurable: true, value: vi.fn() })
  render(<><GlobalTooltip /><button data-tooltip="模型说明">模型</button></>)
  fireEvent.pointerOver(screen.getByRole('button'))
  await waitFor(() => expect(screen.getByRole('tooltip').hasAttribute('popover')).toBe(false))
  expect(screen.getByRole('tooltip').parentElement).toBe(document.body)
  expect(show).toHaveBeenCalledOnce()
})
