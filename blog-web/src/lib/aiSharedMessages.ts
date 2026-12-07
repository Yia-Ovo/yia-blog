import type { AIMessage, AISharedView } from '../api/ai'

type SharedMessage = AISharedView['messages'][number]

const conflictMessage = '共享消息编号发生冲突，请重新加载后重试。'
function chronological(a: Pick<AIMessage, 'id' | 'role' | 'create_at'>, b: Pick<AIMessage, 'id' | 'role' | 'create_at'>) {
  const left = Date.parse(a.create_at), right = Date.parse(b.create_at)
  const time = (Number.isFinite(left) ? left : Infinity) - (Number.isFinite(right) ? right : Infinity)
  return time || (a.role === b.role ? 0 : a.role === 'user' ? -1 : 1) || a.id.localeCompare(b.id)
}
function sameMessage(a: SharedMessage, b: SharedMessage) {
  const sameTime = a.create_at === b.create_at || (Number.isFinite(Date.parse(a.create_at)) && Date.parse(a.create_at) === Date.parse(b.create_at))
  return a.source === b.source && a.role === b.role && a.content === b.content && sameTime
}

// 共享记录只追加：旧版本不回写，同编号冲突拒绝整批，保留已经展开的页面。
export function mergeSharedPages(current: AISharedView | null, incoming: AISharedView, older = false): AISharedView {
  if (current && incoming.revision < current.revision) return current
  const messages = new Map((current?.messages || []).map(message => [message.id, message]))
  let added = 0
  for (const message of incoming.messages) {
    const previous = messages.get(message.id)
    if (previous && !sameMessage(previous, message)) throw new Error(conflictMessage)
    if (!previous) { messages.set(message.id, message); added++ }
  }
  let nextBefore = current ? older ? Math.min(current.next_before, incoming.next_before) : current.next_before : incoming.next_before
  const growth = current ? incoming.total - current.total : 0
  if (current && incoming.revision > current.revision && growth > 0 && (older || added < growth)) {
    // 跨版本的 offset 可能移动；宁可重复读取，也不能跳过迟到的旧消息或最新页之间的空档。
    const pageBoundary = incoming.next_before + (older ? incoming.messages.length : 0)
    nextBefore = Math.max(current.next_before + growth, pageBoundary)
  }
  const total = Math.max(current?.total || 0, incoming.total, messages.size)
  return { ...incoming, total, next_before: Math.min(total, nextBefore), messages: [...messages.values()].sort(chronological) }
}

// web- 前缀与服务端 reconcileShared 一致，已同步消息保留服务端正文和完成状态。
export function sharedMessages(record: AISharedView | null, localMessages: AIMessage[] = []): AIMessage[] {
  const messages = new Map<string, AIMessage>()
  const shared = new Map((record?.messages || []).map(message => [message.id, message]))
  for (const message of shared.values()) {
    messages.set(message.id, { id: message.id, role: message.role, content: message.content, create_at: message.create_at, shared_source: message.source, status: 'completed', sources: [] })
  }
  for (const message of localMessages) {
    const id = `web-${message.id}`
    const synced = shared.get(id)
    if (synced) {
      if (synced.source === 'web' && synced.role === message.role) {
        const authoritative = messages.get(id)!
        messages.set(id, { ...message, ...authoritative, sources: message.sources })
      }
    } else messages.set(id, { ...message, id, shared_source: 'web' })
  }
  return [...messages.values()].sort(chronological)
}
