import { createHash } from 'node:crypto'
import { constants } from 'node:fs'
import { lstat, mkdir, open, readdir } from 'node:fs/promises'
import path from 'node:path'
import { pathToFileURL } from 'node:url'

const maxAssetBytes = 25 * 1024 * 1024
const maxJpegBytes = 4 * 1024 * 1024
const maxTotalBytes = 256 * 1024 * 1024
const maxFiles = 20_000
const imageID = /^[a-f0-9]{20}\.jpg$/
const assetTypes = new Set(['.js', '.mjs', '.css', '.jpg', '.jpeg', '.png', '.webp', '.avif', '.gif', '.svg', '.ico', '.woff', '.woff2', '.ttf', '.otf', '.wasm'])
const reservedNames = new Set(['.git', '.private', '.vite', 'node_modules', 'functions', '_worker.js', '_routes.json'])
const baseHeaders = '/*\n  Access-Control-Allow-Origin: *\n  Timing-Allow-Origin: *\n  Cache-Control: public, max-age=0, must-revalidate\n  X-Robots-Tag: noindex\n'
const hashedAssetName = /-[A-Za-z0-9_-]{8}\.[A-Za-z0-9]+$/
const safeHeaderPath = /^[A-Za-z0-9_./-]+$/
const notFound = Buffer.from('<!doctype html>\n<html lang="en"><head><meta charset="utf-8"><meta name="robots" content="noindex"><title>404 Not Found</title></head><body><h1>404 Not Found</h1><p>This static resource is unavailable.</p></body></html>\n')

function need(condition, message) {
  if (!condition) throw new Error(message)
}

function staticHeaders(assetNames) {
  // Pages 最多 100 条规则；只列实际构建哈希文件，未知路径与画作保持保守缓存。
  const cachedAssets = assetNames.filter(name => hashedAssetName.test(path.posix.basename(name))).sort()
  need(cachedAssets.length + 1 <= 100, 'CDN header rule limit exceeded')
  const lines = baseHeaders.trimEnd().split('\n')
  for (const name of cachedAssets) {
    const resourcePath = `/assets/${name}`
    need(safeHeaderPath.test(resourcePath), 'Unsafe CDN header path')
    // 同名响应头按规则顺序合并，先移除通用值，避免两个 max-age 相互冲突。
    lines.push('', resourcePath, '  ! Cache-Control', '  Cache-Control: public, max-age=604800, immutable')
  }
  need(lines.every(line => line.length <= 2000), 'CDN header line limit exceeded')
  return Buffer.from(`${lines.join('\n')}\n`)
}

const sha256 = data => createHash('sha256').update(data).digest('hex')

function inside(parent, child) {
  const relative = path.relative(parent, child)
  return relative === '' || (!path.isAbsolute(relative) && relative !== '..' && !relative.startsWith(`..${path.sep}`))
}

async function directoryChain(directory) {
  let current = path.resolve(directory)
  for (;;) {
    const info = await lstat(current)
    need(info.isDirectory() && !info.isSymbolicLink(), `Unsafe directory or symlink: ${current}`)
    const parent = path.dirname(current)
    if (parent === current) return
    current = parent
  }
}

function signature(info) {
  return [info.dev, info.ino, info.size, info.mtimeNs, info.ctimeNs].join(':')
}

async function readRegular(filename, limit) {
  await directoryChain(path.dirname(filename))
  const before = await lstat(filename, { bigint: true })
  need(before.isFile() && !before.isSymbolicLink(), `Unsafe file or symlink: ${filename}`)
  need(before.size <= BigInt(limit), `File exceeds size limit: ${filename}`)
  const handle = await open(filename, constants.O_RDONLY | (constants.O_NOFOLLOW ?? 0))
  try {
    const opened = await handle.stat({ bigint: true })
    need(opened.dev === before.dev && opened.ino === before.ino && opened.size === before.size && opened.mtimeNs === before.mtimeNs, 'File changed before reading')
    const data = await handle.readFile()
    const afterOpen = await handle.stat({ bigint: true })
    const after = await lstat(filename, { bigint: true })
    // Windows 的路径与句柄 ctime 含义不同，分别比较各自前后值。
    need(signature(before) === signature(after) && signature(opened) === signature(afterOpen)
      && BigInt(data.length) === before.size, `File changed during reading: ${filename}`)
    return data
  } finally {
    await handle.close()
  }
}

async function walkAssets(root, relative = '') {
  const directory = path.join(root, relative)
  await directoryChain(directory)
  const result = []
  for (const entry of (await readdir(directory, { withFileTypes: true })).sort((a, b) => a.name.localeCompare(b.name))) {
    need(!entry.isSymbolicLink() && !entry.name.startsWith('.') && !reservedNames.has(entry.name.toLowerCase()), `Unsafe asset entry: ${entry.name}`)
    const name = relative ? `${relative}/${entry.name}` : entry.name
    need(!name.includes('\\') && !name.includes(':') && name.split('/').every(part => part && part !== '..'), 'Unsafe asset path')
    if (entry.isDirectory()) result.push(...await walkAssets(root, name))
    else {
      need(entry.isFile() && assetTypes.has(path.extname(entry.name).toLowerCase()), `Unsupported public asset: ${name}`)
      result.push(name)
    }
  }
  return result
}

async function writeExclusive(filename, data) {
  await directoryChain(path.dirname(filename))
  const handle = await open(filename, constants.O_CREAT | constants.O_EXCL | constants.O_WRONLY | (constants.O_NOFOLLOW ?? 0), 0o644)
  try {
    await handle.writeFile(data)
    await handle.sync()
  } finally {
    await handle.close()
  }
  need((await readRegular(filename, maxAssetBytes)).equals(data), 'Exported file bytes differ')
}

/** 仅导出公开静态资源。输出必须为新目录；失败时保留已有或部分输出，不删除文件。
 * @param {{distDir?: string, appearanceDir?: string, outDir?: string}} options
 */
export async function exportStaticCdn(options = {}) {
  const cwd = process.cwd()
  const distDir = path.resolve(options.distDir ?? path.join(cwd, 'cdn-build'))
  const appearanceDir = path.resolve(options.appearanceDir ?? path.join(cwd, '../blog-server/assets/appearance'))
  const outDir = path.resolve(options.outDir ?? path.join(cwd, 'cdn-dist'))
  need(!inside(distDir, outDir) && !inside(appearanceDir, outDir)
    && !inside(outDir, distDir) && !inside(outDir, appearanceDir), 'Output overlaps an input directory')
  try {
    await lstat(outDir)
    throw new Error('Output already exists; preserve it and choose a new directory')
  } catch (error) {
    if (error.code !== 'ENOENT') throw error
  }
  await directoryChain(path.dirname(outDir))
  await directoryChain(distDir)
  await directoryChain(appearanceDir)
  const assetsDir = path.join(distDir, 'assets')
  const assetNames = await walkAssets(assetsDir)
  need(assetNames.length > 0, 'No built public assets found')
  const headers = staticHeaders(assetNames)
  const catalogPath = path.join(appearanceDir, 'catalog.json')
  const catalogBytes = await readRegular(catalogPath, 1024 * 1024)
  const catalog = JSON.parse(catalogBytes.toString('utf8'))
  need(Array.isArray(catalog) && catalog.length > 0 && catalog.length <= maxFiles, 'Invalid appearance catalog')
  need(catalog.every(name => typeof name === 'string' && imageID.test(name)), 'Invalid appearance catalog path')
  need(new Set(catalog).size === catalog.length, 'Duplicate appearance catalog ID')
  const entries = new Map()
  const sources = [{ filename: catalogPath, bytes: catalogBytes, limit: 1024 * 1024 }]
  let totalBytes = 0
  function add(name, bytes, kind) {
    need(!entries.has(name), 'Duplicate export path')
    totalBytes += bytes.length
    need(totalBytes <= maxTotalBytes && entries.size < maxFiles, 'Export exceeds local size or file limit')
    entries.set(name, { bytes, kind })
  }
  for (const name of assetNames) {
    const filename = path.join(assetsDir, ...name.split('/'))
    const bytes = await readRegular(filename, maxAssetBytes)
    sources.push({ filename, bytes, limit: maxAssetBytes })
    add(`assets/${name}`, bytes, 'asset')
  }
  for (const name of [...catalog].sort()) {
    const filename = path.join(appearanceDir, name)
    const bytes = await readRegular(filename, maxJpegBytes)
    need(bytes.length >= 3 && bytes[0] === 0xff && bytes[1] === 0xd8 && bytes[2] === 0xff, 'Invalid JPEG signature')
    need(`${sha256(bytes).slice(0, 20)}.jpg` === name, 'Appearance JPEG hash does not match its filename')
    sources.push({ filename, bytes, limit: maxJpegBytes })
    add(`appearance/${name}`, bytes, 'appearance')
  }
  add('_headers', headers, 'control')
  add('404.html', notFound, 'control')
  async function unchangedSources() {
    for (const source of sources) need((await readRegular(source.filename, source.limit)).equals(source.bytes), 'Input changed during export')
  }
  await unchangedSources()
  await mkdir(outDir, { mode: 0o755 })
  for (const [name, entry] of entries) {
    const filename = path.join(outDir, ...name.split('/'))
    need(inside(outDir, filename), 'Output path escapes export directory')
    await mkdir(path.dirname(filename), { recursive: true, mode: 0o755 })
    await writeExclusive(filename, entry.bytes)
  }
  await unchangedSources()
  return {
    schema: 1, fileCount: entries.size, assetFiles: assetNames.length, appearanceFiles: catalog.length,
    expandedBytes: totalBytes, catalogSha256: sha256(catalogBytes),
    files: Object.fromEntries([...entries].sort(([a], [b]) => a.localeCompare(b)).map(([name, entry]) =>
      [name, { bytes: entry.bytes.length, sha256: sha256(entry.bytes), kind: entry.kind }])),
    platformHeadersVerified: false, platform404Verified: false,
  }
}

async function cli() {
  const args = process.argv.slice(2)
  need(args.length === 0 || (args.length === 2 && args[0] === '--out-dir'), 'Usage: node scripts/export-static-cdn.mjs [--out-dir new-relative-directory]')
  const directory = args[1] ?? 'cdn-dist'
  need(!path.isAbsolute(directory) && !directory.split(/[\\/]/).includes('..') && !directory.includes(':'), 'CLI output must stay in the current project directory')
  const outDir = path.resolve(directory)
  need(outDir !== process.cwd() && inside(process.cwd(), outDir), 'Unsafe CLI output directory')
  const manifest = await exportStaticCdn({ outDir })
  console.log(JSON.stringify({ status: 'LOCAL_CDN_STATIC_EXPORT_COMPLETED', outputDirectory: path.relative(process.cwd(), outDir),
    fileCount: manifest.fileCount, assetFiles: manifest.assetFiles, appearanceFiles: manifest.appearanceFiles,
    expandedBytes: manifest.expandedBytes, manifestSha256: sha256(Buffer.from(JSON.stringify(manifest))) }))
}

if (process.argv[1] && pathToFileURL(path.resolve(process.argv[1])).href === import.meta.url) {
  cli().catch(error => { console.error(error.message); process.exitCode = 1 })
}
