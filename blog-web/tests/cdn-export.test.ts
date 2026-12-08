// @vitest-environment node
import { createHash } from 'node:crypto'
import { execFile } from 'node:child_process'
import { lstat, mkdir, mkdtemp, readFile, readdir, rename, rm, symlink, truncate, writeFile } from 'node:fs/promises'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { promisify } from 'node:util'
import { fileURLToPath } from 'node:url'
import { afterEach, expect, it } from 'vitest'
import { exportStaticCdn } from '../scripts/export-static-cdn.mjs'

const script = fileURLToPath(new URL('../scripts/export-static-cdn.mjs', import.meta.url))
const temporary: string[] = []
const digest = (bytes: Buffer) => createHash('sha256').update(bytes).digest('hex')
const jpeg = (label: string) => Buffer.concat([Buffer.from([0xff, 0xd8, 0xff, 0xe0]), Buffer.from(label), Buffer.from([0xff, 0xd9])])

afterEach(async () => {
  for (const directory of temporary.splice(0)) {
    // 只清理本测试通过mkdtemp创建且仍在系统临时目录内的独立目录。
    expect(path.dirname(path.resolve(directory))).toBe(path.resolve(tmpdir()))
    expect(path.basename(directory)).toMatch(/^yia-cdn-export-/)
    expect((await lstat(directory)).isSymbolicLink()).toBe(false)
    await rm(directory, { recursive: true, force: true })
  }
})

async function fixture() {
  const directory = await mkdtemp(path.join(tmpdir(), 'yia-cdn-export-'))
  temporary.push(directory)
  const distDir = path.join(directory, 'web/dist')
  const appearanceDir = path.join(directory, 'blog-server/assets/appearance')
  const outDir = path.join(directory, 'export')
  await mkdir(path.join(distDir, 'assets/chunks'), { recursive: true })
  await mkdir(appearanceDir, { recursive: true })
  const assets = new Map([
    ['app.js', Buffer.from('import "./chunks/lazy.js"; export const demo = "公开字节"')],
    ['app.css', Buffer.from('body { color: #123456 }')],
    ['chunks/lazy.js', Buffer.from('export default "Lazy fixture"')],
  ])
  for (const [name, bytes] of assets) await writeFile(path.join(distDir, 'assets', name), bytes)
  const pictures = new Map([jpeg('first public original'), jpeg('second public original')].map(bytes => [`${digest(bytes).slice(0, 20)}.jpg`, bytes] as const))
  for (const [name, bytes] of pictures) await writeFile(path.join(appearanceDir, name), bytes)
  await writeFile(path.join(appearanceDir, 'catalog.json'), JSON.stringify([...pictures.keys()]))
  return { directory, distDir, appearanceDir, outDir, assets, pictures }
}

async function outputFiles(directory: string, prefix = ''): Promise<string[]> {
  const result: string[] = []
  for (const entry of await readdir(directory, { withFileTypes: true })) {
    const name = prefix ? `${prefix}/${entry.name}` : entry.name
    if (entry.isDirectory()) result.push(...await outputFiles(path.join(directory, entry.name), name))
    else result.push(name)
  }
  return result.sort()
}

it('exports the exact public dependency set and original bytes, with metadata outside the upload tree', async () => {
  const value = await fixture()
  await writeFile(path.join(value.distDir, 'index.html'), 'Main application must stay on the original site')
  await writeFile(path.join(value.distDir, 'favicon.svg'), '<svg />')
  await mkdir(path.join(value.distDir, '.vite'))
  await writeFile(path.join(value.distDir, '.vite/manifest.json'), '{"local":true}')
  await mkdir(path.join(value.distDir, 'functions'))
  await writeFile(path.join(value.distDir, 'functions/private.js'), 'Not a public asset')
  await writeFile(path.join(value.appearanceDir, 'private.json'), 'Not in the public catalog')
  const result = await exportStaticCdn(value)
  const expected = ['404.html', '_headers', ...[...value.assets.keys()].map(name => `assets/${name}`),
    ...[...value.pictures.keys()].map(name => `appearance/${name}`)].sort()
  expect(await outputFiles(value.outDir)).toEqual(expected)
  expect(Object.keys(result.files).sort()).toEqual(expected)
  expect(result.fileCount).toBe(7)
  expect(result.assetFiles).toBe(3)
  expect(result.appearanceFiles).toBe(2)
  for (const [name, bytes] of [
    ...[...value.assets].map(([name, bytes]) => [`assets/${name}`, bytes] as const),
    ...[...value.pictures].map(([name, bytes]) => [`appearance/${name}`, bytes] as const),
  ]) {
    expect(await readFile(path.join(value.outDir, name))).toEqual(bytes)
    expect(result.files[name]).toMatchObject({ bytes: bytes.length, sha256: digest(bytes) })
  }
  const policy = await readFile(path.join(value.outDir, '_headers'), 'utf8')
  expect(policy).toContain('Access-Control-Allow-Origin: *')
  expect(policy).toContain('Timing-Allow-Origin: *')
  expect(policy).toContain('Cache-Control: public, max-age=0, must-revalidate')
  expect(policy).toContain('X-Robots-Tag: noindex')
  expect(policy).not.toMatch(/Content-(?:Type|Encoding):/i)
  expect(await readFile(path.join(value.outDir, '404.html'), 'utf8')).toContain('404 Not Found')
  expect(result.platformHeadersVerified).toBe(false)
  expect(result.platform404Verified).toBe(false)
})

it.each(['../outside.jpg', '..\\outside.jpg', '/outside.jpg'])('rejects catalog traversal %s before creating output', async invalid => {
  const value = await fixture()
  await writeFile(path.join(value.appearanceDir, 'catalog.json'), JSON.stringify([invalid]))
  await expect(exportStaticCdn(value)).rejects.toThrow('catalog path')
  await expect(lstat(value.outDir)).rejects.toMatchObject({ code: 'ENOENT' })
})

it('rejects duplicate catalog members', async () => {
  const value = await fixture()
  const name = [...value.pictures.keys()][0]!
  await writeFile(path.join(value.appearanceDir, 'catalog.json'), JSON.stringify([name, name]))
  await expect(exportStaticCdn(value)).rejects.toThrow('Duplicate')
})

it('rejects a modified JPEG even when its catalog filename was previously valid', async () => {
  const value = await fixture()
  const [name, bytes] = [...value.pictures][0]!
  await writeFile(path.join(value.appearanceDir, name), Buffer.concat([bytes, Buffer.from('changed')]))
  await expect(exportStaticCdn(value)).rejects.toThrow('hash does not match')
})

it('rejects non-JPEG bytes even with a matching content-hash filename', async () => {
  const value = await fixture()
  const bytes = Buffer.from('not an image')
  const name = `${digest(bytes).slice(0, 20)}.jpg`
  await writeFile(path.join(value.appearanceDir, name), bytes)
  await writeFile(path.join(value.appearanceDir, 'catalog.json'), JSON.stringify([name]))
  await expect(exportStaticCdn(value)).rejects.toThrow('JPEG signature')
})

it('rejects oversized JPEGs without reading or exporting their full body', async () => {
  const value = await fixture()
  await truncate(path.join(value.appearanceDir, [...value.pictures.keys()][0]!), 4 * 1024 * 1024 + 1)
  await expect(exportStaticCdn(value)).rejects.toThrow('size limit')
  await expect(lstat(value.outDir)).rejects.toMatchObject({ code: 'ENOENT' })
})

it.each(['asset root', 'nested asset directory'])('rejects a symlink/junction in the %s', async kind => {
  const value = await fixture()
  const assetsDir = path.join(value.distDir, 'assets')
  if (kind === 'asset root') {
    const original = path.join(value.directory, 'original-assets')
    await rename(assetsDir, original)
    await symlink(original, assetsDir, process.platform === 'win32' ? 'junction' : 'dir')
  } else {
    const outside = path.join(value.directory, 'outside')
    await mkdir(outside)
    await writeFile(path.join(outside, 'leak.js'), 'must never be exported')
    await symlink(outside, path.join(assetsDir, 'leak'), process.platform === 'win32' ? 'junction' : 'dir')
  }
  await expect(exportStaticCdn(value)).rejects.toThrow(/symlink|Unsafe asset/)
  await expect(lstat(value.outDir)).rejects.toMatchObject({ code: 'ENOENT' })
})

it('preserves every byte of an existing output directory', async () => {
  const value = await fixture()
  await mkdir(value.outDir)
  const sentinel = Buffer.from('existing release must remain unchanged')
  await writeFile(path.join(value.outDir, 'keep.txt'), sentinel)
  await expect(exportStaticCdn(value)).rejects.toThrow('Output already exists')
  expect(await outputFiles(value.outDir)).toEqual(['keep.txt'])
  expect(await readFile(path.join(value.outDir, 'keep.txt'))).toEqual(sentinel)
})

it('rejects an output nested in an input directory', async () => {
  const value = await fixture()
  await expect(exportStaticCdn({ ...value, outDir: path.join(value.distDir, 'new-export') })).rejects.toThrow('overlaps')
})

it('rejects a CLI out-dir that escapes the project before touching files', async () => {
  const value = await fixture()
  await expect(promisify(execFile)(process.execPath, [script, '--out-dir', '../escape'], { cwd: path.dirname(value.distDir) }))
    .rejects.toMatchObject({ stderr: expect.stringContaining('must stay') })
  await expect(lstat(path.join(value.directory, 'escape'))).rejects.toMatchObject({ code: 'ENOENT' })
})
