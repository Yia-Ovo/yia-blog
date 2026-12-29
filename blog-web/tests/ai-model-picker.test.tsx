import { act, useState } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import AIModelPicker from '../src/components/AIModelPicker'
import type { AIModelKey, AIModelOption } from '../src/api/ai'

const models: AIModelOption[] = [{ id: 'default', name: 'GPT', model: 'fixture' }, { id: 'gemini', name: 'Gemini', model: 'fixture-gemini' }]
let container: HTMLDivElement, root: Root, mounted: boolean
let changes: ReturnType<typeof vi.fn>, frames: Map<number, FrameRequestCallback>, frameID: number
function Harness({ enabled = true, options = models }: { enabled?: boolean; options?: AIModelOption[] }) {
  const [value, setValue] = useState<AIModelKey>('default')
  return <form><button type="button" id="before-model">Before</button><AIModelPicker value={value} options={options} label="选择模型" title="Model binding" unavailableLabel="当前模型未启用" disabled={!enabled} onChange={next => { changes(next); setValue(next) }} /><button type="button" id="after-model">After</button></form>
}
beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  frames = new Map(); frameID = 0; changes = vi.fn(); mounted = true
  vi.stubGlobal('requestAnimationFrame', vi.fn((callback: FrameRequestCallback) => { const id = frameID++; frames.set(id, callback); return id }))
  vi.stubGlobal('cancelAnimationFrame', vi.fn((id: number) => frames.delete(id)))
  container = document.createElement('div'); document.body.append(container); root = createRoot(container)
})
afterEach(async () => { if (mounted) await act(async () => root.unmount()); container.remove(); vi.restoreAllMocks(); vi.unstubAllGlobals() })
const trigger = () => container.querySelector<HTMLButtonElement>('.ai-model-picker-trigger')!
const list = () => document.querySelector<HTMLDivElement>('.ai-model-picker-options')
const option = (id: string) => document.querySelector<HTMLButtonElement>(`.ai-model-picker-options [data-model-key="${id}"]`)!
const render = async (props: Parameters<typeof Harness>[0] = {}) => { await act(async () => root.render(<Harness {...props} />)) }
const show = async () => { await act(async () => trigger().click()) }
async function key(value: string, shiftKey = false) { await act(async () => { document.activeElement?.dispatchEvent(new KeyboardEvent('keydown', { key: value, bubbles: true, cancelable: true, shiftKey })) }) }

it('selects by keyboard, marks the current option, and restores focus without changing on Escape', async () => {
  await render()
  await act(async () => { trigger().focus(); trigger().dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true })) })
  expect(document.activeElement).toBe(option('default'))
  expect(option('default').getAttribute('aria-selected')).toBe('true')
  expect(option('default').querySelector('svg')).not.toBeNull()
  await key('End'); expect(document.activeElement).toBe(option('gemini'))
  await key('Home'); expect(document.activeElement).toBe(option('default'))
  await key('ArrowUp'); expect(document.activeElement).toBe(option('gemini'))
  await act(async () => option('gemini').click())
  expect(changes).toHaveBeenCalledExactlyOnceWith('gemini')
  expect(trigger().getAttribute('data-model-key')).toBe('gemini')
  expect(document.activeElement).toBe(trigger()); expect(list()).toBeNull()
  await show(); expect(document.activeElement).toBe(option('gemini'))
  await key('Escape'); expect(list()).toBeNull(); expect(document.activeElement).toBe(trigger())
  expect(changes).toHaveBeenCalledTimes(1)
})

it('closes when the same trigger is clicked after focus moves back from the portal', async () => {
  await render(); await show()
  expect(list()?.parentElement).toBe(document.body)
  await act(async () => trigger().focus())
  await act(async () => trigger().click())
  expect(list()).toBeNull(); expect(trigger().getAttribute('aria-expanded')).toBe('false')
  expect(document.activeElement).toBe(trigger()); expect(changes).not.toHaveBeenCalled()
})

it('returns keyboard focus to the current model when the open menu trigger is focused again', async () => {
  await render(); await show()
  await act(async () => trigger().focus())
  await key('ArrowDown')
  expect(document.activeElement).toBe(option('default'))
  expect(list()).not.toBeNull(); expect(changes).not.toHaveBeenCalled()
  await act(async () => trigger().focus())
  await key('ArrowUp')
  expect(document.activeElement).toBe(option('default'))
  expect(changes).not.toHaveBeenCalled()
})

it('starts list navigation at either boundary when no model option owns focus', async () => {
  await render(); await show()
  await act(async () => {
    trigger().focus()
    list()!.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowUp', bubbles: true, cancelable: true }))
  })
  expect(document.activeElement).toBe(option('gemini'))
  await act(async () => {
    trigger().focus()
    list()!.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true }))
  })
  expect(document.activeElement).toBe(option('default'))
  expect(changes).not.toHaveBeenCalled()
})

it('hands Tab back to the form and closes on outside focus or pointer input', async () => {
  await render(); await show(); await key('Tab')
  expect(list()).toBeNull(); expect(document.activeElement).toBe(trigger())
  await show(); await key('Tab', true)
  expect(list()).toBeNull(); expect(document.activeElement).toBe(trigger())
  await show(); await act(async () => container.querySelector<HTMLButtonElement>('#after-model')!.focus())
  expect(list()).toBeNull()
  await show(); await act(async () => container.querySelector('#before-model')!.dispatchEvent(new Event('pointerdown', { bubbles: true })))
  expect(list()).toBeNull(); expect(changes).not.toHaveBeenCalled()
})

it('closes immediately when busy and lets an unavailable current model switch to an available one', async () => {
  await render(); await show(); await render({ enabled: false })
  expect(list()).toBeNull(); expect(trigger().disabled).toBe(true)
  await act(async () => trigger().click()); expect(list()).toBeNull(); expect(changes).not.toHaveBeenCalled()
  await render({ options: [models[1]!] })
  expect(trigger().textContent).toContain('当前模型未启用')
  await show(); expect(document.activeElement).toBe(option('gemini'))
  await act(async () => option('gemini').click())
  expect(trigger().textContent).toBe('fixture-gemini'); expect(changes).toHaveBeenCalledExactlyOnceWith('gemini')
})

it('shows full model IDs in the trigger while keeping menu labels and request keys', async () => {
  await render({ options: [models[0]!, { id: 'gemini', name: 'CC', model: 'gemini-neon-fixture' }, { id: 'cc', name: 'Claude', model: 'gemini-4-neon-cc-format' }] })
  expect(trigger().textContent).toBe('fixture')
  await show()
  expect(option('default').querySelector('.ai-model-picker-option-label > span')?.textContent).toBe('GPT')
  expect(option('default').querySelector('small')?.textContent).toBe('fixture')
  expect(option('gemini').querySelector('.ai-model-picker-option-label > span')?.textContent).toBe('Neon')
  expect(option('gemini').querySelector('small')?.textContent).toBe('gemini-neon-fixture')
  expect(option('cc').querySelector('.ai-model-picker-option-label > span')?.textContent).toBe('gemini-4-neon-cc-format')
  expect(option('cc').querySelector('small')).toBeNull()
  await key('End'); expect(document.activeElement).toBe(option('cc'))
  await act(async () => option('cc').click())
  expect(changes).toHaveBeenLastCalledWith('cc')
  expect(trigger().textContent).toBe('gemini-4-neon-cc-format')
  expect(trigger().hasAttribute('title')).toBe(false)
  expect(trigger().dataset.tooltip).toContain('gemini-4-neon-cc-format')
  await show(); await key('ArrowUp')
  expect(document.activeElement).toBe(option('gemini'))
  await act(async () => option('gemini').click())
  expect(changes).toHaveBeenLastCalledWith('gemini')
  expect(trigger().textContent).toBe('gemini-neon-fixture')
  expect(trigger().hasAttribute('title')).toBe(false)
  expect(trigger().dataset.tooltip).toContain('gemini-neon-fixture')
  expect(document.activeElement).toBe(trigger())
})

it('shows one Sol choice for the identical default model without changing an existing binding', async () => {
  await render({ options: [
    { id: 'default', name: 'gpt-6.1-sol', model: 'gpt-6.1-sol' },
    { id: 'sol', name: 'Sol', model: 'gpt-6.1-sol' },
    { id: 'gemini', name: 'Neon', model: 'gemini-4-neon' },
    { id: 'cc', name: 'CC', model: 'gemini-4-neon-cc-format' },
    { id: 'deepseek', name: 'DeepSeek Flash', model: 'deepseek-flash' },
  ] })
  expect(trigger().textContent).toBe('gpt-6.1-sol')
  expect(trigger().dataset.modelKey).toBe('default')
  await show()
  expect(list()!.querySelectorAll('[role="option"]')).toHaveLength(4)
  expect(list()!.querySelector('[data-model-key="default"]')).toBeNull()
  expect(document.activeElement).toBe(option('sol'))
  expect(option('sol').getAttribute('aria-selected')).toBe('true')
  await key('Escape')
  expect(changes).not.toHaveBeenCalled()
  expect(trigger().dataset.modelKey).toBe('default')
  await show(); await act(async () => option('deepseek').click())
  expect(changes).toHaveBeenCalledExactlyOnceWith('deepseek')
})

it('retains a default channel when its actual model differs from Sol', async () => {
  await render({ options: [
    { id: 'default', name: 'GPT', model: 'different-model' },
    { id: 'sol', name: 'Sol', model: 'gpt-6.1-sol' },
  ] })
  await show()
  expect(list()!.querySelectorAll('[role="option"]')).toHaveLength(2)
  expect(option('default').getAttribute('aria-selected')).toBe('true')
  await act(async () => option('sol').click())
  expect(changes).toHaveBeenCalledExactlyOnceWith('sol')
})

it('preserves other provider choices even when they share an actual model ID', async () => {
  await render({ options: [
    { id: 'default', name: 'GPT', model: 'shared-model' },
    { id: 'cc', name: 'CC', model: 'shared-model' },
    { id: 'gemini', name: 'Neon', model: 'shared-model' },
    { id: 'future', name: 'Future provider', model: 'shared-model' },
  ] })
  await show()
  expect(list()!.querySelectorAll('[role="option"]')).toHaveLength(4)
  expect(option('default').getAttribute('aria-selected')).toBe('true')
  await act(async () => option('future').click())
  expect(changes).toHaveBeenCalledExactlyOnceWith('future')
})

it('keeps a short visual viewport reachable and scrolls keyboard choices inside its own list', async () => {
  const viewport = Object.assign(new EventTarget(), { width: 320, height: 90, offsetLeft: 0, offsetTop: 200 })
  vi.stubGlobal('visualViewport', viewport)
  await render()
  vi.spyOn(trigger(), 'getBoundingClientRect').mockReturnValue({ x: 300, y: 248, left: 300, top: 248, right: 400, bottom: 280, width: 100, height: 32, toJSON: () => ({}) })
  await show()
  expect(list()!.style.left).toBe('124px'); expect(list()!.style.top).toBe('208px'); expect(list()!.style.maxHeight).toBe('74px')
  Object.defineProperties(list()!, { clientHeight: { configurable: true, value: 44 }, scrollTop: { configurable: true, value: 0, writable: true } })
  Object.defineProperties(option('gemini'), { offsetTop: { configurable: true, value: 44 }, offsetHeight: { configurable: true, value: 44 } })
  await key('End'); expect(list()!.scrollTop).toBe(44)
  viewport.height = 160; viewport.offsetTop = 180
  await act(async () => { viewport.dispatchEvent(new Event('resize')); frames.get(0)?.(0) })
  expect(list()!.dataset.above).toBe('true'); expect(list()!.style.top).toBe('240px'); expect(list()!.style.maxHeight).toBe('52px')
})

it('coalesces resize work and cancels pending frames and portal contents on unmount', async () => {
  await render(); await show()
  await act(async () => { window.dispatchEvent(new Event('resize')); window.dispatchEvent(new Event('resize')) })
  expect(requestAnimationFrame).toHaveBeenCalledTimes(1)
  await act(async () => root.unmount()); mounted = false
  expect(cancelAnimationFrame).toHaveBeenCalledWith(0); expect(list()).toBeNull()
  window.dispatchEvent(new Event('resize')); expect(requestAnimationFrame).toHaveBeenCalledTimes(1)
})
