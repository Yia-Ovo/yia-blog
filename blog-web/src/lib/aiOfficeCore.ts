import { SaxesParser } from 'saxes'
import type { SaxesTagNS } from 'saxes'

export type AIOfficeKind = 'word' | 'excel'

export const AI_OFFICE_MAX_BYTES = 5 * 1024 * 1024
export const AI_OFFICE_MAX_CHARACTERS = 8000
const MAX_XML_BYTES = 2 * 1024 * 1024
const MAX_TOTAL_XML_BYTES = 8 * 1024 * 1024
const MAX_ZIP_ENTRIES = 2048
const WORD_NAMESPACES = new Set(['http://schemas.openxmlformats.org/wordprocessingml/2006/main', 'http://purl.oclc.org/ooxml/wordprocessingml/main'])
const SHEET_NAMESPACES = new Set(['http://schemas.openxmlformats.org/spreadsheetml/2006/main', 'http://purl.oclc.org/ooxml/spreadsheetml/main'])
const RELATIONSHIP_NAMESPACES = new Set(['http://schemas.openxmlformats.org/package/2006/relationships', 'http://purl.oclc.org/ooxml/package/relationships'])
const INVALID_FILE = 'Office 文件无法读取，请确认文件完整且未加密，或另存为 DOCX / XLSX。'

type ZipEntry = { name: string; method: number; flags: number; crc: number; compressed: number; size: number; offset: number }
type XMLHandlers = { open?: (tag: SaxesTagNS) => void; close?: (tag: SaxesTagNS) => void; text?: (text: string) => void }
type Relationship = { target: string; type: string; external: boolean }

function invalid(): never { throw new Error(INVALID_FILE) }

function checkBounds(offset: number, length: number, limit: number): void {
  if (!Number.isSafeInteger(offset) || !Number.isSafeInteger(length) || offset < 0 || length < 0 || offset > limit - length) invalid()
}

function crc32(bytes: Uint8Array): number {
  let crc = 0xffffffff
  for (const byte of bytes) {
    crc ^= byte
    for (let bit = 0; bit < 8; bit++) crc = (crc >>> 1) ^ ((crc & 1) ? 0xedb88320 : 0)
  }
  return (crc ^ 0xffffffff) >>> 0
}

function decodeUTF8(bytes: Uint8Array): string {
  try { return new TextDecoder('utf-8', { fatal: true }).decode(bytes) } catch { return invalid() }
}

function safePath(name: string): boolean {
  const parts = name.split('/')
  return Boolean(name) && !name.startsWith('/') && !/[\\:\u0000-\u001f\u007f]/.test(name)
    && parts.every((part, index) => part !== '.' && part !== '..' && (part !== '' || index === parts.length - 1 && name.endsWith('/')))
}

/** OfficeZIP 只在内存读取指定 XML，限制实际解压量且不解压到磁盘。 */
class OfficeZIP {
  private readonly entries = new Map<string, ZipEntry>()
  private readonly view: DataView
  private readonly directoryOffset: number
  private totalXMLBytes = 0
  private readonly xmlCache = new Map<string, string>()

  constructor(private readonly bytes: Uint8Array) {
    if (!bytes.length || bytes.length > AI_OFFICE_MAX_BYTES) throw new Error('Office 文件最多 5 MB，请压缩后重试。')
    this.view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
    let end = -1
    for (let cursor = bytes.length - 22; cursor >= Math.max(0, bytes.length - 65557); cursor--) {
      if (this.view.getUint32(cursor, true) === 0x06054b50 && cursor + 22 + this.view.getUint16(cursor + 20, true) === bytes.length) { end = cursor; break }
    }
    if (end < 0) invalid()
    const count = this.view.getUint16(end + 10, true)
    const directorySize = this.view.getUint32(end + 12, true)
    this.directoryOffset = this.view.getUint32(end + 16, true)
    if (this.view.getUint16(end + 4, true) || this.view.getUint16(end + 6, true) || this.view.getUint16(end + 8, true) !== count
      || !count || count > MAX_ZIP_ENTRIES || directorySize === 0xffffffff || this.directoryOffset === 0xffffffff) invalid()
    checkBounds(this.directoryOffset, directorySize, end)
    let cursor = this.directoryOffset
    const directoryEnd = cursor + directorySize
    for (let index = 0; index < count; index++) {
      checkBounds(cursor, 46, directoryEnd)
      if (this.view.getUint32(cursor, true) !== 0x02014b50) invalid()
      const flags = this.view.getUint16(cursor + 8, true)
      const method = this.view.getUint16(cursor + 10, true)
      const compressed = this.view.getUint32(cursor + 20, true)
      const size = this.view.getUint32(cursor + 24, true)
      const nameSize = this.view.getUint16(cursor + 28, true)
      const extraSize = this.view.getUint16(cursor + 30, true)
      const commentSize = this.view.getUint16(cursor + 32, true)
      const offset = this.view.getUint32(cursor + 42, true)
      checkBounds(cursor + 46, nameSize + extraSize + commentSize, directoryEnd)
      // Office 的标准 ZIP 无需分卷、加密或 ZIP64；UTF-8 名称与数据描述符可用。
      if (flags & ~0x080e || method !== 0 && method !== 8 || compressed === 0xffffffff || size === 0xffffffff
        || offset === 0xffffffff || this.view.getUint16(cursor + 34, true)) invalid()
      const name = decodeUTF8(bytes.subarray(cursor + 46, cursor + 46 + nameSize))
      if (!safePath(name) || this.entries.has(name)) invalid()
      let extraCursor = cursor + 46 + nameSize
      const extraEnd = extraCursor + extraSize
      while (extraCursor < extraEnd) {
        checkBounds(extraCursor, 4, extraEnd)
        const field = this.view.getUint16(extraCursor, true)
        const length = this.view.getUint16(extraCursor + 2, true)
        checkBounds(extraCursor + 4, length, extraEnd)
        if (field === 1) invalid()
        extraCursor += 4 + length
      }
      this.entries.set(name, { name, flags, method, compressed, size, offset, crc: this.view.getUint32(cursor + 16, true) })
      cursor += 46 + nameSize + extraSize + commentSize
    }
    if (cursor !== directoryEnd) invalid()
  }

  names(): string[] { return [...this.entries.keys()] }
  has(name: string): boolean { return this.entries.has(name) }

  async xml(name: string): Promise<string> {
    const cached = this.xmlCache.get(name)
    if (cached !== undefined) return cached
    const entry = this.entries.get(name)
    if (!entry || !name.endsWith('.xml') && !name.endsWith('.rels')) invalid()
    if (entry.size > MAX_XML_BYTES || this.totalXMLBytes + entry.size > MAX_TOTAL_XML_BYTES) throw new Error('Office 解压内容过大，请拆分文件后重试。')
    checkBounds(entry.offset, 30, this.directoryOffset)
    const offset = entry.offset
    const nameSize = this.view.getUint16(offset + 26, true)
    const extraSize = this.view.getUint16(offset + 28, true)
    const start = offset + 30 + nameSize + extraSize
    checkBounds(offset + 30, nameSize + extraSize, this.directoryOffset)
    checkBounds(start, entry.compressed, this.directoryOffset)
    if (this.view.getUint32(offset, true) !== 0x04034b50 || this.view.getUint16(offset + 6, true) !== entry.flags
      || this.view.getUint16(offset + 8, true) !== entry.method || decodeUTF8(this.bytes.subarray(offset + 30, offset + 30 + nameSize)) !== name) invalid()
    if (!(entry.flags & 8) && (this.view.getUint32(offset + 14, true) !== entry.crc
      || this.view.getUint32(offset + 18, true) !== entry.compressed || this.view.getUint32(offset + 22, true) !== entry.size)) invalid()
    const compressed = this.bytes.slice(start, start + entry.compressed)
    let data: Uint8Array
    if (entry.method === 0) data = compressed
    else {
      if (typeof DecompressionStream === 'undefined') throw new Error('当前浏览器不支持 Office 解压，请更新浏览器或另存为文字文件。')
      let stream: DecompressionStream
      try { stream = new DecompressionStream('deflate-raw') } catch { throw new Error('当前浏览器不支持 Office 解压，请更新浏览器或另存为文字文件。') }
      const reader = new Blob([compressed]).stream().pipeThrough(stream).getReader()
      const chunks: Uint8Array[] = []
      let length = 0
      try {
        for (;;) {
          const next = await reader.read()
          if (next.done) break
          length += next.value.byteLength
          if (length > entry.size || length > MAX_XML_BYTES || this.totalXMLBytes + length > MAX_TOTAL_XML_BYTES) {
            await reader.cancel()
            throw new Error('Office 解压内容过大，请拆分文件后重试。')
          }
          chunks.push(next.value)
        }
      } finally { reader.releaseLock() }
      data = new Uint8Array(length)
      let cursor = 0
      for (const chunk of chunks) { data.set(chunk, cursor); cursor += chunk.length }
    }
    if (data.length !== entry.size || crc32(data) !== entry.crc) invalid()
    this.totalXMLBytes += data.length
    let xml: string
    try {
      const utf16LE = data[0] === 0xff && data[1] === 0xfe || data[0] === 0x3c && data[1] === 0
      const utf16BE = data[0] === 0xfe && data[1] === 0xff || data[0] === 0 && data[1] === 0x3c
      xml = new TextDecoder(utf16LE ? 'utf-16le' : utf16BE ? 'utf-16be' : 'utf-8', { fatal: true }).decode(data)
    } catch { return invalid() }
    if (/<!\s*(?:DOCTYPE|ENTITY)\b/i.test(xml)) invalid()
    this.xmlCache.set(name, xml)
    return xml
  }
}

function parseXML(xml: string, handlers: XMLHandlers, root?: { names: string[]; namespaces: Set<string> }): void {
  const parser = new SaxesParser({ xmlns: true })
  let depth = 0
  parser.on('doctype', invalid)
  parser.on('error', invalid)
  parser.on('opentag', tag => {
    if (++depth > 128) invalid()
    if (depth === 1 && root && (!root.names.includes(tag.local) || !root.namespaces.has(tag.uri))) invalid()
    handlers.open?.(tag)
  })
  parser.on('closetag', tag => { handlers.close?.(tag); depth-- })
  parser.on('text', text => handlers.text?.(text))
  parser.on('cdata', text => handlers.text?.(text))
  parser.write(xml).close()
}

function attribute(tag: SaxesTagNS, local: string): string | undefined {
  return Object.values(tag.attributes).find(value => value.local === local)?.value
}

function checkedText(text: string): string {
  if (Array.from(text).length > AI_OFFICE_MAX_CHARACTERS) throw new Error('Office 正文最多 8000 字，请拆分文件后重试。')
  if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f]/.test(text)) invalid()
  return text
}

function resolvePart(base: string, target: string): string {
  if (!target || /[\\:\u0000-\u001f\u007f?#]/.test(target)) invalid()
  const parts = target.startsWith('/') ? [] : base.split('/').slice(0, -1)
  for (const part of target.split('/')) {
    if (!part || part === '.') continue
    if (part === '..') { if (!parts.length) invalid(); parts.pop() }
    else parts.push(part)
  }
  const resolved = parts.join('/')
  if (!safePath(resolved)) invalid()
  return resolved
}

async function readRelationships(zip: OfficeZIP, path: string, base: string): Promise<Map<string, Relationship>> {
  const result = new Map<string, Relationship>()
  if (!zip.has(path)) return result
  parseXML(await zip.xml(path), { open: tag => {
    if (!RELATIONSHIP_NAMESPACES.has(tag.uri) || tag.local !== 'Relationship') return
    const id = attribute(tag, 'Id')
    const target = attribute(tag, 'Target')
    const type = attribute(tag, 'Type')
    if (!id || !target || !type || result.has(id)) invalid()
    const external = attribute(tag, 'TargetMode') === 'External'
    result.set(id, { target: external ? target : resolvePart(base, target), type, external })
  } }, { names: ['Relationships'], namespaces: RELATIONSHIP_NAMESPACES })
  return result
}

function extractWordXML(xml: string): string {
  let result = ''
  let separators = ''
  let textDepth = 0
  let rootValid = false
  const appendText = (text: string) => {
    if (!text) return
    result += separators + text
    separators = ''
    checkedText(result)
  }
  parseXML(xml, {
    open: tag => {
      if (!WORD_NAMESPACES.has(tag.uri)) return
      if (['document', 'hdr', 'ftr', 'footnotes', 'endnotes', 'comments'].includes(tag.local)) rootValid = true
      if (tag.local === 't' || tag.local === 'delText' || tag.local === 'instrText') textDepth++
      if (tag.local === 'tab') appendText('\t')
      if (tag.local === 'br' || tag.local === 'cr') appendText('\n')
    },
    text: text => { if (textDepth) appendText(text) },
    close: tag => {
      if (!WORD_NAMESPACES.has(tag.uri)) return
      if (tag.local === 't' || tag.local === 'delText' || tag.local === 'instrText') textDepth--
      if (tag.local === 'p' || tag.local === 'tr') separators += '\n'
      if (tag.local === 'tc') separators += '\t'
    },
  }, { names: ['document', 'hdr', 'ftr', 'footnotes', 'endnotes', 'comments'], namespaces: WORD_NAMESPACES })
  if (!rootValid) invalid()
  // 只省略最后生成的分隔符，正文自身的尾部换行、空格与 tab 原样保留。
  return checkedText(result)
}

async function extractWord(zip: OfficeZIP): Promise<string> {
  if (!zip.has('word/document.xml')) invalid()
  const sections = [extractWordXML(await zip.xml('word/document.xml'))]
  const extraParts = new Set<string>()
  const relationships = await readRelationships(zip, 'word/_rels/document.xml.rels', 'word/document.xml')
  for (const relationship of relationships.values()) {
    if (!relationship.external && /\/(?:header|footer|footnotes|endnotes|comments)$/.test(relationship.type)) extraParts.add(relationship.target)
  }
  for (const name of zip.names()) if (/^word\/(?:header\d+|footer\d+|footnotes|endnotes|comments)\.xml$/.test(name)) extraParts.add(name)
  for (const name of extraParts) {
    const text = extractWordXML(await zip.xml(name))
    if (text) sections.push(`[${name}]\n${text}`)
    checkedText(sections.join('\n\n'))
  }
  return checkedText(sections.filter(Boolean).join('\n\n'))
}

function extractSharedStrings(xml: string): string[] {
  const strings: string[] = []
  let current: string | null = null
  let inText = false
  let phoneticDepth = 0
  parseXML(xml, {
    open: tag => {
      if (!SHEET_NAMESPACES.has(tag.uri)) return
      if (tag.local === 'si') { if (current !== null) invalid(); current = '' }
      if (tag.local === 'rPh') phoneticDepth++
      if (tag.local === 't' && !phoneticDepth) inText = true
    },
    text: text => { if (inText && current !== null) current += text },
    close: tag => {
      if (!SHEET_NAMESPACES.has(tag.uri)) return
      if (tag.local === 't') inText = false
      if (tag.local === 'rPh') phoneticDepth--
      if (tag.local === 'si') { if (current === null) invalid(); strings.push(decodeSheetString(current)); current = null }
    },
  }, { names: ['sst'], namespaces: SHEET_NAMESPACES })
  return strings
}

function decodeSheetString(value: string): string {
  // 单次替换保留被转义的字面量 _xHHHH_，不递归解码。
  return value.replace(/_x([0-9a-f]{4})_/gi, (_match, hex: string) => String.fromCharCode(parseInt(hex, 16)))
}

function columnNumber(name: string): number {
  let number = 0
  for (const letter of name) number = number * 26 + letter.charCodeAt(0) - 64
  if (number < 1 || number > 16384) invalid()
  return number
}

function columnName(number: number): string {
  let name = ''
  while (number > 0) { number--; name = String.fromCharCode(65 + number % 26) + name; number = Math.floor(number / 26) }
  return name
}

function extractWorksheet(xml: string, shared: string[]): string {
  let output = ''
  let row = 0
  let column = 0
  let current: { reference: string; type: string; value: string; inline: string; formula: string; formulaAttributes: string } | null = null
  let capture: 'value' | 'inline' | 'formula' | null = null
  let phoneticDepth = 0
  let rootValid = false
  const seen = new Set<string>()
  parseXML(xml, {
    open: tag => {
      if (!SHEET_NAMESPACES.has(tag.uri)) return
      if (tag.local === 'worksheet') rootValid = true
      if (tag.local === 'row') {
        const supplied = attribute(tag, 'r')
        row = supplied ? Number(supplied) : row + 1
        if (!Number.isInteger(row) || row < 1 || row > 1048576) invalid()
        column = 0
      }
      if (tag.local === 'c') {
        if (current) invalid()
        const reference = attribute(tag, 'r') || `${columnName(column + 1)}${row}`
        const match = /^([A-Z]{1,3})([1-9][0-9]{0,6})$/.exec(reference)
        if (!match || Number(match[2]) > 1048576 || seen.has(reference)) invalid()
        column = columnNumber(match[1]!)
        seen.add(reference)
        current = { reference, type: attribute(tag, 't') || 'n', value: '', inline: '', formula: '', formulaAttributes: '' }
      }
      if (tag.local === 'rPh') phoneticDepth++
      if (current && tag.local === 'v') capture = 'value'
      if (current && tag.local === 't' && !phoneticDepth) capture = 'inline'
      if (current && tag.local === 'f') {
        capture = 'formula'
        current.formulaAttributes = Object.values(tag.attributes).filter(item => ['t', 'si', 'ref'].includes(item.local)).map(item => `${item.local}=${item.value}`).join(', ')
      }
    },
    text: text => {
      if (!current || !capture) return
      if (capture === 'value') current.value += text
      else if (capture === 'inline') current.inline += text
      else current.formula += text
    },
    close: tag => {
      if (!SHEET_NAMESPACES.has(tag.uri)) return
      if (tag.local === 'v' || tag.local === 't' || tag.local === 'f') capture = null
      if (tag.local === 'rPh') phoneticDepth--
      if (tag.local !== 'c' || !current) return
      let value = current.value
      if (current.type === 's' && value !== '') {
        if (!/^[0-9]+$/.test(value) || shared[Number(value)] === undefined) invalid()
        value = shared[Number(value)]!
      } else if (current.type === 'inlineStr') value = decodeSheetString(current.inline)
      else if (!['n', 'str', 'b', 'e', 'd', 's'].includes(current.type)) invalid()
      else if (current.type === 'str') value = decodeSheetString(value)
      if (current.type === 'b' && value !== '') { if (value !== '0' && value !== '1') invalid(); value = `布尔值 ${value}` }
      if (current.type === 'e' && value !== '') value = `错误 ${value}`
      if (current.formula || current.formulaAttributes) value = `=${current.formula}${current.formulaAttributes ? ` [${current.formulaAttributes}]` : ''}${value !== '' ? ` （缓存值：${value}）` : ''}`
      if (value !== '') output += `${current.reference}\t${value}\n`
      checkedText(output)
      current = null
    },
  }, { names: ['worksheet'], namespaces: SHEET_NAMESPACES })
  if (!rootValid || current) invalid()
  return output.replace(/\n$/, '')
}

async function extractExcel(zip: OfficeZIP): Promise<string> {
  if (!zip.has('xl/workbook.xml')) invalid()
  const relationships = await readRelationships(zip, 'xl/_rels/workbook.xml.rels', 'xl/workbook.xml')
  const sheets: { name: string; id: string }[] = []
  const ids = new Set<string>()
  let rootValid = false
  parseXML(await zip.xml('xl/workbook.xml'), { open: tag => {
    if (!SHEET_NAMESPACES.has(tag.uri)) return
    if (tag.local === 'workbook') rootValid = true
    if (tag.local !== 'sheet') return
    const name = attribute(tag, 'name')
    const id = attribute(tag, 'id')
    if (!name || !id || ids.has(id)) invalid()
    ids.add(id)
    sheets.push({ name, id })
  } }, { names: ['workbook'], namespaces: SHEET_NAMESPACES })
  if (!rootValid || !sheets.length) invalid()
  const sharedRelationship = [...relationships.values()].find(item => /\/sharedStrings$/.test(item.type) && !item.external)
  const sharedPath = sharedRelationship?.target || 'xl/sharedStrings.xml'
  const shared = zip.has(sharedPath) ? extractSharedStrings(await zip.xml(sharedPath)) : []
  const sections: string[] = []
  let hasText = false
  for (const sheet of sheets) {
    const relationship = relationships.get(sheet.id)
    if (!relationship || relationship.external || !/\/worksheet$/.test(relationship.type)) invalid()
    const text = extractWorksheet(await zip.xml(relationship.target), shared)
    hasText ||= Boolean(text)
    sections.push(`[工作表：${sheet.name}]\n${text}`)
    checkedText(sections.join('\n\n'))
  }
  return hasText ? sections.join('\n\n') : ''
}

/** extractOfficeText 保留段落与单元格原文，不执行宏、公式或外部链接。 */
export async function extractOfficeText(data: ArrayBuffer, kind: AIOfficeKind): Promise<string> {
  try {
    const zip = new OfficeZIP(new Uint8Array(data))
    const text = kind === 'word' ? await extractWord(zip) : await extractExcel(zip)
    if (!text.trim()) throw new Error('Office 中没有可读取的文字，请改用截图或文字文件。')
    return checkedText(text)
  } catch (error) {
    if (error instanceof Error && (error.message.startsWith('Office ') || error.message.startsWith('当前浏览器'))) throw error
    throw new Error(INVALID_FILE)
  }
}
