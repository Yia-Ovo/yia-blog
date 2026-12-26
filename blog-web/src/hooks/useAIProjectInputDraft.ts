import { useEffect, useRef, useState } from 'react'
import type { createProjectInput } from '../api/aiProjectLink'

type ProjectDraft = { content: string; pending: ReturnType<typeof createProjectInput> | null }
const drafts = new Map<string, ProjectDraft>()
let tokenScope = ''

export function clearProjectInputDrafts() { drafts.clear(); tokenScope = '' }

// 切到云端仅改变查看路线；电脑端待确认请求与草稿按账号、Link 保留。
export default function useAIProjectInputDraft(adminToken: string, linkId: string) {
  if (!adminToken || tokenScope !== adminToken) { drafts.clear(); tokenScope = adminToken }
  const scope = `${adminToken}:${linkId}`
  const saved = adminToken ? drafts.get(linkId) : undefined
  const [draft, setDraft] = useState({ scope, content: saved?.content || '' })
  const pending = useRef<ProjectDraft['pending']>(saved?.pending || null)
  const pendingScope = useRef(scope)
  if (pendingScope.current !== scope) { pending.current = saved?.pending || null; pendingScope.current = scope }
  const content = draft.scope === scope ? draft.content : saved?.content || ''
  useEffect(() => {
    if (!adminToken || tokenScope !== adminToken) return
    drafts.delete(linkId)
    drafts.set(linkId, { content, pending: pending.current })
    if (drafts.size > 20) { const oldest = drafts.keys().next().value; if (oldest) drafts.delete(oldest) }
  })
  return { content, setContent: (value: string) => setDraft({ scope, content: value }), pending }
}
