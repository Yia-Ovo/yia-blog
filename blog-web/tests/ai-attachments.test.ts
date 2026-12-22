import { expect, it } from 'vitest'
import {
  attachmentImage,
  createPastedTextFile,
  looksLikeMarkdown,
  prepareAttachment,
  preparePastedTextAttachments,
} from '../src/lib/aiAttachments'

it('reads UTF-8 code including Chinese and rejects binary or unsupported files', async () => {
  expect(await prepareAttachment(new File(['package main\n// 面试项目'], 'main.go'))).toEqual({ name: 'main.go', media_type: 'text/plain', data: 'package main\n// 面试项目' })
  for (const file of [new File(['%PDF'], 'resume.pdf'), new File(['a\0b'], 'a.go'), new File([new Uint8Array([0xff])], 'a.txt'), new File(['字'.repeat(8001)], 'a.md')]) await expect(prepareAttachment(file)).rejects.toThrow()
})

it('only constructs inline previews for image data, never arbitrary attachment URLs', () => {
  expect(attachmentImage({ name: 'a.png', media_type: 'image/png', data: 'aGVsbG8=' })).toBe('data:image/png;base64,aGVsbG8=')
  expect(attachmentImage({ name: 'a.png', media_type: 'image/png', data: 'https://example.invalid' })).toBeUndefined()
  expect(attachmentImage({ name: 'a.html', media_type: 'text/plain', data: '<script>bad()</script>' })).toBeUndefined()
})

it('detects Markdown vs plain text for pasted long text', () => {
  expect(looksLikeMarkdown('# 标题\n\n正文内容')).toBe(true)
  expect(looksLikeMarkdown('示例：\n```go\nfmt.Println("ok")\n```')).toBe(true)
  expect(looksLikeMarkdown('| A | B |\n| --- | --- |\n| 1 | 2 |')).toBe(true)
  expect(looksLikeMarkdown('- **重点一**\n- **重点二**')).toBe(true)
  expect(looksLikeMarkdown('1. 第一段普通文字\n2. 第二段普通文字')).toBe(false)
  expect(looksLikeMarkdown('2026-12-22 INFO server started on :8081')).toBe(false)
})

it('packages pasted long text into .md/.txt attachments, splits 8001-12000 runes, and enforces limits', () => {
  const plain = '日志内容'.repeat(1100) // 4400 runes
  const first = preparePastedTextAttachments(plain, [])
  expect(first).toEqual([{ name: 'pasted-text-1.txt', media_type: 'text/plain', data: plain }])

  const markdown = '# 总结\n\n' + '内容'.repeat(2100) // 4206 runes
  const second = preparePastedTextAttachments(markdown, first)
  expect(second).toEqual([{ name: 'pasted-text-1.md', media_type: 'text/plain', data: markdown }])

  const repeatPlain = '补充'.repeat(2100)
  const collided = preparePastedTextAttachments(repeatPlain, first)
  expect(collided[0]?.name).toBe('pasted-text-2.txt')

  const tenThousand = ('# 章节\n' + '文'.repeat(995) + '\n').repeat(10) // 10010 runes
  const split = preparePastedTextAttachments(tenThousand, [])
  expect(split).toHaveLength(2)
  expect(split.map(item => item.name)).toEqual(['pasted-text-1-part1.md', 'pasted-text-1-part2.md'])
  expect(split.map(item => item.data).join('')).toBe(tenThousand)
  for (const item of split) expect([...item.data].length).toBeLessThanOrEqual(8000)

  expect(() => preparePastedTextAttachments('超'.repeat(12001), [])).toThrow('本次文字附件合计最多 12000 字。')
  expect(() => preparePastedTextAttachments('正常'.repeat(2100) + '\u0000', [])).toThrow('文字附件须为 UTF-8 文字或代码，每个最多 8000 字、64 KB。')

  const bridgeFile = createPastedTextFile('# 需求\r\n' + '字'.repeat(15000), ['pasted-text-1.md'])
  expect(bridgeFile.name).toBe('pasted-text-2.md')
  expect(bridgeFile.type).toBe('text/markdown')
})
