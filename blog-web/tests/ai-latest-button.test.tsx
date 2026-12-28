import { useRef } from 'react'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it } from 'vitest'
import useAILatestButton from '../src/hooks/useAILatestButton'
afterEach(cleanup)
function View({ scope = 'one' }: { scope?: string }) {
  const pane = useRef<HTMLDivElement>(null)
  const { showLatest, updateLatest, resetLatest, markUserScroll, markScrollKey } = useAILatestButton(pane, scope)
  return <><div data-testid="pane" ref={pane} onScroll={() => updateLatest(true)} onWheel={markUserScroll} onTouchMove={markUserScroll} onKeyDown={markScrollKey}><article className="ai-message">原文</article></div><button onClick={() => updateLatest(false)}>程序更新</button><button onClick={resetLatest}>回底</button>{showLatest && <button>最新</button>}</>
}
function setup() {
  const view = render(<View />), pane = screen.getByTestId('pane')
  const geometry = { top: 1000, height: 2000 }
  Object.defineProperties(pane, { scrollTop: { configurable: true, get: () => geometry.top }, scrollHeight: { configurable: true, get: () => geometry.height }, clientHeight: { configurable: true, value: 500 } })
  fireEvent.click(screen.getByText('程序更新'))
  return { ...view, pane, geometry }
}
it('does not show initially, during content growth, or on scroll events without a gesture', () => {
  const { pane, geometry } = setup()
  geometry.height = 3000; geometry.top = 800
  fireEvent.click(screen.getByText('程序更新')); fireEvent.scroll(pane)
  expect(screen.queryByText('最新')).toBeNull()
})
it('requires actual manual travel before showing and hides near the bottom', () => {
  const { pane, geometry } = setup()
  fireEvent.wheel(pane)
  geometry.top = 920; fireEvent.scroll(pane); expect(screen.queryByText('最新')).toBeNull()
  geometry.top = 860; fireEvent.scroll(pane); expect(screen.getByText('最新')).toBeTruthy()
  geometry.top = 1480; fireEvent.scroll(pane); expect(screen.queryByText('最新')).toBeNull()
})
it('does not unlock from content growth after manual travel near the bottom', () => {
  const { pane, geometry } = setup()
  geometry.top = 1500; fireEvent.click(screen.getByText('程序更新'))
  fireEvent.wheel(pane)
  for (const top of [1430, 1450, 1410]) { geometry.top = top; fireEvent.scroll(pane) }
  expect(screen.queryByText('最新')).toBeNull()
  geometry.height = 2300; fireEvent.click(screen.getByText('程序更新')); fireEvent.scroll(pane)
  expect(screen.queryByText('最新')).toBeNull()
  fireEvent.wheel(pane); geometry.top = 1390; fireEvent.scroll(pane)
  expect(screen.getByText('最新')).toBeTruthy()
})
it('supports touch and scrolling keys without treating text keys as scrolling', () => {
  const { pane, geometry } = setup()
  fireEvent.keyDown(pane, { key: 'a' }); geometry.top = 800; fireEvent.scroll(pane)
  expect(screen.queryByText('最新')).toBeNull()
  fireEvent.keyDown(pane, { key: 'PageUp' }); geometry.top = 650; fireEvent.scroll(pane)
  expect(screen.getByText('最新')).toBeTruthy()
  fireEvent.click(screen.getByText('回底')); fireEvent.touchMove(pane); geometry.top = 500; fireEvent.scroll(pane)
  expect(screen.getByText('最新')).toBeTruthy()
})
it('does not treat a return-to-bottom animation as a gesture and resets on chat changes', () => {
  const { pane, geometry, rerender } = setup()
  fireEvent.wheel(pane); geometry.top = 850; fireEvent.scroll(pane)
  expect(screen.getByText('最新')).toBeTruthy()
  fireEvent.click(screen.getByText('回底')); geometry.top = 1000; fireEvent.scroll(pane)
  expect(screen.queryByText('最新')).toBeNull()
  fireEvent.wheel(pane); geometry.top = 800; fireEvent.scroll(pane)
  expect(screen.getByText('最新')).toBeTruthy()
  rerender(<View scope="two" />); expect(screen.queryByText('最新')).toBeNull()
})
