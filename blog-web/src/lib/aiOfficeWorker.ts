import { extractOfficeText } from './aiOfficeCore'
import type { AIOfficeKind } from './aiOfficeCore'

type WorkerPort = {
  onmessage: ((event: MessageEvent<{ data: ArrayBuffer; kind: AIOfficeKind }>) => void) | null
  postMessage: (message: { text: string } | { error: string }) => void
}

const port = self as unknown as WorkerPort
port.onmessage = event => {
  void extractOfficeText(event.data.data, event.data.kind).then(
    text => port.postMessage({ text }),
    error => port.postMessage({ error: error instanceof Error ? error.message : 'Office 文件读取失败，请重新选择。' }),
  )
}
