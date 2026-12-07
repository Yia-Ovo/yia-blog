import type { ReactNode } from 'react'
import useScrollActivity from '../hooks/useScrollActivity'

/** AIHistoryList 为每份桌面与弹窗历史绑定独立的滚动生命周期。 */
export default function AIHistoryList({ label, children }: { label: string; children: ReactNode }) {
  const scroll = useScrollActivity<HTMLElement>()
  return <nav ref={scroll} className="ai-conversation-list scrollbar-on-scroll" aria-label={label} tabIndex={0}>{children}</nav>
}
