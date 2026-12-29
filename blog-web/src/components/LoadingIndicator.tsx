import type { ReactNode } from 'react'
import './loading-indicator.css'

/** 动画只装饰现有加载文字；状态播报由所在区域负责，避免重复读出。 */
export default function LoadingIndicator({ label, className = '', size = 'small' }: {
  label?: ReactNode; className?: string; size?: 'small' | 'large'
}) {
  const text = typeof label === 'string' ? label.replace(/(?:\.{3}|…)+\s*$/u, '') : label
  return <span className={`loading-indicator ${className}`.trim()} data-size={size}>
    {label !== undefined && <span className="loading-indicator-label">{text}</span>}
    <span className="loading-indicator-mark" aria-hidden="true"><i /><i /><i /></span>
  </span>
}
