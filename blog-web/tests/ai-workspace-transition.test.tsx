import '../src/i18n/ai'
import { useRef, type ComponentProps } from 'react'
import { cleanup, render } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import AIWorkspaceView from '../src/components/AIWorkspaceView'
import type { AIMessage } from '../src/api/ai'

const originalAnimate = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'animate')
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  if (originalAnimate) Object.defineProperty(HTMLElement.prototype, 'animate', originalAnimate)
  else Reflect.deleteProperty(HTMLElement.prototype, 'animate')
})

type Props = ComponentProps<typeof AIWorkspaceView>
const messages = (id: string): AIMessage[] => [
  { id, role: 'user', content: '问题 ' + id, status: 'completed', create_at: '', sources: [] },
  { id: id + '-answer', role: 'assistant', content: '回答 ' + id, status: 'completed', create_at: '', sources: [] },
]

function View({ selected, snapshot, switching = false }: { selected: string; snapshot?: AIMessage[]; switching?: boolean }) {
  const refs: Props['refs'] = {
    messagesPane: useRef(null), messageContent: useRef(null), chatProgress: useRef(null),
    lastProgrammaticTop: useRef(null), historyDialog: useRef(null),
  }
  const actions: Props['actions'] = {
    load: async () => {}, toggleFocus: () => {}, toggleReading: () => {}, remove: async () => {}, scrollMessages: () => {}, attachmentLoaded: () => {},
    jumpToLatest: () => {}, onManualScroll: () => {}, markUserScroll: () => {}, markScrollKey: () => {}, markScrollbarScroll: () => {},
    setImagePreview: () => {}, retryReply: async () => {}, beginEdit: () => {}, messageAction: async () => {},
  }
  const fork: Props['fork'] = {
    forkSourceDialog: useRef(null), forkSource: null, forkSourceBusy: false, forkSourceError: '',
    closeForkSource: () => {}, readForkSource: async () => {},
  }
  return <AIWorkspaceView
    state={{ ready: true, focusMode: false, readingMode: false, loading: false, loadError: '', isMobile: false, isCompactMobile: false,
      chatTitle: selected, originalMode: false, adminRole: 0, used: 0, dailyLimit: 50, selected, importUnavailable: false, waiting: false, sending: false,
      isSwitchingChat: switching, error: '', importError: '', forkError: '', visibleMessages: snapshot, privateKnowledge: false, localThreadID: '',
      modelOptions: [{ id: 'default', name: 'Default', model: 'default-model' }], retryDisabled: false, operationDisabled: false,
      webActionsAvailable: true, webRetryAvailable: true, hasPendingWebReply: false, liveStream: null, activeHistoryID: '', sharedMode: false,
      showLatest: false, imagePreview: null }}
    refs={refs} actions={actions} fork={fork} history={null} projectChat={null} bridgePanel={null} leadingMessages={null}
    studyStatus={null} queueRecords={null} bridgeStatus={null} composer={null} resources={null}
  />
}

it('fades message content once per conversation switch, including cached switches, without animating ordinary updates', () => {
  vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() })))
  const cancel = vi.fn()
  const animate = vi.fn(function(this: HTMLElement, _frames: Keyframe[], _options: KeyframeAnimationOptions) { return { cancel } as unknown as Animation })
  Object.defineProperty(HTMLElement.prototype, 'animate', { configurable: true, value: animate })
  const view = render(<View selected="chat-a" snapshot={messages('a')} />)
  animate.mockClear()

  view.rerender(<View selected="chat-b" snapshot={messages('b')} />)
  expect(animate).toHaveBeenCalledOnce()
  expect(animate.mock.contexts[0]).toBe(view.container.querySelector('.ai-message-content'))
  expect(animate.mock.calls[0]![0]).toEqual([{ opacity: .68 }, { opacity: 1 }])
  expect(animate.mock.calls[0]![1]).toEqual({ duration: 280, easing: 'cubic-bezier(.22, 1, .36, 1)' })

  cancel.mockClear()
  view.rerender(<View selected="chat-c" snapshot={undefined} switching />)
  expect(cancel).toHaveBeenCalledOnce()
  view.rerender(<View selected="chat-c" snapshot={messages('c')} />)
  expect(animate).toHaveBeenCalledTimes(2)

  view.rerender(<View selected="chat-c" snapshot={[...messages('c'), { id: 'stream', role: 'assistant', content: '更多内容', status: 'pending', create_at: '', sources: [] }]} />)
  expect(animate).toHaveBeenCalledTimes(2)
})
