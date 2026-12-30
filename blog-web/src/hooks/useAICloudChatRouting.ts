import { useEffect, useRef, useState, type Dispatch, type RefObject, type SetStateAction } from 'react'
import { aiApi, type AICloudChatOpen, type AICloudChatView, type AIConversation, type AIModelKey, type AIOverview } from '../api/ai'
import { ApiError, errorMessage } from '../api/http'
import { useI18n } from '../i18n'

interface Options {
  alive: RefObject<boolean>
  conversationCache: RefObject<Map<string, AIConversation>>
  cacheConversation: (value: AIConversation) => void
  setOverview: Dispatch<SetStateAction<AIOverview | null>>
  setModelKey: Dispatch<SetStateAction<AIModelKey>>
  modelChoice: RefObject<{ revision: number; pending: AIModelKey | null }>
  onError: (message: string) => void
}

/** 统一管理云端打开与模型选择，取消旧目标、校验回执并保留较新的跨端原文。 */
export default function useAICloudChatRouting(options: Options) {
  const { t } = useI18n()
  const latest = useRef(options)
  latest.current = options
  const [modelBusy, setModelBusy] = useState(false)
  const modelRequest = useRef<AbortController | null>(null)
  const revision = useRef(0)

  function cancelModelRequest() {
    modelRequest.current?.abort()
    modelRequest.current = null
    revision.current++
    setModelBusy(false)
  }
  useEffect(() => () => { modelRequest.current?.abort(); revision.current++ }, [])

  async function run<T>(operation: (signal: AbortSignal) => Promise<T>, apply: (value: T) => void, onFailure?: () => void) {
    if (modelRequest.current) return
    const controller = new AbortController()
    modelRequest.current = controller
    const currentRevision = ++revision.current
    setModelBusy(true)
    latest.current.onError('')
    try {
      const value = await operation(controller.signal)
      if (!latest.current.alive.current || controller.signal.aborted || currentRevision !== revision.current) return
      apply(value)
    } catch (cause) {
      if (latest.current.alive.current && !controller.signal.aborted && currentRevision === revision.current) {
        onFailure?.()
        latest.current.onError(errorMessage(cause))
      }
    } finally {
      if (latest.current.alive.current && currentRevision === revision.current) {
        modelRequest.current = null
        setModelBusy(false)
      }
    }
  }

  async function openCloudChat(command: AICloudChatOpen, apply: (value: AICloudChatView) => void) {
    await run(async signal => {
      const result = await aiApi.openCloudChat(command, signal)
      const target = result.conversation
      if (!target?.id || target.study_id !== command.study_id || target.context_mode !== (command.context_mode || 'project') || !target.origin_link_id || !target.model_key || !Array.isArray(result.models)) {
        throw new ApiError(0, t('服务响应格式不正确，请稍后重试。'))
      }
      return result
    }, value => {
      const current = latest.current
      const target = value.conversation
      current.cacheConversation(target)
      current.setOverview(overview => overview ? { ...overview, models: value.models, conversations: [target, ...overview.conversations.filter(item => item.id !== target.id)] } : overview)
      current.modelChoice.current = { revision: current.modelChoice.current.revision + 1, pending: null }
      current.setModelKey(target.model_key || 'sol')
      apply(value)
      const focusRevision = revision.current
      requestAnimationFrame(() => {
        if (!latest.current.alive.current || focusRevision !== revision.current) return
        const question = document.getElementById('ai-question')
        // 延迟聚焦只服务于默认输入，不抢走已转移到模型菜单等控件的焦点。
        if (document.activeElement === document.body || document.activeElement === question) {
          question?.focus({ preventScroll: true })
        }
      })
    })
  }

  async function selectChatModel(id: string, key: AIModelKey, originLinkID?: string, draftOnly = false) {
    if (modelRequest.current) return
    const current = latest.current
    current.modelChoice.current = { revision: current.modelChoice.current.revision + 1, pending: key }
    if (draftOnly) {
      current.setModelKey(key)
      current.onError('')
      return
    }
    await run(async signal => {
      const value = await aiApi.selectChatModel(id, key, signal, originLinkID)
      if (value?.id !== id || value.model_key !== key) throw new ApiError(0, t('服务响应格式不正确，请稍后重试。'))
      return value
    }, value => {
      const current = latest.current
      const cached = current.conversationCache.current.get(id)
      const newer = cached && (Date.parse(cached.update_at) || 0) > (Date.parse(value.update_at) || 0)
      const next = newer ? cached : cached ? { ...cached, model_key: value.model_key, update_at: value.update_at } : value
      current.cacheConversation(next)
      current.setOverview(overview => overview ? {
        ...overview,
        conversations: overview.conversations.map(item => item.id === id && (Date.parse(item.update_at) || 0) <= (Date.parse(next.update_at) || 0)
          ? { ...item, model_key: next.model_key, update_at: next.update_at } : item),
      } : overview)
      current.setModelKey(next.model_key || key)
      current.modelChoice.current = { revision: current.modelChoice.current.revision + 1, pending: null }
    }, () => {
      const current = latest.current
      current.modelChoice.current = { revision: current.modelChoice.current.revision + 1, pending: null }
    })
  }

  return { modelBusy, modelRequest, cancelModelRequest, openCloudChat, selectChatModel }
}
