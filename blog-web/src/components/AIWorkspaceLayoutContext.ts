import { createContext, useContext, type ReactNode, type RefObject } from 'react'
import type { AIAttachment, AIContextMode, AIModelKey } from '../api/ai'
import type { AIBridgeAttachmentDraft } from '../lib/aiBridgeAttachments'

export interface AIWorkspaceDraft {
  input: string
  selected: string
  projectLinkID: string
  importSelected: string
  originImportID: string
  localContinuation: boolean
  sharedMode: boolean
  cloudOriginLinkID: string
  cloudStudyID: string
  contextMode: AIContextMode
  modelKey: AIModelKey
  attachments: AIAttachment[]
  bridgeAttachments: AIBridgeAttachmentDraft[]
  historyCollapsed: boolean
  readingMode: boolean
  scrollTop: number
  pendingRequest: { id: string; conversation: string; content: string; contextMode: AIContextMode; modelKey: AIModelKey; importID: string; sharedRecordID: string; attachments: AIAttachment[]; forkID?: string; forkNotes?: string; originLinkID: string; studyID: string } | null
  pendingBridgeRequest: { id: string; thread: string; content: string; attachmentIds: string[] } | null
}

export interface AIWorkspaceLayout {
  focusMode: boolean
  setFocusMode: (focus: boolean) => void
  navigation?: ReactNode
  controls?: ReactNode
  /** 只保留当前账号、当前浏览器进程中的未发送草稿；不写磁盘或服务器。 */
  draftRef?: RefObject<AIWorkspaceDraft | null>
}

export const AIWorkspaceLayoutContext = createContext<AIWorkspaceLayout>({ focusMode: false, setFocusMode: () => {} })
export function useAIWorkspaceLayout() { return useContext(AIWorkspaceLayoutContext) }
