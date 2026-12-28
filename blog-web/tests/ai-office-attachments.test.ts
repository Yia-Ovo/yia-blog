import { Blob as NodeBlob } from 'node:buffer'
import { DecompressionStream as NodeDecompressionStream } from 'node:stream/web'
import { deflateRawSync } from 'node:zlib'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { extractOfficeText } from '../src/lib/aiOfficeCore'
import { officeFileKind, readOfficeAttachment } from '../src/lib/aiOfficeAttachments'

vi.mock('../src/lib/aiOfficeWorker?worker&url', () => ({ default: 'https://office-test.pages.dev/assets/office-worker.js' }))

const wordNS = 'http://schemas.openxmlformats.org/wordprocessingml/2006/main'
const sheetNS = 'http://schemas.openxmlformats.org/spreadsheetml/2006/main'
const relationshipNS = 'http://schemas.openxmlformats.org/package/2006/relationships'
const officeRelationshipNS = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
const word = (body: string) => `<w:document xmlns:w="${wordNS}"><w:body>${body}</w:body></w:document>`
const paragraph = (text: string) => `<w:p><w:r><w:t xml:space="preserve">${text}</w:t></w:r></w:p>`
const worksheet = (body: string) => `<worksheet xmlns="${sheetNS}"><sheetData>${body}</sheetData></worksheet>`
type Entry = { name: string; text?: string; bytes?: Uint8Array; method?: number; flags?: number; crc?: number; declaredSize?: number }

function crc32(data: Uint8Array): number {
  let result = 0xffffffff
  for (const byte of data) {
    result ^= byte
    for (let bit = 0; bit < 8; bit++) result = result >>> 1 ^ (result & 1 ? 0xedb88320 : 0)
  }
  return (result ^ 0xffffffff) >>> 0
}

/** 合成 Office ZIP，不读取用户文档或配对信息。 */
function zip(entries: Entry[]): ArrayBuffer {
  const parts: Uint8Array[] = []
  const central: Uint8Array[] = []
  let offset = 0
  for (const entry of entries) {
    const name = new TextEncoder().encode(entry.name)
    const bytes = entry.bytes || new TextEncoder().encode(entry.text || '')
    const compressed = entry.method === 8 ? new Uint8Array(deflateRawSync(bytes)) : bytes
    const flags = entry.flags || 0
    const crc = entry.crc ?? crc32(bytes)
    const size = entry.declaredSize ?? bytes.length
    const local = new Uint8Array(30 + name.length)
    const localView = new DataView(local.buffer)
    localView.setUint32(0, 0x04034b50, true)
    localView.setUint16(4, 20, true)
    localView.setUint16(6, flags, true)
    localView.setUint16(8, entry.method || 0, true)
    localView.setUint32(14, flags & 8 ? 0 : crc, true)
    localView.setUint32(18, flags & 8 ? 0 : compressed.length, true)
    localView.setUint32(22, flags & 8 ? 0 : size, true)
    localView.setUint16(26, name.length, true)
    local.set(name, 30)
    parts.push(local, compressed)
    const record = new Uint8Array(46 + name.length)
    const recordView = new DataView(record.buffer)
    recordView.setUint32(0, 0x02014b50, true)
    recordView.setUint16(4, 20, true)
    recordView.setUint16(6, 20, true)
    recordView.setUint16(8, flags, true)
    recordView.setUint16(10, entry.method || 0, true)
    recordView.setUint32(16, crc, true)
    recordView.setUint32(20, compressed.length, true)
    recordView.setUint32(24, size, true)
    recordView.setUint16(28, name.length, true)
    recordView.setUint32(42, offset, true)
    record.set(name, 46)
    central.push(record)
    offset += local.length + compressed.length
    if (flags & 8) {
      const descriptor = new Uint8Array(16)
      const descriptorView = new DataView(descriptor.buffer)
      descriptorView.setUint32(0, 0x08074b50, true)
      descriptorView.setUint32(4, crc, true)
      descriptorView.setUint32(8, compressed.length, true)
      descriptorView.setUint32(12, size, true)
      parts.push(descriptor)
      offset += descriptor.length
    }
  }
  const directorySize = central.reduce((sum, item) => sum + item.length, 0)
  const end = new Uint8Array(22)
  const endView = new DataView(end.buffer)
  endView.setUint32(0, 0x06054b50, true)
  endView.setUint16(8, entries.length, true)
  endView.setUint16(10, entries.length, true)
  endView.setUint32(12, directorySize, true)
  endView.setUint32(16, offset, true)
  const result = new Uint8Array(offset + directorySize + end.length)
  let cursor = 0
  for (const part of [...parts, ...central, end]) { result.set(part, cursor); cursor += part.length }
  return result.buffer
}

function excel(sheets: { name: string; body: string; external?: boolean }[], extra: Entry[] = []): ArrayBuffer {
  const workbook = `<workbook xmlns="${sheetNS}" xmlns:r="${officeRelationshipNS}"><sheets>${sheets.map((sheet, index) => `<sheet name="${sheet.name}" sheetId="${index + 1}" r:id="rId${index + 1}"/>`).join('')}</sheets></workbook>`
  const relationships = `<Relationships xmlns="${relationshipNS}">${sheets.map((sheet, index) => `<Relationship Id="rId${index + 1}" Type="${officeRelationshipNS}/worksheet" Target="${sheet.external ? 'https://example.invalid/file.xml' : `worksheets/sheet${index + 1}.xml`}"${sheet.external ? ' TargetMode="External"' : ''}/>`).join('')}</Relationships>`
  return zip([
    { name: 'xl/workbook.xml', text: workbook, method: 8 },
    { name: 'xl/_rels/workbook.xml.rels', text: relationships, method: 8 },
    ...sheets.map((sheet, index) => ({ name: `xl/worksheets/sheet${index + 1}.xml`, text: worksheet(sheet.body), method: 8 })),
    ...extra,
  ])
}

beforeEach(() => { vi.stubGlobal('Blob', NodeBlob); vi.stubGlobal('DecompressionStream', NodeDecompressionStream) })
afterEach(() => { vi.useRealTimers(); vi.unstubAllGlobals() })

describe('Office 原文解析', () => {
  it.each([0, 8])('读取 Word 的中文、空格、换行与表格（压缩方式 %s）', async method => {
    const body = `${paragraph('  第一题 &amp; 选项  ')}<w:p><w:r><w:t>第二题</w:t><w:tab/><w:t>A</w:t><w:br/><w:t>继续</w:t></w:r></w:p><w:tbl><w:tr><w:tc>${paragraph('左格')}</w:tc><w:tc>${paragraph('右格')}</w:tc></w:tr></w:tbl>`
    const text = await extractOfficeText(zip([{ name: 'word/document.xml', text: word(body), method }]), 'word')
    expect(text).toBe('  第一题 & 选项  \n第二题\tA\n继续\n左格\n\t右格')
  })

  it('保留页眉、页脚和脚注，不执行宏文件', async () => {
    const text = await extractOfficeText(zip([
      { name: 'word/document.xml', text: word(paragraph('正文')) },
      { name: 'word/header1.xml', text: `<w:hdr xmlns:w="${wordNS}">${paragraph('页眉')}</w:hdr>` },
      { name: 'word/footer1.xml', text: `<w:ftr xmlns:w="${wordNS}">${paragraph('页脚')}</w:ftr>` },
      { name: 'word/footnotes.xml', text: `<w:footnotes xmlns:w="${wordNS}"><w:footnote>${paragraph('脚注原文')}</w:footnote></w:footnotes>` },
      { name: 'word/vbaProject.bin', bytes: new Uint8Array([1, 2, 3]) },
    ]), 'word')
    expect(text).toContain('正文\n\n[word/header1.xml]\n页眉')
    expect(text).toContain('[word/footer1.xml]\n页脚')
    expect(text).toContain('[word/footnotes.xml]\n脚注原文')
  })

  it('支持 UTF-16 XML 和 ZIP 数据描述符', async () => {
    const bytes = new Uint8Array(Buffer.from(`\ufeff${word(paragraph('UTF16 原文'))}`, 'utf16le'))
    expect(await extractOfficeText(zip([{ name: 'word/document.xml', bytes, method: 8, flags: 8 }]), 'word')).toBe('UTF16 原文')
  })

  it('保留 Excel 所有表名、单元格坐标、文字、原始数值与公式缓存', async () => {
    const first = '<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="inlineStr"><is><r><t>  长</t></r><r><t>文字  </t></r></is></c><c r="C1"><v>123456789012345.67890</v></c><c r="D1" t="b"><v>1</v></c><c r="E1"><f>SUM(C1,2)</f><v>123456789012347.67890</v></c><c r="F1" t="e"><v>#DIV/0!</v></c></row>'
    const second = '<row r="7"><c r="C7" t="str"><v>第二张表原文</v></c><c r="D7"><f t="shared" si="0" ref="D7:D8">C7+1</f><v>2</v></c></row><row r="8"><c r="D8"><f t="shared" si="0"/><v>3</v></c></row>'
    const text = await extractOfficeText(excel([{ name: '题目', body: first }, { name: '成绩', body: second }], [
      { name: 'xl/sharedStrings.xml', text: `<sst xmlns="${sheetNS}"><si><r><t>共享</t></r><rPh><t>不应重复的拼音</t></rPh><r><t>原文</t></r></si></sst>` },
    ]), 'excel')
    expect(text).toBe('[工作表：题目]\nA1\t共享原文\nB1\t  长文字  \nC1\t123456789012345.67890\nD1\t布尔值 1\nE1\t=SUM(C1,2) （缓存值：123456789012347.67890）\nF1\t错误 #DIV/0!\n\n[工作表：成绩]\nC7\t第二张表原文\nD7\t=C7+1 [t=shared, si=0, ref=D7:D8] （缓存值：2）\nD8\t= [t=shared, si=0] （缓存值：3）')
  })

  it('缺省单元格坐标按原有行列推导，不丢掉日期原值', async () => {
    const data = excel([{ name: '日期', body: '<row><c><v>45292.125</v></c><c t="d"><v>2024-01-01T03:00:00</v></c></row>' }])
    expect(await extractOfficeText(data, 'excel')).toBe('[工作表：日期]\nA1\t45292.125\nB1\t2024-01-01T03:00:00')
  })

  it('保留 Word 原文自身的尾部换行和 Tab', async () => {
    expect(await extractOfficeText(zip([{ name: 'word/document.xml', text: word(paragraph(' 原文 \n\t')) }]), 'word')).toBe(' 原文 \n\t')
  })

  it('跳过空样式单元格并单次还原 Excel 字符转义', async () => {
    const body = '<row r="1"><c r="A1" t="s"/><c r="B1" t="b"/><c r="C1" t="inlineStr"><is><t>原文_x000A_下一行_x005F_x0041_</t></is></c></row>'
    expect(await extractOfficeText(excel([{ name: '原文', body }]), 'excel')).toBe('[工作表：原文]\nC1\t原文\n下一行_x0041_')
  })

  it('拒绝包裹在伪造 XML 根节点中的正文', async () => {
    await expect(extractOfficeText(zip([{ name: 'word/document.xml', text: `<fake>${word(paragraph('伪造正文'))}</fake>` }]), 'word')).rejects.toThrow('Office 文件无法读取')
  })

  it.each([
    ['CRC 不一致', () => zip([{ name: 'word/document.xml', text: word(paragraph('文字')), crc: 0 }])],
    ['ZIP 越界', () => { const data = zip([{ name: 'word/document.xml', text: word(paragraph('文字')) }]); new DataView(data).setUint32(data.byteLength - 6, 0xfffffff0, true); return data }],
    ['加密 ZIP', () => zip([{ name: 'word/document.xml', text: word(paragraph('文字')), flags: 1 }])],
    ['不安全路径', () => zip([{ name: '../word/document.xml', text: word(paragraph('文字')) }])],
    ['重复 ZIP 条目', () => zip([{ name: 'word/document.xml', text: word(paragraph('甲')) }, { name: 'word/document.xml', text: word(paragraph('乙')) }])],
    ['实体注入', () => zip([{ name: 'word/document.xml', text: `<!DOCTYPE document [<!ENTITY test "原文">]>${word(paragraph('&test;'))}` }])],
    ['损坏 XML', () => zip([{ name: 'word/document.xml', text: `<w:document xmlns:w="${wordNS}"><w:p></w:document>` }])],
    ['伪造解压长度', () => zip([{ name: 'word/document.xml', text: word(paragraph('原文')), method: 8, declaredSize: 1 }])],
    ['非 Office 文件', () => zip([{ name: 'other.xml', text: '<root/>' }])],
  ] satisfies [string, () => ArrayBuffer][])('明确拒绝%s', async (_name, build) => {
    await expect(extractOfficeText(build(), 'word')).rejects.toThrow(/Office /)
  })

  it('拒绝指向外部的工作表，不发网络请求', async () => {
    await expect(extractOfficeText(excel([{ name: '外部', body: '', external: true }]), 'excel')).rejects.toThrow('Office 文件无法读取')
  })

  it('共享字符串下标错误不能变成空文本', async () => {
    await expect(extractOfficeText(excel([{ name: '表', body: '<row r="1"><c r="A1" t="s"><v>42</v></c></row>' }]), 'excel')).rejects.toThrow('Office 文件无法读取')
  })

  it('超过 8000 字明确拒绝，绝不截断原文', async () => {
    await expect(extractOfficeText(zip([{ name: 'word/document.xml', text: word(paragraph('题'.repeat(8001))), method: 8 }]), 'word')).rejects.toThrow('Office 正文最多 8000 字')
  })

  it('单 XML 和输入文件都有容量上限', async () => {
    await expect(extractOfficeText(zip([{ name: 'word/document.xml', text: word(paragraph('题')), method: 8, declaredSize: 2 * 1024 * 1024 + 1 }]), 'word')).rejects.toThrow('Office 解压内容过大')
    await expect(extractOfficeText(new ArrayBuffer(5 * 1024 * 1024 + 1), 'word')).rejects.toThrow('Office 文件最多 5 MB')
  })

  it('多个正常大小 XML 的解压总量也有上限', async () => {
    const data = excel(Array.from({ length: 6 }, (_, index) => ({ name: `表${index + 1}`, body: `${' '.repeat(1600 * 1024)}<row r="1"><c r="A1"><v>1</v></c></row>` })))
    await expect(extractOfficeText(data, 'excel')).rejects.toThrow('Office 解压内容过大')
  })

  it('空文档和空工作簿不能冒称解析成功', async () => {
    await expect(extractOfficeText(zip([{ name: 'word/document.xml', text: word('') }]), 'word')).rejects.toThrow('没有可读取的文字')
    await expect(extractOfficeText(excel([{ name: '空表', body: '' }]), 'excel')).rejects.toThrow('没有可读取的文字')
  })

  it('不支持解压的浏览器给出明确提示', async () => {
    vi.stubGlobal('DecompressionStream', undefined)
    await expect(extractOfficeText(zip([{ name: 'word/document.xml', text: word(paragraph('原文')), method: 8 }]), 'word')).rejects.toThrow('当前浏览器不支持 Office 解压')
  })
})

class FakeWorker {
  static instances: FakeWorker[] = []
  readonly terminate = vi.fn()
  readonly postMessage = vi.fn()
  onmessage: ((event: MessageEvent<unknown>) => void) | null = null
  onerror: (() => void) | null = null
  onmessageerror: (() => void) | null = null
  constructor(readonly url: string | URL, readonly options?: WorkerOptions) { FakeWorker.instances.push(this) }
  reply(data: unknown) { this.onmessage?.({ data } as MessageEvent<unknown>) }
}

describe('Office Worker 生命周期', () => {
  const createObjectURL = vi.fn(() => 'blob:http://localhost/office-wrapper')
  const revokeObjectURL = vi.fn()
  const NativeURL = URL
  beforeEach(() => {
    FakeWorker.instances = []
    createObjectURL.mockClear()
    revokeObjectURL.mockClear()
    class TestURL extends NativeURL {
      static createObjectURL = createObjectURL
      static revokeObjectURL = revokeObjectURL
    }
    vi.stubGlobal('URL', TestURL)
    vi.stubGlobal('Worker', FakeWorker)
  })

  it('跨源 CDN 使用网页同源包装，结束后释放地址', async () => {
    const promise = readOfficeAttachment(new ArrayBuffer(10), '题.docx')
    const worker = FakeWorker.instances[0]!
    expect(worker.url).toBe('blob:http://localhost/office-wrapper')
    expect(worker.options).toEqual({ type: 'module' })
    expect(createObjectURL).toHaveBeenCalledOnce()
    worker.reply({ text: '完整原文' })
    await expect(promise).resolves.toMatchObject({ data: '完整原文' })
    expect(revokeObjectURL).toHaveBeenCalledExactlyOnceWith(worker.url)
  })

  it('构造失败仍释放包装地址', async () => {
    vi.stubGlobal('Worker', class { constructor() { throw new DOMException('跨源限制', 'SecurityError') } })
    await expect(readOfficeAttachment(new ArrayBuffer(10), '题.docx')).rejects.toThrow('Office 文件读取失败')
    expect(revokeObjectURL).toHaveBeenCalledExactlyOnceWith('blob:http://localhost/office-wrapper')
  })

  it('文件派发失败仍终止 Worker 并释放包装地址', async () => {
    class FailingWorker extends FakeWorker { postMessage = vi.fn(() => { throw new Error('派发失败') }) }
    vi.stubGlobal('Worker', FailingWorker)
    await expect(readOfficeAttachment(new ArrayBuffer(10), '题.docx')).rejects.toThrow('Office 文件读取失败')
    expect(FakeWorker.instances[0]!.terminate).toHaveBeenCalledOnce()
    expect(revokeObjectURL).toHaveBeenCalledOnce()
  })

  it('支持现代 Word / Excel，旧格式明确提示转换', () => {
    expect(officeFileKind('题目.DOCX')).toBe('word')
    expect(officeFileKind('题目.docm')).toBe('word')
    expect(officeFileKind('成绩.xlsx')).toBe('excel')
    expect(officeFileKind('成绩.xlsm')).toBe('excel')
    expect(officeFileKind('未知.zip')).toBeUndefined()
    expect(() => officeFileKind('旧题.doc')).toThrow('另存为 DOCX / XLSX')
    expect(() => officeFileKind('旧表.xls')).toThrow('另存为 DOCX / XLSX')
  })

  it('成功保留原文和原名信息，并释放 Worker', async () => {
    const data = new ArrayBuffer(10)
    const promise = readOfficeAttachment(data, '题目.docx')
    const worker = FakeWorker.instances[0]!
    expect(worker.postMessage).toHaveBeenCalledWith({ data, kind: 'word' }, [data])
    worker.reply({ text: '  题目原文\n答案  ' })
    await expect(promise).resolves.toEqual({ name: '题目.docx.txt', media_type: 'text/plain', data: '  题目原文\n答案  ' })
    expect(worker.terminate).toHaveBeenCalledOnce()
    expect(worker.onmessage).toBeNull()
  })

  it('用户取消立即终止，不接受迟到结果', async () => {
    const controller = new AbortController()
    const promise = readOfficeAttachment(new ArrayBuffer(10), '成绩.xlsx', controller.signal)
    const rejection = expect(promise).rejects.toMatchObject({ name: 'AbortError' })
    const worker = FakeWorker.instances[0]!
    const late = worker.onmessage
    controller.abort()
    late?.({ data: { text: '迟到内容' } } as MessageEvent<unknown>)
    await rejection
    expect(worker.terminate).toHaveBeenCalledOnce()
    expect(revokeObjectURL).toHaveBeenCalledOnce()
  })

  it('已取消的请求不创建 Worker', async () => {
    const controller = new AbortController()
    controller.abort()
    await expect(readOfficeAttachment(new ArrayBuffer(10), '题.docx', controller.signal)).rejects.toMatchObject({ name: 'AbortError' })
    expect(FakeWorker.instances).toHaveLength(0)
  })

  it('15 秒超时终止，避免解析一直占用资源', async () => {
    vi.useFakeTimers()
    const promise = readOfficeAttachment(new ArrayBuffer(10), '题.docx')
    const rejection = expect(promise).rejects.toThrow('Office 解析超时')
    await vi.advanceTimersByTimeAsync(15000)
    await rejection
    expect(FakeWorker.instances[0]!.terminate).toHaveBeenCalledOnce()
    expect(revokeObjectURL).toHaveBeenCalledOnce()
  })

  it.each([{ error: 'Office 正文最多 8000 字，请拆分文件后重试。' }, null, { text: '' }, { text: '题'.repeat(8001) }, { text: '坏\u0000文字' }])('失败或不合法回复也释放 Worker', async reply => {
    const promise = readOfficeAttachment(new ArrayBuffer(10), '题.docx')
    const rejection = expect(promise).rejects.toThrow(/Office /)
    FakeWorker.instances[0]!.reply(reply)
    await rejection
    expect(FakeWorker.instances[0]!.terminate).toHaveBeenCalledOnce()
  })

  it.each(['error', 'messageerror'])('Worker %s 会释放资源', async event => {
    const promise = readOfficeAttachment(new ArrayBuffer(10), '题.docx')
    const rejection = expect(promise).rejects.toThrow('Office 文件读取失败')
    const worker = FakeWorker.instances[0]!
    if (event === 'error') worker.onerror?.()
    else worker.onmessageerror?.()
    await rejection
    expect(worker.terminate).toHaveBeenCalledOnce()
    expect(revokeObjectURL).toHaveBeenCalledOnce()
  })

  it('容量错误和浏览器能力缺失在启动前给出反馈', async () => {
    await expect(readOfficeAttachment(new ArrayBuffer(0), '题.docx')).rejects.toThrow('最多 5 MB')
    await expect(readOfficeAttachment(new ArrayBuffer(5 * 1024 * 1024 + 1), '题.docx')).rejects.toThrow('最多 5 MB')
    expect(FakeWorker.instances).toHaveLength(0)
    vi.stubGlobal('Worker', undefined)
    await expect(readOfficeAttachment(new ArrayBuffer(10), '题.docx')).rejects.toThrow('当前浏览器不支持 Office 解析')
  })
})
