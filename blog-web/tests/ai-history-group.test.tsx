import '../src/i18n/aiWorkspace'
import type { ComponentProps } from 'react'
import { cleanup, fireEvent, render } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import AIHistorySidebarContent from '../src/components/AIHistorySidebarContent'

afterEach(() => cleanup())
it('groups trusted cloud origins while keeping an unrelated matching title separate', () => {
  const selectWeb = vi.fn(), selectLink = vi.fn()
  const props: ComponentProps<typeof AIHistorySidebarContent> = {
    overview: { model: 'gpt-6.1-sol', memory: '', daily_limit: 50, used: 0, knowledge_documents: 0, private_knowledge_enabled: false, conversations: [] },
    privateKnowledge: false, projectLinkID: '', originalMode: false, localThreadID: '', selected: 'cloud',
    sending: false, importBusy: false, attachmentBusy: false, importsLoaded: true, overviewRefreshError: '', overviewRefreshBusy: false,
    importError: '', importDirectoryError: '', modelOptions: [],
    entries: [
      { id: 'parent', title: 'yia-blog', source: 'link', updatedAt: '2026-12-27' },
      { id: 'cloud', title: 'yia-blog', source: 'web', originLinkId: 'parent', updatedAt: '2026-12-27' },
      { id: 'unrelated', title: 'yia-blog', source: 'web', updatedAt: '2026-12-27' },
    ],
    onNewThread: vi.fn(), onSelectLink: selectLink, onSelectImport: vi.fn(), onSelectWeb: selectWeb, onRefreshOverview: vi.fn(),
  }
  const { container } = render(<AIHistorySidebarContent {...props} />)
  const group = container.querySelector('.ai-history-group')!
  expect(group.querySelectorAll('button')).toHaveLength(2)
  expect(container.querySelectorAll('.ai-conversation-list > button')).toHaveLength(1)
  const child = group.querySelector<HTMLButtonElement>('.ai-history-linked-child')!
  expect(child.getAttribute('aria-current')).toBe('true')
  fireEvent.click(child)
  expect(selectWeb).toHaveBeenCalledWith('cloud'); expect(selectLink).not.toHaveBeenCalled()
})

it('suppresses sidebar errors while the composer notice already owns the failure', () => {
  const props: ComponentProps<typeof AIHistorySidebarContent> = {
    overview: { model: 'gpt-6.1-sol', memory: '', daily_limit: 50, used: 0, knowledge_documents: 0, private_knowledge_enabled: true, conversations: [] },
    privateKnowledge: true, projectLinkID: '', originalMode: false, localThreadID: '', selected: '',
    sending: false, importBusy: false, attachmentBusy: false, importsLoaded: true, overviewRefreshError: '对话列表刷新失败', overviewRefreshBusy: false,
    importError: '目录错误', importDirectoryError: '目录刷新失败', modelOptions: [], entries: [],
    onNewThread: vi.fn(), onSelectLink: vi.fn(), onSelectImport: vi.fn(), onSelectWeb: vi.fn(), onRefreshOverview: vi.fn(),
  }
  const view = render(<AIHistorySidebarContent {...props} />)
  expect(view.container.querySelectorAll('.form-error')).toHaveLength(2)
  view.rerender(<AIHistorySidebarContent {...props} suppressErrors />)
  expect(view.container.querySelector('.form-error')).toBeNull()
  expect(view.container.querySelector('.ai-overview-error')).toBeNull()
})
