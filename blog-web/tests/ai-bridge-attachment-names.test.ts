import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import type { AIBridgeAttachment } from '../src/api/ai'
import {
  AI_BRIDGE_FILE_LIMIT,
  prepareBridgeAttachment,
  verifyBridgeAttachment,
  type AIBridgeAttachmentDraft,
} from '../src/lib/aiBridgeAttachments'

beforeEach(() => {
  let identity = 0
  vi.spyOn(crypto, 'randomUUID').mockImplementation(() =>
    `${String(++identity).padStart(8, '0')}-1000-4000-8000-123456789abc` as ReturnType<Crypto['randomUUID']>)
})
afterEach(() => vi.restoreAllMocks())

const transmittedName = (draft: AIBridgeAttachmentDraft) => draft.uploadName ?? draft.file.name
const nameBytes = (name: string) => new TextEncoder().encode(name).length
const expectCompatibleName = (draft: AIBridgeAttachmentDraft, extension: string) => {
  const name = transmittedName(draft)
  expect(name).not.toBe(draft.file.name)
  expect(name.endsWith(extension)).toBe(true)
  expect(name).toContain(draft.id.slice(0, 8))
  expect([...name].length).toBeLessThanOrEqual(120)
  expect(nameBytes(name)).toBeLessThanOrEqual(240)
  expect(name.length).toBeLessThanOrEqual(120)
  expect(name.normalize('NFC')).toBe(name)
  expect(new TextDecoder('utf-8', { fatal: true }).decode(new TextEncoder().encode(name))).toBe(name)
}
const readBytes = (file: File) => new Promise<number[]>((resolve, reject) => {
  const reader = new FileReader()
  reader.onload = () => resolve(Array.from(new Uint8Array(reader.result as ArrayBuffer)))
  reader.onerror = () => reject(reader.error)
  reader.readAsArrayBuffer(file)
})
const receipt = (draft: AIBridgeAttachmentDraft): AIBridgeAttachment => ({
  id: draft.id,
  name: transmittedName(draft),
  media_type: draft.file.type || 'application/octet-stream',
  size: draft.file.size,
  sha256: 'a'.repeat(64),
})

it('keeps a 238-byte Chinese PDF name and the original File', () => {
  const name = '文'.repeat(78) + '.pdf'
  expect(nameBytes(name)).toBe(238)
  const file = new File(['synthetic PDF bytes'], name, { type: 'application/pdf' })
  const draft = prepareBridgeAttachment(file)
  expect(draft.file).toBe(file)
  expect(transmittedName(draft)).toBe(name)
})

it('shortens a 241-byte Chinese PDF name without changing the original name', () => {
  const name = '文'.repeat(79) + '.pdf'
  expect(nameBytes(name)).toBe(241)
  const file = new File(['synthetic PDF bytes'], name, { type: 'application/pdf' })
  const draft = prepareBridgeAttachment(file)
  expect(draft.file).toBe(file)
  expect(draft.file.name).toBe(name)
  expectCompatibleName(draft, '.pdf')
})

it('gives two official-style long Chinese DOCX names distinct compatible names and keeps both byte streams', async () => {
  const prefix = '《2027年度广西壮族自治区公务员录用考试职位计划与报考资格审核说明》' + '考试录用有关事项补充说明'.repeat(7)
  const names = [prefix + '附件甲.docx', prefix + '附件乙.docx']
  const contents = [[0x50, 0x4b, 0, 1, 0xff], [0x50, 0x4b, 0, 2, 0xfe]]
  const files = names.map((name, index) => new File([new Uint8Array(contents[index]!)], name, {
    type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document',
    lastModified: index + 1,
  }))
  const drafts = files.map(prepareBridgeAttachment)
  expect(drafts[0]!.id).not.toBe(drafts[1]!.id)
  expect(transmittedName(drafts[0]!)).not.toBe(transmittedName(drafts[1]!))
  for (const [index, draft] of drafts.entries()) {
    expect(nameBytes(names[index]!)).toBeGreaterThan(240)
    expectCompatibleName(draft, '.docx')
    expect(draft.file).toBe(files[index])
    expect(draft.file.name).toBe(names[index])
    expect(draft.file.lastModified).toBe(index + 1)
    expect(await readBytes(draft.file)).toEqual(contents[index])
  }
})

it('accepts the phone screenshot title with a colon in its source label without changing original bytes', async () => {
  const name = '附件2：2027年度广西壮族自治区公安机关人民警察特殊职位招录人工智能与大数据侦察职位专业科目测试和专业技能测试大纲1797094397（来源:公考雷达APP）.docx'
  const contents = [0x50, 0x4b, 0, 0xff, 0x80]
  const file = new File([new Uint8Array(contents)], name, {
    type: 'application/vnd.openxmlformats-officedocument.wordprocessingml.document', lastModified: 73,
  })
  const draft = prepareBridgeAttachment(file)
  expect(transmittedName(draft)).toBe(name.replace(/:/g, '：'))
  expect(transmittedName(draft)).not.toContain(':')
  expect(draft.file).toBe(file)
  expect(draft.file.name).toBe(name)
  expect(draft.file.lastModified).toBe(73)
  expect(await readBytes(draft.file)).toEqual(contents)
  expect(verifyBridgeAttachment(receipt(draft), draft)).toEqual(receipt(draft))
  expect(() => verifyBridgeAttachment({ ...receipt(draft), name }, draft)).toThrow('上传响应不完整')
})

it.each(['report:2027.docx', '岗位（来源:公考雷达APP）.docx'])('converts title colons to full-width punctuation for transmission: %s', name => {
  const file = new File(['unchanged content'], name)
  const draft = prepareBridgeAttachment(file)
  expect(draft.file).toBe(file)
  expect(draft.file.name).toBe(name)
  expect(transmittedName(draft)).toBe(name.replace(/:/g, '：'))
})

it('applies the byte limit after converting a title colon', () => {
  const file = new File(['original bytes'], '文'.repeat(78) + ':.pdf')
  expect(nameBytes(file.name)).toBe(239)
  expect(nameBytes(file.name.replace(/:/g, '：'))).toBe(241)
  const draft = prepareBridgeAttachment(file)
  expect(draft.file).toBe(file)
  expectCompatibleName(draft, '.pdf')
  expect(transmittedName(draft)).not.toContain(':')
})

it('normalizes NFD before applying name limits while keeping the original File and bytes', async () => {
  const name = 'e\u0301'.repeat(59) + '.txt'
  expect([...name].length).toBeGreaterThan(120)
  const contents = [0, 0xff, 0x65, 0xcc, 0x81]
  const file = new File([new Uint8Array(contents)], name, { type: 'text/plain', lastModified: 73 })
  const draft = prepareBridgeAttachment(file)
  expect(transmittedName(draft)).toBe('é'.repeat(59) + '.txt')
  expect(draft.file).toBe(file)
  expect(draft.file.name).toBe(name)
  expect(draft.file.lastModified).toBe(73)
  expect(await readBytes(draft.file)).toEqual(contents)
})

it('leaves an already compatible NFC name unchanged', () => {
  const file = new File(['unchanged bytes'], 'café（附件）.txt', { type: 'text/plain' })
  const draft = prepareBridgeAttachment(file)
  expect(draft.file).toBe(file)
  expect(transmittedName(draft)).toBe(file.name)
})

it('shortens a name that exceeds only the Windows UTF-16 bound', () => {
  const name = 'a'.repeat(65) + '😀'.repeat(30) + '.pdf'
  expect([...name].length).toBeLessThanOrEqual(120)
  expect(nameBytes(name)).toBeLessThanOrEqual(240)
  expect(name.length).toBeGreaterThan(120)
  const file = new File(['original bytes'], name)
  const draft = prepareBridgeAttachment(file)
  expect(draft.file).toBe(file)
  expectCompatibleName(draft, '.pdf')
  expect(transmittedName(draft)).not.toContain('\ufffd')
})

it.each([
  '../outside.docx',
  'folder\\outside.docx',
  'C:outside.docx',
  'c:\\folder\\outside.docx',
  'report?.docx',
  'report\u0000.docx',
  'report\u0085.docx',
  'CON.docx',
  'Com¹.docx',
  'LPT9.docx',
  'report.docx.',
  'report.docx ',
  ' ',
])('continues rejecting an unsafe name rather than shortening it: %j', name => {
  expect(() => prepareBridgeAttachment(new File(['data'], name))).toThrow('附件文件名无效。')
})

it('accepts the 5 MB boundary and rejects a larger file before creating a draft', () => {
  const file = new File([new Uint8Array(AI_BRIDGE_FILE_LIMIT)], 'boundary.pdf')
  expect(prepareBridgeAttachment(file).file).toBe(file)
  const tooLarge = new File([new Uint8Array(AI_BRIDGE_FILE_LIMIT + 1)], 'oversized.pdf')
  expect(() => prepareBridgeAttachment(tooLarge)).toThrow('每个文件最多 5 MB。')
})

it('accepts the compatible name in an upload receipt and rejects the original overlong name', () => {
  const file = new File(['synthetic document'], '文'.repeat(100) + '.docx')
  const draft = prepareBridgeAttachment(file)
  const uploaded = receipt(draft)
  expect(verifyBridgeAttachment(uploaded, draft)).toBe(uploaded)
  expect(() => verifyBridgeAttachment({ ...uploaded, name: file.name }, draft)).toThrow('上传响应不完整')
})

it('rejects a different safe name even when an upload receipt has the right ID and size', () => {
  const draft = prepareBridgeAttachment(new File(['original bytes'], 'original.pdf'))
  const uploaded = receipt(draft)
  expect(verifyBridgeAttachment(uploaded, draft)).toBe(uploaded)
  expect(() => verifyBridgeAttachment({ ...uploaded, name: 'another.pdf' }, draft)).toThrow('上传响应不完整')
})
