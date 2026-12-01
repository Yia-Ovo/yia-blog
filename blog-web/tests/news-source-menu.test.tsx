import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import NewsSourceMenu from '../src/components/NewsSourceMenu'

let container: HTMLDivElement, root: Root
const options = [{ value: '' as const, label: '所有来源' }, { value: 'claude' as const, label: 'Claude' }, { value: 'openai' as const, label: 'OpenAI' }]
beforeEach(() => { vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true); container = document.createElement('div'); document.body.append(container); root = createRoot(container) })
afterEach(async () => { await act(async () => root.unmount()); container.remove(); vi.unstubAllGlobals() })

it('focuses the current source, supports keyboard navigation, and returns focus after a choice', async () => {
 const change=vi.fn();await act(async()=>root.render(<NewsSourceMenu value="claude" options={options} label="资讯方向" onChange={change} />))
 const trigger=container.querySelector<HTMLButtonElement>('[aria-haspopup="listbox"]')!;await act(async()=>trigger.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowDown',bubbles:true})))
 expect(document.activeElement?.textContent).toBe('Claude');const panel=container.querySelector<HTMLDivElement>('[role="listbox"]')!
 await act(async()=>panel.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowDown',bubbles:true})));expect(document.activeElement?.textContent).toBe('OpenAI')
 await act(async()=>(document.activeElement as HTMLButtonElement).click());expect(change).toHaveBeenCalledWith('openai');expect(container.querySelector('[role="listbox"]')).toBeNull();expect(document.activeElement).toBe(trigger)
})

it('dismisses on Escape and outside focus without changing the selected source', async () => {
 const change=vi.fn();await act(async()=>root.render(<><NewsSourceMenu value="" options={options} label="资讯方向" onChange={change} /><button id="outside">外部</button></>))
 const trigger=container.querySelector<HTMLButtonElement>('[aria-haspopup="listbox"]')!;await act(async()=>trigger.click());await act(async()=>document.activeElement!.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true})))
 expect(container.querySelector('[role="listbox"]')).toBeNull();expect(document.activeElement).toBe(trigger);expect(change).not.toHaveBeenCalled()
 await act(async()=>trigger.click());await act(async()=>container.querySelector<HTMLButtonElement>('#outside')!.focus());expect(container.querySelector('[role="listbox"]')).toBeNull();expect(change).not.toHaveBeenCalled()
})
