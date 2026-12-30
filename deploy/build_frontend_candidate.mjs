import { createHash } from 'node:crypto'
import { execFileSync } from 'node:child_process'
import { lstat, mkdir, readFile, readdir, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

const producer = fileURLToPath(import.meta.url)
const repository = path.resolve(path.dirname(producer), '..')
const frontend = path.join(repository, 'blog-web')
const sha = value => createHash('sha256').update(value).digest('hex')
const need = (value, message) => { if (!value) throw new Error(message) }
const args = process.argv.slice(2)
need(args.length === 4 && args[0] === '--output-dir' && args[2] === '--public-cdn-origin',
  'Usage: node deploy/build_frontend_candidate.mjs --output-dir new-directory --public-cdn-origin verified-project-origin')
const output = path.resolve(args[1])
const cdnOrigin = args[3]
need(/^https:\/\/(?:[a-f0-9]{8}\.)?yia-static-pilot\.pages\.dev$/.test(cdnOrigin), 'Invalid public CDN build origin')
const configuration = { base: './', VITE_API_BASE_URL: '/api/blog/v1', VITE_PUBLIC_CDN_ORIGIN: cdnOrigin }
const inside = (parent, child) => child === parent || child.startsWith(parent + path.sep)
need(!inside(frontend, output) && !inside(output, frontend)
  && !inside(path.join(repository, 'blog-server/assets/appearance'), output), 'Output overlaps a build input')

async function regular(filename, limit = 25 << 20) {
  const absolute = path.resolve(filename)
  for (let current = path.dirname(absolute); ; current = path.dirname(current)) {
    const info = await lstat(current)
    need(info.isDirectory() && !info.isSymbolicLink(), 'Input parent must be a regular directory')
    if (path.dirname(current) === current) break
  }
  const before = await lstat(absolute)
  need(before.isFile() && !before.isSymbolicLink() && before.size <= limit, 'Input must be a bounded regular file')
  const body = await readFile(absolute)
  const after = await lstat(absolute)
  need(before.dev === after.dev && before.ino === after.ino && before.size === after.size
    && before.mtimeMs === after.mtimeMs && before.ctimeMs === after.ctimeMs && body.length === before.size,
    'Input changed while reading')
  return body
}

async function filesUnder(directory) {
  const info = await lstat(directory)
  need(info.isDirectory() && !info.isSymbolicLink(), 'Source directory link rejected')
  const names = []
  for (const item of (await readdir(directory, { withFileTypes: true })).sort((a, b) => a.name.localeCompare(b.name))) {
    need(!item.isSymbolicLink() && !item.name.startsWith('.'), 'Source link or hidden input rejected')
    const filename = path.join(directory, item.name)
    if (item.isDirectory()) names.push(...await filesUnder(filename))
    else { need(item.isFile(), 'Special source input rejected'); names.push(filename) }
  }
  return names
}

async function sources() {
  const names = []
  for (const directory of ['src', 'tests', 'public']) names.push(...await filesUnder(path.join(frontend, directory)))
  for (const name of ['index.html', 'package.json', 'package-lock.json', 'tsconfig.json', 'vite.config.ts',
    'vitest.config.ts', 'scripts/export-static-cdn.mjs']) names.push(path.join(frontend, name))
  names.push(producer,
    ...['release_gate.py', 'release_common.py', 'release_evidence.py', 'release_assets.py']
      .map(name => path.join(repository, 'deploy', name)))
  const appearance = path.join(repository, 'blog-server/assets/appearance')
  const catalogPath = path.join(appearance, 'catalog.json')
  const catalog = JSON.parse((await regular(catalogPath, 1 << 20)).toString('utf8'))
  need(Array.isArray(catalog) && catalog.length > 0 && catalog.length <= 20000
    && new Set(catalog).size === catalog.length
    && catalog.every(name => typeof name === 'string' && /^[a-f0-9]{20}\.jpg$/.test(name)), 'Invalid public appearance catalog')
  names.push(catalogPath, ...catalog.map(name => path.join(appearance, name)))
  const result = {}
  for (const filename of [...new Set(names)].sort()) {
    const relative = path.relative(repository, filename).split(path.sep).join('/')
    need(relative && !relative.startsWith('../'), 'Source outside repository')
    result[relative] = sha(await regular(filename))
  }
  return result
}

async function npmCli() {
  const binaryDirectory = path.dirname(process.execPath)
  for (const filename of [path.join(binaryDirectory, 'node_modules/npm/bin/npm-cli.js'),
    path.resolve(binaryDirectory, '../lib/node_modules/npm/bin/npm-cli.js')]) {
    try { await regular(filename); return filename } catch {}
  }
  throw new Error('Cannot locate npm bundled with this Node runtime')
}

await regular(producer)
const sourceFiles = await sources()
const parent = await lstat(path.dirname(output))
need(parent.isDirectory() && !parent.isSymbolicLink(), 'Output parent must already exist')
await mkdir(output, { recursive: false })
const npm = await npmCli()
const env = { ...process.env, ...configuration }
delete env.base
const testPath = path.join(output, 'frontend-tests.json')
const buildDirectory = path.join(output, 'frontend')

async function command(label, arguments_) {
  console.log(JSON.stringify({ status: 'FRONTEND_CANDIDATE_CHECK_STARTED', check: label }))
  try {
    const stdout = execFileSync(process.execPath, [npm, ...arguments_], {
      // 全套单测实测已超过3分钟；单项15秒及失败门禁仍独立约束。
      cwd: frontend, env, encoding: 'utf8', timeout: label === 'frontend-tests' ? 300000 : 180000, maxBuffer: 16 << 20,
    })
    await writeFile(path.join(output, label + '.log'), stdout, { flag: 'wx' })
  } catch (error) {
    await writeFile(path.join(output, label + '-failed.log'), String(error.stdout || '') + String(error.stderr || ''), { flag: 'wx' })
    throw new Error(label + ' did not pass')
  }
  need(JSON.stringify(await sources()) === JSON.stringify(sourceFiles), 'Source changed during validation')
}

try {
  await command('frontend-tests', ['run', 'test', '--', '--maxWorkers=2', '--testTimeout=15000',
    '--reporter=json', '--outputFile=' + testPath])
  const testsRaw = await regular(testPath, 32 << 20)
  const tests = JSON.parse(testsRaw)
  need(tests.success === true && tests.numFailedTests === 0 && tests.numPassedTests > 0
    && Array.isArray(tests.testResults) && tests.testResults.length > 0
    && tests.testResults.every(item => item.status === 'passed'), 'Frontend test evidence did not pass')
  await command('frontend-build', ['run', 'build', '--', '--base=./', '--outDir=' + buildDirectory])
  const { exportStaticCdn } = await import(pathToFileURL(path.join(frontend, 'scripts/export-static-cdn.mjs')).href)
  const manifest = await exportStaticCdn({ distDir: buildDirectory,
    appearanceDir: path.join(repository, 'blog-server/assets/appearance'),
    outDir: path.join(output, 'cdn-upload') })
  const manifestRaw = Buffer.from(JSON.stringify(manifest, null, 2) + '\n')
  await writeFile(path.join(output, 'cdn-manifest.json'), manifestRaw, { flag: 'wx' })
  need(JSON.stringify(await sources()) === JSON.stringify(sourceFiles), 'Source changed while exporting candidate')
  const proof = {
    schema: 2, status: 'FRONTEND_CANDIDATE_BUILT', passed: true,
    configuration, source_root: repository, source_files: sourceFiles,
    producer_path: producer, producer_sha256: sha(await regular(producer)),
    test_result_path: testPath,
    frontend_tests: { sha256: sha(testsRaw), files: tests.testResults.length, passed: tests.numPassedTests, exit_code: 0 },
    typecheck_exit_code: 0, production_build_exit_code: 0,
    build_html_sha256: sha(await regular(path.join(buildDirectory, 'index.html'))),
    favicon_sha256: sha(await regular(path.join(buildDirectory, 'favicon.svg'))),
    cdn_manifest_sha256: sha(manifestRaw), node_version: process.version,
    source_method: 'CURRENT_SOURCE_HASHED_BEFORE_AND_AFTER_TEST_BUILD_EXPORT',
    browser_lazy_loading_verified: false, public_cdn_acceptance_passed: false, site_deployed: false,
  }
  await writeFile(path.join(output, 'build-proof.json'), JSON.stringify(proof, null, 2) + '\n', { flag: 'wx' })
  console.log(JSON.stringify({ status: proof.status, passed: true, source_files: Object.keys(sourceFiles).length,
    assets: manifest.assetFiles, frontend_tests: tests.numPassedTests, cdn_uploaded: false, site_deployed: false }))
} catch (error) {
  await writeFile(path.join(output, 'candidate-failed.json'), JSON.stringify({ status: 'FRONTEND_CANDIDATE_UNCONFIRMED',
    passed: false, reason: error.message, site_deployed: false }) + '\n', { flag: 'wx' })
  console.error(JSON.stringify({ status: 'FRONTEND_CANDIDATE_UNCONFIRMED', passed: false, reason: error.message }))
  process.exitCode = 1
}
