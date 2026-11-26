import { expect, it } from 'vitest'
import { attachmentImage, prepareAttachment } from '../src/lib/aiAttachments'

it('reads UTF-8 code including Chinese and rejects binary or unsupported files', async () => {
  expect(await prepareAttachment(new File(['package main\n// 面试项目'], 'main.go'))).toEqual({ name: 'main.go', media_type: 'text/plain', data: 'package main\n// 面试项目' })
  for (const file of [new File(['%PDF'], 'resume.pdf'), new File(['a\0b'], 'a.go'), new File([new Uint8Array([0xff])], 'a.txt'), new File(['字'.repeat(8001)], 'a.md')]) await expect(prepareAttachment(file)).rejects.toThrow()
})

it('only constructs inline previews for image data, never arbitrary attachment URLs', () => {
  expect(attachmentImage({ name: 'a.png', media_type: 'image/png', data: 'aGVsbG8=' })).toBe('data:image/png;base64,aGVsbG8=')
  expect(attachmentImage({ name: 'a.png', media_type: 'image/png', data: 'https://example.invalid' })).toBeUndefined()
  expect(attachmentImage({ name: 'a.html', media_type: 'text/plain', data: '<script>bad()</script>' })).toBeUndefined()
})
