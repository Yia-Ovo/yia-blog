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

function headerRules(policy: string) {
  const rules: { path: string, directives: string[] }[] = []
  for (const line of policy.split('\n').filter(line => line.trim())) {
    if (!line.startsWith(' ')) rules.push({ path: line, directives: [] })
    else rules.at(-1)!.directives.push(line.trim())
  }
  return rules
}

// 按 Pages 文档中的顺序、合并和 detach 语义核对配置；不代替平台验收。
function headersFor(policy: string, resource: string) {
  const headers = new Map<string, string>()
  for (const rule of headerRules(policy)) {
    if (rule.path !== '/*' && rule.path !== resource) continue
    for (const directive of rule.directives) {
      if (directive.startsWith('! ')) headers.delete(directive.slice(2).toLowerCase())
      else {
        const colon = directive.indexOf(':')
        const key = directive.slice(0, colon).toLowerCase()
        const value = directive.slice(colon + 1).trim()
        headers.set(key, headers.has(key) ? `${headers.get(key)}, ${value}` : value)
      }
    }
  }
  return headers
}

async function addAsset(value: Awaited<ReturnType<typeof fixture>>, name: string, bytes = Buffer.from('export default "Public hash fixture"')) {
  await mkdir(path.dirname(path.join(value.distDir, 'assets', name)), { recursive: true })
  await writeFile(path.join(value.distDir, 'assets', name), bytes)
  value.assets.set(name, bytes)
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

it('caches only exported hash assets for seven days without merging conflicting cache directives', async () => {
  const value = await fixture()
  const cached = ['app-ABCDEFGH.js', 'chunks/lazy-Zyx_12-3.js']
  for (const name of cached) await addAsset(value, name)
  await addAsset(value, 'app-ABCDEFGHI.js')
  const result = await exportStaticCdn(value)
  const policy = await readFile(path.join(value.outDir, '_headers'), 'utf8')
  expect(headerRules(policy).map(rule => rule.path)).toEqual(['/*', ...cached.map(name => `/assets/${name}`)])
  for (const name of cached) {
    const headers = headersFor(policy, `/assets/${name}`)
    expect(headers.get('cache-control')).toBe('public, max-age=604800, immutable')
    expect(headers.get('access-control-allow-origin')).toBe('*')
    expect(headers.get('timing-allow-origin')).toBe('*')
    expect(headers.get('x-robots-tag')).toBe('noindex')
    expect(await readFile(path.join(value.outDir, 'assets', name))).toEqual(value.assets.get(name))
  }
  for (const resource of [
    '/assets/app.js', '/assets/app-ABCDEFGHI.js', '/assets/not-exported-ABCDEFGH.js',
    ...[...value.pictures.keys()].map(name => `/appearance/${name}`), '/appearance/missing.jpg', '/404.html',
  ]) {
    expect(headersFor(policy, resource).get('cache-control')).toBe('public, max-age=0, must-revalidate')
  }
  expect(policy).not.toContain('/assets/*')
  expect(policy).not.toContain('/appearance/*')
  expect(result.platformHeadersVerified).toBe(false)
  expect(result.platform404Verified).toBe(false)
})

it('exports hashed .mjs workers with their exact bytes and immutable cache policy', async () => {
  const value = await fixture()
  const name = 'pdf.worker.min-CIqJB0yW.mjs'
  const bytes = Buffer.from('export const workerVersion = "public-module-worker"')
  await addAsset(value, name, bytes)
  const result = await exportStaticCdn(value)
  expect(await readFile(path.join(value.outDir, 'assets', name))).toEqual(bytes)
  expect(result.files[`assets/${name}`]).toEqual({ bytes: bytes.length, sha256: digest(bytes), kind: 'asset' })
  const policy = await readFile(path.join(value.outDir, '_headers'), 'utf8')
  expect(headersFor(policy, `/assets/${name}`).get('cache-control')).toBe('public, max-age=604800, immutable')
  expect(headersFor(policy, '/assets/missing-module-ABCDEFGH.mjs').get('cache-control')).toBe('public, max-age=0, must-revalidate')
  expect(result.platformHeadersVerified).toBe(false)
  expect(result.platform404Verified).toBe(false)
})

it('applies the existing public asset size budget to .mjs workers', async () => {
  const value = await fixture()
  const name = 'pdf.worker.min-ABCDEFGH.mjs'
  await addAsset(value, name)
  await truncate(path.join(value.distDir, 'assets', name), 25 * 1024 * 1024 + 1)
  await expect(exportStaticCdn(value)).rejects.toThrow('size limit')
  await expect(lstat(value.outDir)).rejects.toMatchObject({ code: 'ENOENT' })
})

it.each(['_worker.js', '_routes.json'])('still rejects reserved asset %s alongside a public .mjs module', async name => {
  const value = await fixture()
  await addAsset(value, 'pdf.worker.min-CIqJB0yW.mjs')
  await addAsset(value, name)
  await expect(exportStaticCdn(value)).rejects.toThrow('Unsafe asset entry')
  await expect(lstat(value.outDir)).rejects.toMatchObject({ code: 'ENOENT' })
})

it.each([99, 100])('enforces the 100-rule budget before creating output with %s hash assets', async count => {
  const value = await fixture()
  for (let index = 0; index < count; index++) await addAsset(value, `chunk${index}-ABCDEFGH.js`)
  if (count === 100) {
    await expect(exportStaticCdn(value)).rejects.toThrow('header rule limit')
    await expect(lstat(value.outDir)).rejects.toMatchObject({ code: 'ENOENT' })
  } else {
    await exportStaticCdn(value)
    const policy = await readFile(path.join(value.outDir, '_headers'), 'utf8')
    expect(headerRules(policy)).toHaveLength(100)
  }
})

it.each(['unsafe folder', '资源目录'])('rejects unsafe hash-rule directory %s before creating output', async directory => {
  const value = await fixture()
  await addAsset(value, `${directory}/app-ABCDEFGH.js`)
  await expect(exportStaticCdn(value)).rejects.toThrow('Unsafe CDN header path')
  await expect(lstat(value.outDir)).rejects.toMatchObject({ code: 'ENOENT' })
})

it('rejects a header path exceeding the 2000-character line budget before creating output', async () => {
  const value = await fixture()
  const directories = Array.from({ length: 10 }, (_, index) => `level${index}-${'x'.repeat(200)}`)
  await addAsset(value, `${directories.join('/')}/app-ABCDEFGH.js`)
  await expect(exportStaticCdn(value)).rejects.toThrow('header line limit')
  await expect(lstat(value.outDir)).rejects.toMatchObject({ code: 'ENOENT' })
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
