/** 合并剪贴板图片的 files/items 表示，交由既有附件验证流程处理。 */
export function clipboardImages(clipboard: Pick<DataTransfer, 'files' | 'items'> | null): File[] {
  if (!clipboard) return []
  const files = Array.from(clipboard.files || [])
  for (const item of Array.from(clipboard.items || [])) {
    if (item.kind !== 'file' || !item.type.startsWith('image/')) continue
    const file = item.getAsFile()
    if (file) files.push(file)
  }
  const seen = new Set<string>()
  return files.filter(file => {
    if (!file.type.startsWith('image/')) return false
    const key = `${file.name}:${file.type}:${file.size}:${file.lastModified}`
    if (seen.has(key)) return false
    seen.add(key)
    return true
  }).map((file, index) => file.name ? file : new File([file], `pasted-image-${index + 1}.${file.type === 'image/jpeg' ? 'jpg' : file.type.split('/')[1] || 'png'}`, { type: file.type, lastModified: file.lastModified }))
}

/** 显隐使用不同阈值，轻微滚动不触发，靠近底端后才收起。 */
export function shouldShowLatest(distance: number, viewportHeight: number, visible: boolean): boolean {
  return distance > (visible ? Math.max(120, viewportHeight * .3) : Math.max(240, viewportHeight * .6))
}

export function clampOutlineOffset(offset: number, viewportHeight: number): number {
  const panelHeight = Math.min(440, Math.max(120, viewportHeight - 100))
  return Math.min(Math.max(0, offset), Math.max(0, viewportHeight - panelHeight - 80))
}

/** 只清理预览内部的选区，并将焦点归还仍存在的触发控件。 */
export function restorePreviewFocus(dialog: HTMLDialogElement | null, trigger: HTMLElement | null): void {
  const selection = window.getSelection()
  const inside = !!selection?.anchorNode && !!dialog?.contains(selection.anchorNode)
  const outsideRanges = selection && !inside ? Array.from({ length: selection.rangeCount }, (_, index) => selection.getRangeAt(index).cloneRange()) : []
  if (inside) selection?.removeAllRanges()
  if (trigger?.isConnected) trigger.focus({ preventScroll: true })
  // 部分浏览器归还焦点时会清掉正文选区，恢复仍在页面内的原范围。
  if (selection && outsideRanges.length && (selection.rangeCount !== outsideRanges.length || outsideRanges.some((range, index) => {
    const current = selection.getRangeAt(index)
    return current.startContainer !== range.startContainer || current.startOffset !== range.startOffset || current.endContainer !== range.endContainer || current.endOffset !== range.endOffset
  }))) {
    selection.removeAllRanges()
    for (const range of outsideRanges) if (range.startContainer.isConnected && range.endContainer.isConnected) selection.addRange(range)
  }
}
