import { useEffect, useRef, useState } from 'react'
import { aiApi, type AIAttachment, type AIConversation, type AIMessage } from '../api/ai'
import { errorMessage } from '../api/http'
import { useI18n } from '../i18n'

interface Draft { input: string; attachments: AIAttachment[] }
interface Options {
  selected: string
  disabled: boolean
  alive: React.RefObject<boolean>
  draft: Draft
  onDraft: (draft: Draft) => void
  onUpdated: (value: AIConversation) => void
  onRemoved: (id: string) => void
  onLeave: () => void
  onError: (message: string) => void
  refresh: () => Promise<void>
}

/** 删除与消息动作按目标身份核对迟到响应；重新编辑只生成新提问。 */
export default function useAIConversationActions(options: Options) {
  const { t } = useI18n()
  const latest = useRef(options)
  latest.current = options
  const inFlight = useRef(false)
  const abort = useRef<AbortController | null>(null)
  const savedDraft = useRef<Draft | null>(null)
  const [actionBusy, setActionBusy] = useState(false)
  const [editingId, setEditingId] = useState('')
  const [actionTarget, setActionTarget] = useState('')
  useEffect(() => {
    savedDraft.current = null
    setEditingId('')
  }, [options.selected])
  useEffect(() => () => { abort.current?.abort() }, [])

  async function remove() {
    const current = latest.current
    if (!current.selected || current.disabled || inFlight.current || !window.confirm(t('删除此对话？'))) return
    const id = current.selected
    inFlight.current = true
    setActionBusy(true)
    setActionTarget(id)
    const controller = new AbortController()
    abort.current = controller
    try {
      await aiApi.remove(id, controller.signal)
      if (!latest.current.alive.current || controller.signal.aborted) return
      latest.current.onRemoved(id)
      if (latest.current.selected === id) latest.current.onLeave()
      await latest.current.refresh()
    } catch (cause) {
      if (latest.current.alive.current && !controller.signal.aborted && latest.current.selected === id) latest.current.onError(errorMessage(cause))
    } finally {
      if (abort.current === controller) abort.current = null
      inFlight.current = false
      if (latest.current.alive.current) { setActionBusy(false); setActionTarget('') }
    }
  }

  async function messageAction(messageId: string, action: 'stop' | 'withdraw') {
    const current = latest.current
    if (!current.selected || inFlight.current) return
    const id = current.selected
    inFlight.current = true
    setActionBusy(true)
    setActionTarget(id)
    const controller = new AbortController()
    abort.current = controller
    try {
      const value = await aiApi.messageAction(id, messageId, action, controller.signal)
      if (!latest.current.alive.current || controller.signal.aborted || latest.current.selected !== id) return
      latest.current.onUpdated(value)
      await latest.current.refresh()
    } catch (cause) {
      if (latest.current.alive.current && !controller.signal.aborted && latest.current.selected === id) latest.current.onError(errorMessage(cause))
    } finally {
      if (abort.current === controller) abort.current = null
      inFlight.current = false
      if (latest.current.alive.current) { setActionBusy(false); setActionTarget('') }
    }
  }

  function beginEdit(message: AIMessage) {
    if (latest.current.disabled || inFlight.current) return
    if (!savedDraft.current) savedDraft.current = { ...latest.current.draft, attachments: [...latest.current.draft.attachments] }
    setEditingId(message.id)
    latest.current.onDraft({ input: message.content, attachments: [...(message.attachments || [])] })
  }
  function cancelEdit() {
    if (savedDraft.current) latest.current.onDraft(savedDraft.current)
    savedDraft.current = null
    setEditingId('')
  }
  function finishEdit() { savedDraft.current = null; setEditingId('') }
  return { remove, messageAction, beginEdit, cancelEdit, finishEdit, editingId, actionBusy, actionTarget }
}
