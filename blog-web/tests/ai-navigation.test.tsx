import { act, createRef } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AIView from '../src/views/AIView'
import AIProjectLinkChat, { clearProjectDetailCache } from '../src/components/AIProjectLinkPanel'
import { extractChatOutline } from '../src/lib/aiOutline'
import { clearSession, saveSession } from '../src/stores/session'
import { setLocale } from '../src/i18n'
import { AIWorkspaceLayoutContext, type AIWorkspaceDraft } from '../src/components/AIWorkspaceLayoutContext'

let container: HTMLDivElement
let root: Root
const reply = (data: unknown, code = 200, msg = '') =>
  new Response(JSON.stringify({ code, data, msg }), { headers: { 'Content-Type': 'application/json' } })
const login = (token = 'nav-admin-token') => ({
  token,
  expire: '',
  data: { id: 1, role: 0 as const, status: 1 as const, avatar: '' },
})

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  Object.defineProperties(HTMLDialogElement.prototype, {
    showModal: { configurable: true, value: function (this: HTMLDialogElement) { this.open = true } },
    close: { configurable: true, value: function (this: HTMLDialogElement) { this.open = false; this.dispatchEvent(new Event('close')) } },
  })
  clearProjectDetailCache()
  clearSession('user')
  clearSession('admin')
  setLocale('zh-CN')
  saveSession('admin', login())
  container = document.createElement('div')
  document.body.append(container)
  root = createRoot(container)
})

afterEach(async () => {
  await act(async () => root.unmount())
  container.remove()
  clearProjectDetailCache()
  clearSession('admin')
  clearSession('user')
  setLocale('zh-CN')
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function setInput(text: string) {
  const field = container.querySelector<HTMLTextAreaElement>('#ai-question')!
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')!.set!.call(field, text)
  field.dispatchEvent(new Event('input', { bubbles: true }))
}

describe('extractChatOutline boundary rules', () => {
  it('extracts two-level turns and answer headings while ignoring details/pre/blockquote and keeping emoji boundaries intact', () => {
    const rootEl = document.createElement('div')
    const longEmoji = '🚀'.repeat(40)
    rootEl.innerHTML = `
      <article class="ai-message ai-message-user"><p>${longEmoji}</p></article>
      <article class="ai-message ai-message-assistant">
        <div class="ai-answer">
          <h2>问题背景</h2>
          <h3>可能原因</h3>
          <p class="ai-lead-heading"><strong>独立小标题</strong></p>
          <details><summary>折叠</summary><h2>不应提取的折叠标题</h2></details>
          <blockquote><h2>不应提取的引用标题</h2></blockquote>
          <pre><h2>不应提取的代码标题</h2></pre>
        </div>
      </article>
      <article class="ai-message ai-message-user">
        <div class="ai-message-attachments"><figure><figcaption>error.png</figcaption></figure></div>
      </article>
    `
    const turns = extractChatOutline(rootEl, '提问')
    expect(turns).toHaveLength(2)
    expect(Array.from(turns[0]!.label)).toHaveLength(37) // 36 emoji + '…'
    expect(turns[0]!.label.endsWith('…')).toBe(true)
    expect(turns[0]!.headings.map(h => `${h.level}:${h.label}`)).toEqual([
      '2:问题背景',
      '3:可能原因',
      '3:独立小标题',
    ])
    expect(turns[1]!.label).toBe('error.png')
    // DOM 锚点必须与提取结果一一对应
    expect(rootEl.querySelector(`[data-outline-id="${turns[0]!.id}"]`)).not.toBeNull()
    expect(rootEl.querySelector(`[data-outline-id="${turns[0]!.headings[0]!.id}"]`)?.textContent).toBe('问题背景')
  })
})

describe('AI session switch anti-flicker boundaries (A1-A4)', () => {
  it('A1: keeps prior web conversation dimmed while switching to uncached chat, blocks send during switch, then replaces stale preview with a retry placeholder on error', async () => {
    let resolveA!: (value: Response) => void
    let resolveB!: (value: Response) => void
    let sendCalls = 0
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/overview')) {
        return reply({
          model: 'Sol',
          models: [{ id: 'default', name: 'Sol', model: 'sol-1' }],
          private_knowledge_enabled: false,
          web_search_enabled: true,
          conversations: [
            { id: 'conv-a', title: '会话 A', context_mode: 'general', model_key: 'default', update_at: '2026-12-24T04:00:00Z' },
            { id: 'conv-b', title: '会话 B', context_mode: 'general', model_key: 'default', update_at: '2026-12-24T03:00:00Z' },
          ],
          memory: '',
          daily_limit: 50,
          used: 2,
          knowledge_documents: 0,
        })
      }
      if (url.includes('id=conv-a')) return new Promise<Response>(r => { resolveA = r })
      if (url.includes('id=conv-b')) return new Promise<Response>(r => { resolveB = r })
      if (url.endsWith('/send')) { sendCalls++; return reply(null) }
      throw new Error('Unexpected fetch: ' + url)
    }))

    await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
    const buttons = Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar .ai-conversation-list > button'))

    await act(async () => { buttons[0]!.click() })
    await act(async () => {
      resolveA(reply({
        id: 'conv-a', title: '会话 A', context_mode: 'general', model_key: 'default', update_at: '2026-12-24T04:00:00Z',
        messages: [
          { id: 'ua', role: 'user', content: 'A 的问题', status: 'completed', create_at: '', sources: [] },
          { id: 'aa', role: 'assistant', content: 'A 的回答', status: 'completed', create_at: '', sources: [] },
        ],
      }))
      await Promise.resolve()
    })
    expect(container.textContent).toContain('A 的回答')
    expect(container.querySelector('.ai-message-content')?.getAttribute('data-ready')).toBe('true')

    // 切到未缓存会话 B：不白屏、不闪欢迎页，保持 A 淡化预览 + 顶部切换状态条，且禁止在切换中误发消息。
    await act(async () => { buttons[1]!.click() })
    expect(container.querySelector('.ai-empty')).toBeNull()
    expect(container.querySelector('.ai-workspace-navigation strong')?.textContent).toBe('会话 B')
    expect(container.querySelector('.ai-message-content')?.getAttribute('data-switching')).toBe('true')
    expect(container.querySelector('.ai-message-content')?.hasAttribute('data-ready')).toBe(false)
    expect(container.querySelector('.ai-switch-bar')?.textContent).toContain('正在切换对话')
    expect(container.textContent).toContain('A 的回答')

    await act(async () => setInput('切换中误点发送'))
    await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))
    expect(sendCalls).toBe(0)

    // B 加载失败：必须立即清除旧的 A 预览，不能让 A 的消息顶着 B 的标题继续显示。
    await act(async () => {
      resolveB(reply(null, 500, '读取会话 B 失败'))
      await Promise.resolve()
    })
    expect(container.textContent).not.toContain('A 的回答')
    expect(container.querySelector('.ai-message-content')?.hasAttribute('data-ready')).toBe(false)
    expect(container.querySelector('.ai-waiting')?.textContent).toContain('对话暂未加载，正在自动重试')
    expect(container.querySelector('[role="alert"]')?.textContent).toContain('服务暂时不可用')
  })

  it('A2 & A4: immediately shows Codex thread title, caches revisits, and keeps dimmed preview while fork snapshot prepares', async () => {
    let resolveImp1!: (value: Response) => void
    let resolveImp2!: (value: Response) => void
    let resolveFork!: (value: Response) => void
    let imp1Reads = 0

    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/overview')) {
        return reply({
          model: 'Sol', fork_snapshots: true, private_knowledge_enabled: true, daily_limit: 50, used: 0, knowledge_documents: 3, conversations: [],
          models: [{ id: 'default', name: 'Sol', model: 'sol-1' }],
        })
      }
      if (url.includes('/bridge')) return reply({ device_id: 'd1', device_name: 'PC', online: true, thread_ids: ['imp-1', 'imp-2'], jobs: [] })
      if (url.includes('/project-link/list')) return reply({ links: [] })
      if (url.includes('/imports')) {
        return reply([
          { id: 'imp-1', title: '健身规划原聊天', updated_at: '2026-12-24T04:00:00Z' },
          { id: 'imp-2', title: '架构复盘原聊天', updated_at: '2026-12-24T03:00:00Z' },
        ])
      }
      if (url.includes('/import?id=imp-1')) {
        imp1Reads += 1
        return new Promise<Response>(r => { resolveImp1 = r })
      }
      if (url.includes('/import?id=imp-2')) return new Promise<Response>(r => { resolveImp2 = r })
      if (url.endsWith('/fork')) return new Promise<Response>(r => { resolveFork = r })
      throw new Error('Unexpected fetch: ' + url)
    }))

    await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
    const codexButtons = Array.from(container.querySelectorAll<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]'))
    expect(codexButtons).toHaveLength(2)

    // 首次打开 imp-1：请求未返回前工具栏已立刻显示真实标题，不闪「本地 Codex 历史」。
    await act(async () => { codexButtons[0]!.click() })
    expect(container.querySelector('.ai-workspace-navigation strong')?.textContent).toBe('健身规划原聊天')
    await act(async () => {
      resolveImp1(reply({
        id: 'imp-1', title: '健身规划原聊天', total_messages: 2, next_before: 0,
        messages: [
          { id: 'u1', role: 'user', status: 'completed', content: '训练安排', create_at: '', sources: [] },
          { id: 'a1', role: 'assistant', status: 'completed', content: '每周三次力量训练', create_at: '', sources: [] },
        ],
      }))
      await Promise.resolve()
    })
    expect(container.textContent).toContain('每周三次力量训练')

    // 切到未缓存的 imp-2：保留 imp-1 淡化预览，标题立刻切到「架构复盘原聊天」。
    await act(async () => { codexButtons[1]!.click() })
    expect(container.querySelector('.ai-workspace-navigation strong')?.textContent).toBe('架构复盘原聊天')
    expect(container.querySelector('.ai-message-content')?.getAttribute('data-switching')).toBe('true')
    expect(container.textContent).toContain('每周三次力量训练')
    await act(async () => {
      resolveImp2(reply({
        id: 'imp-2', title: '架构复盘原聊天', total_messages: 2, next_before: 0,
        messages: [
          { id: 'u2', role: 'user', status: 'completed', content: '复盘 DDD', create_at: '', sources: [] },
          { id: 'a2', role: 'assistant', status: 'completed', content: '依赖方向单向向内', create_at: '', sources: [] },
        ],
      }))
      await Promise.resolve()
    })
    expect(container.textContent).toContain('依赖方向单向向内')

    // 切回已缓存 imp-1：零等待立刻展示缓存内容，且仅触发一次后台刷新（不并发重复拉取）。
    const readsBeforeRevisit = imp1Reads
    await act(async () => { codexButtons[0]!.click() })
    expect(imp1Reads).toBe(readsBeforeRevisit + 1)
    expect(container.textContent).toContain('每周三次力量训练')
    expect(container.querySelector('.ai-message-content')?.getAttribute('data-switching')).toBeNull()

    // 完成后测试 A4：在原聊天切到网页模型准备 fork 快照时，预览消息保留不白屏。
    await act(async () => {
      resolveImp1(reply({
        id: 'imp-1', title: '健身规划原聊天', total_messages: 2, next_before: 0,
        messages: [
          { id: 'u1', role: 'user', status: 'completed', content: '训练安排', create_at: '', sources: [] },
          { id: 'a1', role: 'assistant', status: 'completed', content: '每周三次力量训练', create_at: '', sources: [] },
        ],
      }))
      await Promise.resolve()
    })
    await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="选择模型"]')!.click())
    await act(async () => document.querySelector<HTMLButtonElement>('.ai-model-picker-options [data-model-key="default"]')!.click())
    expect(container.textContent).toContain('正在准备历史快照')
    expect(container.textContent).toContain('每周三次力量训练')
    expect(container.querySelector('.ai-message-content')?.getAttribute('data-switching')).toBe('true')
    // 清理未决 promise
    await act(async () => {
      resolveFork(reply({
        id: 'fork-x', source_id: 'imp-1', model_key: 'default', title: '健身规划原聊天', digest: 'a'.repeat(64), total_messages: 2,
        messages: [{ id: 'u1', role: 'user', status: 'completed', content: '训练安排', create_at: '', sources: [] }],
      }))
      await Promise.resolve()
    })
  })

  it('A3: reuses cached project-link detail immediately on revisit and purges cache when admin token changes', async () => {
    const link = {
      link_id: 'lnk_cache_01', project_id: 'yia-blog', workspace_id: 'ws_1', workspace_label: 'Blog Repo',
      engine: 'cc' as const, native_session_id: 's1', instance_id: 'i1', device_id: 'd1',
      online: true, enabled: true, switch_epoch: 1, last_accepted_sequence: 1, writer_state: 'idle' as const,
      allow_sol_fallback: true,
      capabilities: { protocol: 'stream_json' as const, supports_resume: true, supports_interrupt: true, supports_attachments: false, supports_remote_approval: true },
      last_ledger_seq: 0, created_at: '2026-12-24T00:00:00Z', updated_at: '2026-12-24T00:00:00Z', last_heartbeat_at: '2026-12-24T00:00:00Z',
    }
    const detailPayload = {
      link,
      handoffs: [],
      inputs: [{
        request_id: 'req_1', link_id: link.link_id, sequence: 1, switch_epoch: 1, source: 'mobile' as const,
        engine: 'cc' as const, native_session_id: 's1', status: 'completed' as const,
        content: '检查路由鉴权', answer: '已完成路由鉴权排查。', created_at: '2026-12-24T00:00:00Z', updated_at: '2026-12-24T00:00:01Z',
      }],
    }
    let detailCalls = 0
    let pendingSecondDetail: ((r: Response) => void) | null = null

    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/events?')) {
        const stream = new ReadableStream<Uint8Array>({ start() {} })
        return new Response(stream, { headers: { 'Content-Type': 'text/event-stream' } })
      }
      if (url.includes('/detail?')) {
        detailCalls += 1
        if (detailCalls === 1) return reply(detailPayload)
        return new Promise<Response>(r => { pendingSecondDetail = r })
      }
      return reply(null)
    }))

    // 首次渲染并写入缓存
    await act(async () => root.render(<AIProjectLinkChat linkId={link.link_id} adminToken="admin-token-1" initialLink={link} />))
    expect(container.textContent).toContain('已完成路由鉴权排查。')

    // 卸载后再以相同 token 重入：即使二次 detail 尚未返回，也立即可见且不闪「正在读取项目…」。
    await act(async () => root.render(<div />))
    await act(async () => root.render(<AIProjectLinkChat linkId={link.link_id} adminToken="admin-token-1" initialLink={link} />))
    expect(detailCalls).toBe(2)
    expect(container.textContent).toContain('已完成路由鉴权排查。')
    expect(container.querySelector('.ai-waiting')).toBeNull()

    // 切换为另一个管理员 token：必须 Fail-Closed 清空旧账号缓存，绝不跨账号透出旧消息。
    await act(async () => root.render(<div />))
    saveSession('admin', login('admin-token-2'))
    await act(async () => root.render(<AIProjectLinkChat linkId={link.link_id} adminToken="admin-token-2" initialLink={link} />))
    expect(container.textContent).not.toContain('已完成路由鉴权排查。')
    expect(container.querySelector('.ai-waiting')?.textContent).toContain('正在读取项目')
    void pendingSecondDetail
  })
})

describe('Answer following & show-on-scroll conversation outline', () => {
  it('follows growing answers, pauses for manual reading, resumes at the bottom, and keeps directory jumps explicit', async () => {
    vi.useFakeTimers()
    const resizeCallbacks = new Set<() => void>()
    vi.stubGlobal('ResizeObserver', class {
      private notify: () => void
      constructor(callback: () => void) { this.notify = callback; resizeCallbacks.add(this.notify) }
      observe() {}
      unobserve() {}
      disconnect() { resizeCallbacks.delete(this.notify) }
    })
    const encoder = new TextEncoder()
    let pushChunk: ((text: string) => void) | null = null
    let convID = ''

    vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
      if (url.includes('/overview')) {
        return reply({
          model: 'Sol', models: [{ id: 'default', name: 'Sol', model: 'sol-1' }],
          private_knowledge_enabled: false, web_search_enabled: true, conversations: [],
          memory: '', daily_limit: 50, used: 1, knowledge_documents: 0,
        })
      }
      if (url.endsWith('/admin/ai/send')) {
        const body = JSON.parse(options?.body as string) as { conversation_id: string; request_id: string; content: string }
        convID = body.conversation_id
        return reply({
          id: convID, context_mode: 'general', model_key: 'default', title: body.content, update_at: '2026-12-24T05:00:00Z',
          messages: [
            { id: 'u1', role: 'user', content: '第一轮问题', status: 'completed', create_at: '', sources: [] },
            { id: 'a1', role: 'assistant', content: '## 第一节\n\n第一轮回答', status: 'completed', create_at: '', sources: [] },
            { id: 'u2', role: 'user', content: '第二轮问题', status: 'completed', create_at: '', sources: [] },
            { id: 'a2', role: 'assistant', content: '## 第二节\n\n第二轮回答', status: 'completed', create_at: '', sources: [] },
            { id: 'u3', role: 'user', content: body.content, status: 'completed', create_at: '', sources: [] },
            { id: 'a3', role: 'assistant', content: '', status: 'pending', create_at: '', sources: [] },
          ],
        })
      }
      if (url.includes('/admin/ai/events?')) {
        const stream = new ReadableStream<Uint8Array>({ start(controller) { pushChunk = text => controller.enqueue(encoder.encode(text)) } })
        return new Response(stream, { headers: { 'Content-Type': 'text/event-stream' } })
      }
      if (url.includes('/conversation?')) {
        return reply({
          id: convID, context_mode: 'general', model_key: 'default', title: '长回答测试', update_at: '2026-12-24T05:00:01Z',
          messages: [
            { id: 'u1', role: 'user', content: '第一轮问题', status: 'completed', create_at: '', sources: [] },
            { id: 'a1', role: 'assistant', content: '## 第一节\n\n第一轮回答', status: 'completed', create_at: '', sources: [] },
            { id: 'u2', role: 'user', content: '第二轮问题', status: 'completed', create_at: '', sources: [] },
            { id: 'a2', role: 'assistant', content: '## 第二节\n\n第二轮回答', status: 'completed', create_at: '', sources: [] },
            { id: 'u3', role: 'user', content: '长回答测试', status: 'completed', create_at: '', sources: [] },
            { id: 'a3', role: 'assistant', content: '', status: 'pending', create_at: '', sources: [] },
          ],
        })
      }
      throw new Error('Unexpected fetch: ' + url)
    }))

    await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
    const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
    let scrollTopValue = 0
    let scrollHeightValue = 2200
    const setTop = (top: number) => { scrollTopValue = Math.max(0, Math.min(scrollHeightValue - 500, top)) }
    const scrollToSpy = vi.fn(({ top }: { top?: number }) => { if (typeof top === 'number') setTop(top) })
    Object.defineProperties(pane, {
      clientHeight: { configurable: true, value: 500 },
      scrollHeight: { configurable: true, get: () => scrollHeightValue },
      scrollTop: { configurable: true, get: () => scrollTopValue, set: setTop },
      scrollTo: { configurable: true, value: scrollToSpy },
    })

    // 新提问回执与持续生成的回答均跟随到真实可滚动的底部。
    await act(async () => setInput('长回答测试'))
    await act(async () => container.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })))

    // 为各消息节点赋予真实几何位置：前两轮在 0..550，第三轮提问 u3 在 600，回答持续向下生长
    const users = Array.from(pane.querySelectorAll<HTMLElement>('.ai-message-user'))
    expect(users).toHaveLength(3)
    vi.spyOn(pane, 'getBoundingClientRect').mockReturnValue({ top: 0, bottom: 500, left: 0, right: 800, width: 800, height: 500, x: 0, y: 0, toJSON() {} })
    vi.spyOn(users[0]!, 'getBoundingClientRect').mockImplementation(() => ({ top: 20 - scrollTopValue, bottom: 80 - scrollTopValue, left: 0, right: 700, width: 700, height: 60, x: 0, y: 20 - scrollTopValue, toJSON() {} }))
    vi.spyOn(users[1]!, 'getBoundingClientRect').mockImplementation(() => ({ top: 300 - scrollTopValue, bottom: 360 - scrollTopValue, left: 0, right: 700, width: 700, height: 60, x: 0, y: 300 - scrollTopValue, toJSON() {} }))
    vi.spyOn(users[2]!, 'getBoundingClientRect').mockImplementation(() => ({ top: 600 - scrollTopValue, bottom: 660 - scrollTopValue, left: 0, right: 700, width: 700, height: 60, x: 0, y: 600 - scrollTopValue, toJSON() {} }))

    expect(scrollTopValue).toBe(1700)
    scrollHeightValue = 3400
    await act(async () => {
      pushChunk!(`event: snapshot\ndata: ${JSON.stringify({ active: true, conversation_id: convID, request_id: 'r1', model_key: 'default', content: '## 原因分析\n\n很长很长的回答正文…' })}\n\n`)
      await Promise.resolve()
    })
    expect(scrollTopValue).toBe(2900)
    // 回答增长与程序定位不显示回底按钮。
    expect(container.querySelector('.ai-jump-latest')).toBeNull()
    await act(async () => { pane.dispatchEvent(new WheelEvent('wheel', { bubbles: true })); scrollTopValue = 2830; pane.dispatchEvent(new Event('scroll')) })
    expect(container.querySelector('.ai-jump-latest')).toBeNull()

    // 新会话在首个绘制帧定位完成前不暴露旧进度；定位后保留薄刻度与悬停目录。
    expect(container.querySelector('.ai-outline-shell')).toBeNull()
    await act(async () => { vi.advanceTimersByTime(32) })
    const outlineShell = container.querySelector<HTMLElement>('.ai-outline-shell')!
    expect(outlineShell.dataset.visible).toBe('true')
    expect(container.querySelector('.ai-outline-mobile-trigger')).toBeNull()

    // 手动离开底部后，下一段流式内容与异步高度变化不拉走阅读位置。
    scrollHeightValue = 3600
    await act(async () => {
      pushChunk!(`event: delta\ndata: ${JSON.stringify({ conversation_id: convID, request_id: 'r1', content: '\n\n继续生成的正文' })}\n\n`)
      await Promise.resolve()
      resizeCallbacks.forEach(callback => callback())
      vi.advanceTimersByTime(32)
    })
    expect(scrollTopValue).toBe(2830)
    await act(async () => { pane.dispatchEvent(new WheelEvent('wheel', { bubbles: true })); scrollTopValue = 3100; pane.dispatchEvent(new Event('scroll')) })
    scrollHeightValue = 3800
    await act(async () => { resizeCallbacks.forEach(callback => callback()); vi.advanceTimersByTime(32) })
    expect(scrollTopValue).toBe(3300)
    expect(container.querySelector('.ai-jump-latest')).toBeNull()

    scrollTopValue = 900
    await act(async () => {
      pane.dispatchEvent(new WheelEvent('wheel', { bubbles: true }))
      pane.dispatchEvent(new Event('scroll'))
      vi.advanceTimersByTime(32)
      outlineShell.dispatchEvent(new MouseEvent('mouseover', { bubbles: true }))
      vi.advanceTimersByTime(100)
    })
    expect(container.querySelector('.ai-outline-panel')).not.toBeNull()
    expect(container.querySelector('.ai-jump-latest')).not.toBeNull()
    expect(container.querySelector('.ai-outline-rail-open')).toBeNull()
    const firstTick = container.querySelector<HTMLButtonElement>('.ai-outline-tick')!
    expect(firstTick.getAttribute('aria-label')).toContain('第一轮问题')
    await act(async () => firstTick.dispatchEvent(new MouseEvent('mouseover', { bubbles: true })))
    expect(container.querySelector('.ai-outline-panel')?.textContent).toContain('第一轮问题')
    await act(async () => { firstTick.click() })
    await act(async () => { vi.advanceTimersByTime(220) })
    expect(scrollTopValue).toBe(8)
    expect(container.querySelector('.ai-outline-panel')).toBeNull()

  })

  it('supports copy & safe web retry without rendering any jump-up button or silent Codex retry', async () => {
    vi.useFakeTimers()
    const writeText = vi.fn(async () => {})
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    const sendBodies: Record<string, unknown>[] = []

    vi.stubGlobal('fetch', vi.fn(async (url: string, options?: RequestInit) => {
      if (url.includes('/overview')) {
        return reply({
          model: 'Sol', models: [{ id: 'default', name: 'Sol', model: 'sol-1' }],
          private_knowledge_enabled: true, web_search_enabled: true,
          conversations: [{ id: 'conv-act', title: '复制与重试', context_mode: 'general', model_key: 'default', update_at: '2026-12-25T00:00:00Z' }],
          memory: '', daily_limit: 50, used: 1, knowledge_documents: 0,
        })
      }
      if (url.includes('/imports')) return reply([{ id: 'codex-no-retry', title: '原聊天不静默重放', updated_at: '2026-12-25T00:00:00Z' }])
      if (url.includes('/bridge')) return reply({ device_id: 'd1', device_name: 'PC', online: true, thread_ids: ['codex-no-retry'], jobs: [] })
      if (url.includes('/project-link/list')) return reply({ links: [] })
      if (url.includes('/import?')) {
        return reply({
          id: 'codex-no-retry', title: '原聊天不静默重放', total_messages: 2, next_before: 0,
          messages: [
            { id: 'cu1', role: 'user', status: 'completed', content: '改代码', create_at: '', sources: [] },
            { id: 'ca1', role: 'assistant', status: 'completed', content: '已修改完成', create_at: '', sources: [] },
          ],
        })
      }
      if (url.includes('/conversation?id=conv-act')) {
        return reply({
          id: 'conv-act', title: '复制与重试', context_mode: 'general', model_key: 'default', update_at: '2026-12-25T00:00:00Z',
          messages: [
            { id: 'u1', role: 'user', status: 'completed', content: '第一轮问题', create_at: '', sources: [] },
            { id: 'a1', role: 'assistant', status: 'completed', content: '**原始 Markdown 回答**', create_at: '', sources: [] },
            { id: 'u2', role: 'user', status: 'completed', content: '第二轮问题', create_at: '', sources: [] },
            sendBodies.length > 0
              ? { id: 'a2-retry', role: 'assistant', status: 'completed', content: '重试后的新回答', create_at: '', sources: [] }
              : { id: 'a2', role: 'assistant', status: 'failed', content: '回答等待超时，请稍后重新发送。本次尝试已计入额度。', create_at: '', sources: [] },
          ],
        })
      }
      if (url.endsWith('/admin/ai/send')) {
        const body = JSON.parse(options?.body as string) as Record<string, unknown>
        sendBodies.push(body)
        return reply({
          id: 'conv-act', title: '复制与重试', context_mode: 'general', model_key: 'default', update_at: '2026-12-25T00:01:00Z',
          messages: [
            { id: 'u1', role: 'user', status: 'completed', content: '第一轮问题', create_at: '', sources: [] },
            { id: 'a1', role: 'assistant', status: 'completed', content: '**原始 Markdown 回答**', create_at: '', sources: [] },
            { id: 'u2', role: 'user', status: 'completed', content: '第二轮问题', create_at: '', sources: [] },
            { id: 'a2-retry', role: 'assistant', status: 'completed', content: '重试后的新回答', create_at: '', sources: [] },
          ],
        })
      }
      throw new Error('Unexpected fetch: ' + url)
    }))

    await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
    const webBtn = container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="web"]')!
    await act(async () => { webBtn.click(); await Promise.resolve() })

    // 1. 快速滑过轮次交界：先在深处显示 ↑，瞬移到 u2 顶部后 100ms 内不应立刻闪隐，等 180ms 稳定后才收敛隐藏。
    const pane = container.querySelector<HTMLDivElement>('.ai-messages')!
    let scrollTopValue = 500
    Object.defineProperties(pane, {
      clientHeight: { configurable: true, value: 400 },
      scrollHeight: { configurable: true, value: 2400 },
      scrollTop: { configurable: true, get: () => scrollTopValue, set: (v: number) => { scrollTopValue = v } },
    })
    const users = Array.from(pane.querySelectorAll<HTMLElement>('.ai-message-user'))
    vi.spyOn(pane, 'getBoundingClientRect').mockReturnValue({ top: 0, bottom: 400, left: 0, right: 800, width: 800, height: 400, x: 0, y: 0, toJSON() {} })
    vi.spyOn(users[0]!, 'getBoundingClientRect').mockImplementation(() => ({ top: 20 - scrollTopValue, bottom: 80 - scrollTopValue, left: 0, right: 700, width: 700, height: 60, x: 0, y: 20 - scrollTopValue, toJSON() {} }))
    vi.spyOn(users[1]!, 'getBoundingClientRect').mockImplementation(() => ({ top: 900 - scrollTopValue, bottom: 960 - scrollTopValue, left: 0, right: 700, width: 700, height: 60, x: 0, y: 900 - scrollTopValue, toJSON() {} }))

    // 1. 快速连续滑过多个轮次期间不渲染任何多余 ↑ 按钮
    await act(async () => { pane.dispatchEvent(new Event('scroll')); vi.advanceTimersByTime(250) })
    expect(container.querySelector('.ai-jump-turn-start')).toBeNull()

    // 2. 复制原始 Markdown 回答并切换已复制状态，1.8s 后恢复
    const copyBtn = container.querySelector<HTMLButtonElement>('button[aria-label="复制回答"]')!
    expect(copyBtn).not.toBeNull()
    await act(async () => { copyBtn.click(); await Promise.resolve() })
    expect(writeText).toHaveBeenCalledWith('**原始 Markdown 回答**')
    expect(copyBtn.dataset.copied).toBe('true')
    await act(async () => { vi.advanceTimersByTime(1900) })
    expect(copyBtn.dataset.copied).toBeUndefined()

    // 3. 失败回答与成功回答均支持重试：点击第二条（失败回答）的重试按钮，重发「第二轮问题」并生成新 request_id
    const retryButtons = container.querySelectorAll<HTMLButtonElement>('button[aria-label="重试回答"]')
    expect(retryButtons).toHaveLength(2)
    await act(async () => { retryButtons[1]!.click(); await Promise.resolve() })
    expect(sendBodies).toHaveLength(1)
    expect(sendBodies[0]).toMatchObject({ conversation_id: 'conv-act', content: '第二轮问题' })
    expect(container.textContent).toContain('重试后的新回答')

    // 4. 安全边界：Codex 原聊天仅提供复制，不渲染会静默操作本机文件的重试按钮
    const codexBtn = container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="codex"]')!
    await act(async () => { codexBtn.click(); await Promise.resolve() })
    expect(container.querySelector('button[aria-label="复制回答"]')).not.toBeNull()
    expect(container.querySelector('button[aria-label="重试回答"]')).toBeNull()
  })

  it('renders mobile outline as a body-portaled bottom sheet escaping message-area clipping and hides trigger while open', async () => {
    vi.stubGlobal('matchMedia', vi.fn((query: string) => ({
      matches: query === '(max-width: 760px)',
      media: query,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
    })))
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/overview')) {
        return reply({
          model: 'Sol', models: [{ id: 'default', name: 'Sol', model: 'sol-1' }],
          private_knowledge_enabled: false, web_search_enabled: true,
          conversations: [{ id: 'conv-m', title: '手机目录测试', context_mode: 'general', model_key: 'default', update_at: '2026-12-25T00:00:00Z' }],
          memory: '', daily_limit: 50, used: 1, knowledge_documents: 0,
        })
      }
      if (url.includes('/conversation?id=conv-m')) {
        return reply({
          id: 'conv-m', title: '手机目录测试', context_mode: 'general', model_key: 'default', update_at: '2026-12-25T00:00:00Z',
          messages: [
            { id: 'u1', role: 'user', status: 'completed', content: '第一个问题', create_at: '', sources: [] },
            { id: 'a1', role: 'assistant', status: 'completed', content: '## 小节一\n\n内容', create_at: '', sources: [] },
            { id: 'u2', role: 'user', status: 'completed', content: '第二个问题', create_at: '', sources: [] },
            { id: 'a2', role: 'assistant', status: 'completed', content: '## 小节二\n\n内容', create_at: '', sources: [] },
            { id: 'u3', role: 'user', status: 'completed', content: '第三个问题', create_at: '', sources: [] },
            { id: 'a3', role: 'assistant', status: 'completed', content: '## 小节三\n\n内容', create_at: '', sources: [] },
          ],
        })
      }
      throw new Error('Unexpected fetch: ' + url)
    }))

    await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
    await act(async () => { container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="web"]')!.click(); await Promise.resolve() })

    // 等待首个绘制帧完成会话定位，移动端目录随后可用。
    await act(async () => { await new Promise<void>(resolve => requestAnimationFrame(() => resolve())) })
    // 点击移动端右上角目录按钮 -> 抽屉挂到 document.body（不在 container/.ai-message-area 内），且原按钮柔和淡隐不遮挡关闭键
    const trigger = container.querySelector<HTMLButtonElement>('.ai-outline-mobile-trigger')!
    expect(trigger).not.toBeNull()
    await act(async () => { trigger.click() })
    const portal = document.body.querySelector('.ai-outline-mobile-portal')
    expect(portal).not.toBeNull()
    expect(container.querySelector('.ai-outline-mobile-portal')).toBeNull()
    expect(trigger.getAttribute('aria-expanded')).toBe('true')
    expect(portal!.querySelectorAll('.ai-outline-item')).toHaveLength(3)

    // 点击遮罩触发平滑关闭动画：抽屉 160ms 后卸载，同时目录按钮保持可见并随后统一淡出（不会和弹窗一起闪没）
    await act(async () => { portal!.querySelector<HTMLElement>('.ai-outline-backdrop')!.click() })
    expect(document.body.querySelector('.ai-outline-mobile-portal')?.getAttribute('data-state')).toBe('closing')
    expect(trigger.getAttribute('data-visible')).toBe('true')
    await act(async () => { await new Promise(resolve => setTimeout(resolve, 200)) })
    expect(document.body.querySelector('.ai-outline-mobile-portal')).toBeNull()
    expect(trigger.getAttribute('data-visible')).toBe('true')
  })

  it('hides outline for short chats (< 3 turns or fits within viewport) and renders glowing dot style toggle', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.includes('/overview')) {
        return reply({
          model: 'Sol', models: [{ id: 'default', name: 'Sol', model: 'sol-1' }],
          private_knowledge_enabled: false, web_search_enabled: true,
          conversations: [{ id: 'conv-short', title: '两轮短聊', context_mode: 'general', model_key: 'default', update_at: '2026-12-25T00:00:00Z' }],
          memory: '', daily_limit: 50, used: 1, knowledge_documents: 0,
        })
      }
      if (url.includes('/conversation?id=conv-short')) {
        return reply({
          id: 'conv-short', title: '两轮短聊', context_mode: 'general', model_key: 'default', update_at: '2026-12-25T00:00:00Z',
          messages: [
            { id: 's1', role: 'user', status: 'completed', content: '你好', create_at: '', sources: [] },
            { id: 's2', role: 'assistant', status: 'completed', content: '你好，请问有什么可以帮您？', create_at: '', sources: [] },
            { id: 's3', role: 'user', status: 'completed', content: '没了', create_at: '', sources: [] },
            { id: 's4', role: 'assistant', status: 'completed', content: '好的。', create_at: '', sources: [] },
          ],
        })
      }
      throw new Error('Unexpected fetch: ' + url)
    }))

    await act(async () => root.render(<MemoryRouter><AIView /></MemoryRouter>))
    await act(async () => { container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="web"]')!.click(); await Promise.resolve() })

    // 仅 2 轮且不足 3 个标题 -> 不展示目录导轨与入口
    expect(container.querySelector('.ai-outline-shell')).toBeNull()
    expect(container.querySelector('.ai-outline-mobile-trigger')).toBeNull()

    expect(container.querySelector('.ai-style-toggle')).not.toBeNull()
    expect(container.querySelector<HTMLElement>('.ai-chat')?.dataset.answerStyle).toBe('vivid')
  })
})

it('restores the same account draft and chat without restoring the removed collapsed sidebar', async () => {
  const cache = createRef<AIWorkspaceDraft | null>()
  const chat = { id: 'return-chat', title: '返回前的聊天', context_mode: 'general', model_key: 'sol', update_at: '2026-12-27T00:00:00Z', messages: [{ id: 'original-reply', role: 'assistant', content: '完整历史原文', status: 'completed', create_at: '2026-12-27T00:00:00Z', sources: [] }] }
  vi.stubGlobal('fetch', vi.fn(async (url: string) => {
    if (url.includes('/overview')) return reply({ model: 'gpt-6.1-sol', models: [{ id: 'sol', name: 'Sol', model: 'gpt-6.1-sol' }], private_knowledge_enabled: false, conversations: [chat], memory: '', daily_limit: 50, used: 0, knowledge_documents: 0 })
    if (url.includes('/conversation')) return reply(chat)
    throw new Error('Unexpected fetch: ' + url)
  }))
  const view = <MemoryRouter><AIWorkspaceLayoutContext.Provider value={{ focusMode: true, setFocusMode: vi.fn(), draftRef: cache }}><AIView /></AIWorkspaceLayoutContext.Provider></MemoryRouter>
  await act(async () => root.render(view))
  await act(async () => container.querySelector<HTMLButtonElement>('.ai-sidebar button[data-history-source="web"]')!.click())
  await act(async () => setInput('跨栏目仍保留的完整草稿'))
  await act(async () => root.unmount())
  expect(cache.current?.input).toBe('跨栏目仍保留的完整草稿')
  expect(cache.current?.selected).toBe('return-chat')
  cache.current = { ...cache.current!, historyCollapsed: true }
  root = createRoot(container)
  await act(async () => root.render(view))
  expect(container.querySelector<HTMLTextAreaElement>('#ai-question')?.value).toBe('跨栏目仍保留的完整草稿')
  expect(container.querySelector('.ai-page')?.getAttribute('data-history-collapsed')).toBeNull()
  expect(container.querySelector('.ai-history-toggle')).toBeNull()
  expect(container.querySelector('.ai-sidebar')).not.toBeNull()
  expect(container.querySelector('.ai-workspace-navigation strong')?.textContent).toBe('返回前的聊天')
  expect(container.querySelector('.ai-answer')?.textContent?.trim()).toBe('完整历史原文')
})
