import { cloneElement } from 'react'
import type { ButtonHTMLAttributes, ReactElement } from 'react'

/** 发送控件使用全站提示，保留原节点、原生禁用与可访问名称。 */
export default function AIActionHint({ label, children }: { label: string; children: ReactElement<ButtonHTMLAttributes<HTMLButtonElement>> }) {
  const props: ButtonHTMLAttributes<HTMLButtonElement> & { 'data-tooltip': string } = { 'data-tooltip': label, title: undefined }
  return cloneElement(children, props)
}
