import type { AIImportedThread, AIOverview } from '../api/ai'
import type { ProjectLink } from '../api/aiProjectLink'
import type { AIHistoryEntry } from '../components/AIHistorySidebarContent'

/** 保留可用原会话，并按更新时间和来源稳定排列。 */
export function buildAIHistoryEntries(overview: AIOverview | null, imports: AIImportedThread[], importsLoaded: boolean, projectLinks: ProjectLink[], sharedAvailable: boolean): AIHistoryEntry[] {
  const availableConversations = overview?.conversations.filter(item => !item.origin_import_id || importsLoaded && imports.some(value => value.id === item.origin_import_id)) || []
  return [
    ...availableConversations.map(item => ({ id: item.id, title: item.title, updatedAt: item.update_at, source: 'web' as const, originLinkId: item.origin_link_id, originImportId: item.origin_import_id, model: item.model_key, link: undefined as ProjectLink | undefined })),
    ...imports.map(item => ({ id: item.id, title: item.title, updatedAt: item.updated_at, source: 'codex' as const, model: undefined, link: undefined as ProjectLink | undefined })),
    ...(sharedAvailable ? projectLinks.map(item => ({ id: item.link_id, title: item.workspace_label || item.project_id, updatedAt: item.updated_at, source: 'link' as const, model: undefined, link: item })) : []),
  ].sort((a, b) => {
    const aActiveLink = a.source === 'link' && a.link?.enabled ? 1 : 0
    const bActiveLink = b.source === 'link' && b.link?.enabled ? 1 : 0
    if (aActiveLink !== bActiveLink) return bActiveLink - aActiveLink
    return (Date.parse(b.updatedAt) || 0) - (Date.parse(a.updatedAt) || 0) || `${a.source}:${a.id}`.localeCompare(`${b.source}:${b.id}`)
  })
}
