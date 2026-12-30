export type NoticeKind = 'success' | 'error' | 'logout'
export type Notice = { id: number; text: string; kind: NoticeKind; phase: 'visible' | 'leaving' } | null
let notice: Notice = null
const listeners = new Set<() => void>()
let timer: ReturnType<typeof setTimeout> | undefined
let exitTimer: ReturnType<typeof setTimeout> | undefined
let sequence = 0
let remaining = 0
let expiresAt = 0
const paused = new Set<'hover' | 'focus' | 'hidden'>()
export const noticeExitDuration = 180
export const noticeDuration = { success: 3000, error: 4000, logout: 3000 } as const

export const getNotice = () => notice
export function subscribeNotice(listener: () => void) {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

export function dismissNotice() {
  clearTimeout(timer)
  clearTimeout(exitTimer)
  paused.clear()
  notice = null
  listeners.forEach((listener) => listener())
}

/** 定时器只作用于创建时的提示，旧回调不能关闭后来替换的消息。 */
export function requestNoticeDismiss(id: number) {
  if (notice?.id !== id || notice.phase === 'leaving') return
  clearTimeout(timer)
  paused.clear()
  notice = { ...notice, phase: 'leaving' }
  listeners.forEach((listener) => listener())
  exitTimer = setTimeout(() => { if (notice?.id === id) dismissNotice() }, noticeExitDuration)
}

function schedule(id: number) {
  expiresAt = Date.now() + remaining
  timer = setTimeout(() => requestNoticeDismiss(id), remaining)
}

export function pauseNotice(id: number, reason: 'hover' | 'focus' | 'hidden') {
  if (notice?.id !== id || notice.phase !== 'visible' || paused.has(reason)) return
  if (!paused.size) {
    remaining = Math.max(0, expiresAt - Date.now())
    clearTimeout(timer)
  }
  paused.add(reason)
}

export function resumeNotice(id: number, reason: 'hover' | 'focus' | 'hidden') {
  if (notice?.id !== id || notice.phase !== 'visible' || !paused.delete(reason) || paused.size) return
  schedule(id)
}

export function notify(text: string, kind: NoticeKind = 'success') {
  clearTimeout(timer)
  clearTimeout(exitTimer)
  paused.clear()
  notice = { id: ++sequence, text, kind, phase: 'visible' }
  remaining = noticeDuration[kind]
  schedule(notice.id)
  listeners.forEach((listener) => listener())
}
