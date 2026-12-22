import { createHash } from 'node:crypto'
import { createRequire } from 'node:module'
import { lstat, mkdir, readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { performance as clock } from 'node:perf_hooks'

export const SITE = 'https://sryia.cn'
const VIEWPORTS = [{ width: 390, height: 844 }, { width: 1366, height: 900 }]
const HASH = /^[a-f0-9]{64}$/
const PINNED = /^https:\/\/[a-f0-9]{8}\.yia-static-pilot\.pages\.dev$/
const JS_MIME = new Set(['application/javascript', 'text/javascript', 'application/ecmascript', 'text/ecmascript', 'application/x-javascript'])
const MIME = { '.js': JS_MIME, '.mjs': JS_MIME, '.css': new Set(['text/css']) }
const API_PUBLIC = /^\/api\/blog\/v1\/(?:weather\/current|quote\/daily|article\/listArticle|category\/listCategory|appearance\/today|appearance\/images\/[a-f0-9]{20}\.jpg|traffic\/summary)$/
const need = (condition, code) => { if (!condition) { const error = new Error(code); error.code = code; throw error } }
export const sha256 = body => createHash('sha256').update(body).digest('hex')
const finite = value => typeof value === 'number' && Number.isFinite(value) && value >= 0
export function median(values) {
  const sorted = values.filter(finite).sort((a, b) => a - b), middle = Math.floor(sorted.length / 2)
  return !sorted.length ? null : sorted.length % 2 ? sorted[middle] : (sorted[middle - 1] + sorted[middle]) / 2
}

export function parseOptions(argv) {
  const flags = new Map(), names = new Set(['--entry-dir', '--output-dir', '--pairs', '--playwright-module', '--browser-executable', '--max-fcp-ms', '--max-lcp-ms'])
  for (let index = 0; index < argv.length; index += 2) {
    need(names.has(argv[index]) && !flags.has(argv[index]) && typeof argv[index + 1] === 'string'
      && argv[index + 1] !== '' && !argv[index + 1].startsWith('--') && !argv[index + 1].includes('\0'), 'INVALID_OR_DUPLICATE_OPTION')
    flags.set(argv[index], argv[index + 1])
  }
  need(flags.has('--entry-dir') && flags.has('--output-dir'), 'ENTRY_AND_NEW_OUTPUT_REQUIRED')
  const pairs = Number(flags.get('--pairs') ?? 3)
  need(Number.isInteger(pairs) && pairs >= 1 && pairs <= 3, 'PAIRS_MUST_BE_1_TO_3')
  const maxFcpMs = flags.has('--max-fcp-ms') ? Number(flags.get('--max-fcp-ms')) : undefined
  const maxLcpMs = flags.has('--max-lcp-ms') ? Number(flags.get('--max-lcp-ms')) : undefined
  validateBudgets({ maxFcpMs, maxLcpMs })
  for (const flag of ['--playwright-module', '--browser-executable']) if (flags.has(flag)) need(path.isAbsolute(flags.get(flag)), 'RUNTIME_PATH_MUST_BE_ABSOLUTE')
  return { entryDir: path.resolve(flags.get('--entry-dir')), outputDir: path.resolve(flags.get('--output-dir')), pairs,
    playwrightModule: flags.get('--playwright-module'), browserExecutable: flags.get('--browser-executable'), maxFcpMs, maxLcpMs }
}

function validateBudgets(options) {
  const fcp = options.maxFcpMs !== undefined, lcp = options.maxLcpMs !== undefined
  need(fcp === lcp, 'BOTH_PERFORMANCE_LIMITS_REQUIRED')
  if (fcp) need(finite(options.maxFcpMs) && finite(options.maxLcpMs), 'PERFORMANCE_LIMITS_MUST_BE_FINITE_NONNEGATIVE')
  return fcp
}

function safeAssetPath(value) {
  return typeof value === 'string' && /^assets\/[A-Za-z0-9_./-]+$/.test(value)
    && value.split('/').every(part => part && part !== '.' && part !== '..' && !part.startsWith('.'))
}

function htmlRefs(html) {
  const refs = [], source = html.replace(/<!--[\s\S]*?-->/g, '')
  for (const match of source.matchAll(/<script\b([^>]*)>[\s\S]*?<\/script\s*>|<link\b([^>]*)\/?\s*>/gi)) {
    const tag = match[1] !== undefined ? 'script' : 'link', attrs = new Map()
    for (const item of (match[1] ?? match[2]).matchAll(/([^\s=/>]+)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>`]+)))?/g)) {
      const key = item[1].toLowerCase(); need(!attrs.has(key), 'DUPLICATE_HTML_ATTRIBUTE'); attrs.set(key, item[2] ?? item[3] ?? item[4] ?? '')
    }
    const attribute = tag === 'script' && attrs.get('type') === 'module' ? 'src'
      : tag === 'link' && ['stylesheet', 'modulepreload'].includes(attrs.get('rel')) ? 'href' : null
    if (attribute) refs.push({ tag, attribute, url: attrs.get(attribute) ?? '' })
  }
  return refs
}

export function validateEntry(receipt, html) {
  need(receipt && receipt.schema === 1 && receipt.status === 'RELEASE_GATE_ENTRY_VERIFIED' && receipt.passed === true
    && PINNED.test(receipt.cdn_origin) && HASH.test(receipt.output_html_sha256), 'VERIFIED_GATE_ENTRY_REQUIRED')
  need(sha256(html) === receipt.output_html_sha256, 'ENTRY_HTML_SHA_MISMATCH')
  for (const key of ['source_html_sha256', 'manifest_sha256', 'cdn_acceptance_sha256', 'gate_sha256', 'build_proof_sha256', 'test_result_sha256']) need(HASH.test(receipt[key]), 'ENTRY_INPUT_SHA_REQUIRED')
  need(Array.isArray(receipt.asset_refs) && receipt.asset_refs.length >= 2 && receipt.asset_files && typeof receipt.asset_files === 'object', 'ENTRY_RESOURCE_BINDINGS_REQUIRED')
  const assets = {}
  for (const [name, item] of Object.entries(receipt.asset_files)) {
    need(safeAssetPath(name) && item && HASH.test(item.sha256) && Number.isInteger(item.bytes) && item.bytes >= 0 && item.bytes <= (25 << 20), 'INVALID_ASSET_BINDING')
    assets[name] = { sha256: item.sha256, bytes: item.bytes }
  }
  const refs = receipt.asset_refs.map(item => {
    need(item && safeAssetPath(item.path) && ['.js', '.mjs', '.css'].includes(path.posix.extname(item.path))
      && assets[item.path] && item.url === receipt.cdn_origin + '/' + item.path
      && item.sha256 === assets[item.path].sha256 && item.bytes === assets[item.path].bytes
      && (item.tag === 'script' && item.attribute === 'src' || item.tag === 'link' && item.attribute === 'href'), 'ENTRY_MIXED_OR_UNBOUND_ASSET')
    return { tag: item.tag, attribute: item.attribute, url: item.url }
  })
  need(refs.filter(item => item.tag === 'script').length === 1 && refs.some(item => item.tag === 'link' && item.url.endsWith('.css')), 'ENTRY_JS_AND_CSS_REQUIRED')
  const normalized = list => list.map(item => `${item.tag}|${item.attribute}|${item.url}`).sort()
  need(JSON.stringify(normalized(htmlRefs(Buffer.from(html).toString('utf8')))) === JSON.stringify(normalized(refs)), 'HTML_RESOURCE_REFS_MISMATCH')
  return { cdn_origin: receipt.cdn_origin, html_sha256: receipt.output_html_sha256, entry_urls: [...new Set(refs.map(item => item.url))], assets }
}

export function safeUrl(raw) {
  try { const value = new URL(raw); return value.protocol === 'blob:' ? `blob:${value.origin}`
    : value.protocol === 'data:' ? 'data:local-resource' : value.origin + value.pathname } catch { return 'invalid-url' }
}

export function isAllowedRequest(raw, method, headers, cdnOrigin, resourceType) {
  try {
    const value = new URL(raw)
    if (method !== 'GET' || value.username || value.password || Object.keys(headers ?? {}).some(key => /^(?:authorization|admin-authorization|proxy-authorization|cookie|x-api-key)$/i.test(key))) return false
    if (value.protocol === 'blob:') return value.origin === SITE && resourceType === 'Image'
    if (value.protocol === 'data:') return ['Image', 'Font'].includes(resourceType)
    if (value.protocol !== 'https:' || value.port && value.port !== '443') return false
    if (['Script', 'Stylesheet'].includes(resourceType) || /\.(?:m?js|css)$/.test(value.pathname)) return value.origin === cdnOrigin && safeAssetPath(value.pathname.slice(1)) && !value.search && !value.hash
    if (![SITE, cdnOrigin].includes(value.origin)) return false
    return !value.pathname.startsWith('/api/') || value.origin === SITE && API_PUBLIC.test(value.pathname)
  } catch { return false }
}

export function hasHttpCacheEvidence(resource) {
  return Boolean(resource.request_served_from_cache || resource.from_disk_cache || resource.actual_http_status === 304)
}

function validResource(item, expected) {
  try {
    const url = new URL(item.url), file = url.pathname.slice(1), binding = expected.assets[file], type = path.posix.extname(file)
    return url.origin === expected.cdn_origin && !url.search && !url.hash && binding && MIME[type]
      && item.http_status === 200 && item.body_sha256 === binding.sha256 && item.decoded_bytes === binding.bytes
      && MIME[type].has(String(item.headers?.content_type ?? '').split(';', 1)[0].trim().toLowerCase())
  } catch { return false }
}

function validHtmlResponse(row) {
  const headers = row.html_headers ?? {}, directives = new Map()
  for (const part of String(headers.cache_control ?? '').split(',')) {
    const [key, ...value] = part.trim().toLowerCase().split('=')
    if (key) { if (!directives.has(key)) directives.set(key, []); directives.get(key).push(value.join('=').trim()) }
  }
  const revalidated = ['no-cache', 'no-store'].some(key => directives.has(key) && directives.get(key).every(value => value === ''))
  return row.html_http_status === 200 && String(headers.content_type ?? '').split(';', 1)[0].trim().toLowerCase() === 'text/html'
    && revalidated && !directives.has('immutable') && ['max-age', 's-maxage'].every(key => (directives.get(key) ?? []).every(value => value === '0'))
}

export function assessMeasurements(rows, expected, options, facts = {}) {
  const configured = validateBudgets(options), pairs = options.pairs
  need(Number.isInteger(pairs) && pairs >= 1 && pairs <= 3, 'PAIRS_MUST_BE_1_TO_3')
  const keys = new Set(), valid = row => {
    if (!row || typeof row !== 'object') return false
    const viewport = VIEWPORTS.find(item => item.width === row.width)
    const key = `${row.width}/${row.pair}/${row.phase}`
    if (!viewport || row.height !== viewport.height || !Number.isInteger(row.pair) || row.pair < 1 || row.pair > pairs
      || !['first', 'refresh'].includes(row.phase) || keys.has(key)) return false
    keys.add(key)
    return row.status === 'measured' && row.html_sha256 === expected.html_sha256 && row.entry_refs_match === true && validHtmlResponse(row)
      && finite(row.fcp_ms) && finite(row.lcp?.start_time) && finite(row.navigation?.ttfb_ms)
      && Array.isArray(row.resource_checks) && row.resource_checks.length > 0 && row.resource_checks.every(item => validResource(item, expected))
      && expected.entry_urls.every(url => row.resource_checks.some(item => item.url === url))
  }
  const complete = Array.isArray(rows) && rows.length === pairs * 4 && rows.map(valid).every(Boolean) && keys.size === pairs * 4
  const errors = ['network_errors', 'runtime_errors', 'blocked_requests', 'collection_errors'].some(key => (facts[key] ?? []).length)
  const measurements_valid = Boolean(complete && !errors && facts.browser_closed === true && facts.inputs_unchanged === true && !facts.fatal)
  const refresh = rows.filter(row => row.phase === 'refresh')
  const cacheReuseVerified = Boolean(measurements_valid && refresh.length === pairs * 2
    && refresh.every(row => expected.entry_urls.every(url => row.resource_checks.some(item => item.url === url && hasHttpCacheEvidence(item)))))
  const summaries = VIEWPORTS.flatMap(viewport => ['first', 'refresh'].map(phase => {
    const selected = rows.filter(row => row.width === viewport.width && row.phase === phase && row.status === 'measured')
    return { width: viewport.width, phase, samples: selected.length, valid_fcp_samples: selected.filter(row => finite(row.fcp_ms)).length,
      valid_lcp_samples: selected.filter(row => finite(row.lcp?.start_time)).length,
      fcp_median_ms: median(selected.map(row => row.fcp_ms)), lcp_median_ms: median(selected.map(row => row.lcp?.start_time)) }
  }))
  const budget_assessed = configured && measurements_valid
  const budget_passed = budget_assessed ? summaries.filter(item => item.phase === 'first').every(item => item.fcp_median_ms <= options.maxFcpMs && item.lcp_median_ms <= options.maxLcpMs) : null
  const passed = measurements_valid && cacheReuseVerified && (!budget_assessed || budget_passed)
  return { status: !measurements_valid || !cacheReuseVerified ? 'LIVE_RELEASE_UNCONFIRMED' : budget_assessed && !budget_passed ? 'LIVE_RELEASE_BUDGET_EXCEEDED' : 'LIVE_RELEASE_VERIFIED',
    passed, measurements_valid, cacheReuseVerified, budget_assessed, budget_passed, summaries,
    budget_scope: 'first_per_viewport_median', performance_claim: budget_assessed ? 'explicit_limits_assessed'
      : configured ? 'not_assessed_invalid_measurements' : 'not_assessed_no_limits' }
}

async function regular(filename, limit = 4 << 20) {
  const absolute = path.resolve(filename)
  for (let current = absolute; ; current = path.dirname(current)) {
    const info = await lstat(current); need(!info.isSymbolicLink() && (current === absolute ? info.isFile() : info.isDirectory()), 'LOCAL_LINK_OR_INVALID_INPUT')
    if (path.dirname(current) === current) break
  }
  const before = await lstat(absolute); need(before.size <= limit && before.nlink === 1, 'LOCAL_INPUT_SIZE_OR_HARDLINK')
  const body = await readFile(absolute), after = await lstat(absolute)
  need(before.dev === after.dev && before.ino === after.ino && before.size === after.size && before.mtimeMs === after.mtimeMs && before.ctimeMs === after.ctimeMs, 'LOCAL_INPUT_CHANGED')
  return body
}

export async function runLive(options) {
  const htmlFile = path.join(options.entryDir, 'index.html'), receiptFile = path.join(options.entryDir, 'entry-receipt.json')
  const html = await regular(htmlFile, 1 << 20), receiptRaw = await regular(receiptFile), receipt = JSON.parse(receiptRaw), expected = validateEntry(receipt, html)
  need(options.outputDir !== options.entryDir && !options.outputDir.startsWith(options.entryDir + path.sep) && !options.entryDir.startsWith(options.outputDir + path.sep), 'OUTPUT_OVERLAPS_INPUT')
  for (let current = path.dirname(options.outputDir); ; current = path.dirname(current)) {
    const parent = await lstat(current); need(parent.isDirectory() && !parent.isSymbolicLink(), 'OUTPUT_PARENT_REQUIRED')
    if (path.dirname(current) === current) break
  }
  await mkdir(options.outputDir, { recursive: false })
  const rows = [], facts = { blocked_requests: [], network_errors: [], runtime_errors: [], collection_errors: [], browser_closed: false, inputs_unchanged: false, fatal: null }
  const started = clock.now(), deadline = started + options.pairs * 120000 + 30000
  let browser, browserStarted = false
  try {
    const require = createRequire(import.meta.url), { chromium } = require(options.playwrightModule ?? 'playwright')
    browser = await chromium.launch({ headless: true, args: ['--disable-background-networking'], ...(options.browserExecutable ? { executablePath: options.browserExecutable } : {}) }); browserStarted = true
    for (const viewport of VIEWPORTS) for (let pair = 1; pair <= options.pairs; pair++) {
      const context = await browser.newContext({ viewport, locale: 'zh-CN', serviceWorkers: 'block' }), requests = new Map(), pending = new Set()
      let cdp, phase = 'setup'
      const item = id => { if (!requests.has(id)) requests.set(id, { request_id: id, phase }); return requests.get(id) }
      const header = (headers, name) => String(Object.entries(headers ?? {}).find(([key]) => key.toLowerCase() === name)?.[1] ?? '')
      const track = promise => { pending.add(promise); promise.finally(() => pending.delete(promise)) }
      try {
        await context.addInitScript(() => {
          window.__yiaReleaseLive = { lcp: null }
          new PerformanceObserver(list => {
            const entry = list.getEntries().at(-1); if (!entry) return
            const element = entry.element, raw = entry.url || element?.currentSrc || element?.src || ''
            let asset = '', asset_kind = 'unknown'
            try { const url = new URL(raw, location.href); asset_kind = url.protocol; asset = url.protocol === 'blob:' ? 'blob:' + url.origin : url.protocol === 'data:' ? 'data:local-resource' : url.origin + url.pathname } catch {}
            window.__yiaReleaseLive.lcp = { start_time: entry.startTime, size: entry.size, tag: element?.tagName ?? '',
              class_name: String(element?.className ?? '').slice(0, 120), id: String(element?.id ?? '').slice(0, 80), asset_kind, asset }
          }).observe({ type: 'largest-contentful-paint', buffered: true })
        })
        const page = await context.newPage()
        page.on('pageerror', () => facts.runtime_errors.push({ width: viewport.width, pair, phase, kind: 'PAGE_ERROR' }))
        page.on('console', message => { if (message.type() === 'error') facts.runtime_errors.push({ width: viewport.width, pair, phase, kind: 'CONSOLE_ERROR' }) })
        cdp = await context.newCDPSession(page)
        await cdp.send('Network.enable', { maxTotalBufferSize: 100 << 20, maxResourceBufferSize: 25 << 20 })
        await cdp.send('Network.setCacheDisabled', { cacheDisabled: false })
        cdp.on('Network.requestWillBeSent', event => Object.assign(item(event.requestId), { url: safeUrl(event.request.url), method: event.request.method, resource_type: event.type }))
        cdp.on('Network.requestServedFromCache', event => { item(event.requestId).request_served_from_cache = true })
        cdp.on('Network.responseReceived', event => Object.assign(item(event.requestId), { http_status: event.response.status, protocol: event.response.protocol,
          from_disk_cache: Boolean(event.response.fromDiskCache), from_prefetch_cache: Boolean(event.response.fromPrefetchCache), from_service_worker: Boolean(event.response.fromServiceWorker),
          headers: { content_type: header(event.response.headers, 'content-type'), content_encoding: header(event.response.headers, 'content-encoding'),
            cache_control: header(event.response.headers, 'cache-control'), etag: header(event.response.headers, 'etag'), vary: header(event.response.headers, 'vary') } }))
        cdp.on('Network.responseReceivedExtraInfo', event => { item(event.requestId).actual_http_status = event.statusCode })
        cdp.on('Network.loadingFailed', event => facts.network_errors.push({ width: viewport.width, pair, phase: item(event.requestId).phase, url: item(event.requestId).url, kind: event.errorText, cancelled: Boolean(event.canceled) }))
        cdp.on('Network.loadingFinished', event => {
          const value = item(event.requestId); value.encoded_data_length = event.encodedDataLength
          if (!/\.(?:m?js|css)$/.test(value.url ?? '')) return
          track((async () => { const result = await cdp.send('Network.getResponseBody', { requestId: event.requestId })
            const body = Buffer.from(result.body, result.base64Encoded ? 'base64' : 'utf8'); need(body.length <= (25 << 20), 'RESOURCE_BODY_TOO_LARGE')
            value.body_sha256 = sha256(body); value.decoded_bytes = body.length
          })().catch(() => { value.body_error = 'RESOURCE_BODY_UNCONFIRMED' }))
        })
        cdp.on('Fetch.requestPaused', event => track((async () => {
          if (!isAllowedRequest(event.request.url, event.request.method, event.request.headers, expected.cdn_origin, event.resourceType)) {
            facts.blocked_requests.push({ width: viewport.width, pair, phase, method: event.request.method, url: safeUrl(event.request.url) })
            await cdp.send('Fetch.failRequest', { requestId: event.requestId, errorReason: 'BlockedByClient' })
          } else await cdp.send('Fetch.continueRequest', { requestId: event.requestId })
        })().catch(() => facts.collection_errors.push({ width: viewport.width, pair, phase, kind: 'CDP_GUARD_UNCONFIRMED' }))))
        // CDP guard keeps HTTP cache enabled; Playwright routing is deliberately unused.
        await cdp.send('Fetch.enable', { patterns: [{ urlPattern: '*', requestStage: 'Request' }] })
        for (phase of ['first', 'refresh']) {
          const identity = { width: viewport.width, height: viewport.height, pair, phase }
          if (deadline - clock.now() < 15000) { rows.push({ ...identity, status: 'unconfirmed', reason: 'TOTAL_BUDGET_EXHAUSTED' }); continue }
          try {
            const response = phase === 'first' ? await page.goto(SITE + '/', { waitUntil: 'domcontentloaded', timeout: 20000 }) : await page.reload({ waitUntil: 'domcontentloaded', timeout: 20000 })
            const html_sha256 = sha256(await response.body())
            const responseHeaders = response.headers(), html_http_status = response.status()
            const html_headers = { content_type: responseHeaders['content-type'] ?? '', cache_control: responseHeaders['cache-control'] ?? '' }
            await page.waitForTimeout(Math.min(10000, Math.max(0, deadline - clock.now() - 1000)))
            await Promise.allSettled([...pending])
            const observed = await page.evaluate(() => {
              const navigation = performance.getEntriesByType('navigation')[0]
              const safe = raw => { try { const url = new URL(raw); return url.protocol === 'blob:' ? 'blob:' + url.origin : url.protocol === 'data:' ? 'data:local-resource' : url.origin + url.pathname } catch { return 'invalid-url' } }
              return { fcp_ms: performance.getEntriesByType('paint').find(entry => entry.name === 'first-contentful-paint')?.startTime ?? null,
                lcp: window.__yiaReleaseLive.lcp, navigation: navigation ? { ttfb_ms: navigation.responseStart - navigation.requestStart,
                  request_start_ms: navigation.requestStart, response_start_ms: navigation.responseStart, response_end_ms: navigation.responseEnd,
                  dom_content_loaded_ms: navigation.domContentLoadedEventEnd, load_ms: navigation.loadEventEnd,
                  transfer_size: navigation.transferSize, encoded_body_size: navigation.encodedBodySize, protocol: navigation.nextHopProtocol } : null,
                resource_timing: performance.getEntriesByType('resource').map(entry => ({ url: safe(entry.name), initiator_type: entry.initiatorType, duration_ms: entry.duration,
                  transfer_size: entry.transferSize, encoded_body_size: entry.encodedBodySize, decoded_body_size: entry.decodedBodySize, protocol: entry.nextHopProtocol })),
                viewport_width: innerWidth, scroll_width: document.documentElement.scrollWidth }
            })
            const network = [...requests.values()].filter(value => value.phase === phase).map(value => ({ ...value,
              memory_cache_inferred: Boolean(value.request_served_from_cache && !value.from_disk_cache && !value.from_prefetch_cache && !value.from_service_worker) }))
            rows.push({ ...identity, status: 'measured', html_sha256, html_http_status, html_headers, entry_refs_match: html_sha256 === expected.html_sha256,
              resource_checks: network.filter(value => /\.(?:m?js|css)$/.test(value.url ?? '') || ['Script', 'Stylesheet'].includes(value.resource_type)), network, ...observed })
            if (pair === 1) try { await page.screenshot({ path: path.join(options.outputDir, `${viewport.width}-${phase}.png`), fullPage: false, timeout: 5000 }) }
            catch { facts.collection_errors.push({ ...identity, kind: 'SCREENSHOT_UNCONFIRMED' }) }
            console.log(JSON.stringify({ status: 'LIVE_PHASE_MEASURED', ...identity, fcp_ms: observed.fcp_ms, lcp_ms: observed.lcp?.start_time }))
          } catch { rows.push({ ...identity, status: 'unconfirmed', reason: 'NAVIGATION_OR_COLLECTION_UNCONFIRMED' }) }
        }
      } finally { await context.close().catch(() => {}); await Promise.allSettled([...pending]); await cdp?.detach().catch(() => {}) }
    }
  } catch { facts.fatal = 'BROWSER_OR_COLLECTION_UNCONFIRMED' }
  finally {
    if (browser) { try { await browser.close(); facts.browser_closed = true } catch {} } else facts.browser_closed = true
    try { facts.inputs_unchanged = (await regular(htmlFile)).equals(html) && (await regular(receiptFile)).equals(receiptRaw) } catch {}
    const result = assessMeasurements(rows, expected, options, facts)
    const report = { schema: 1, ...result, site: SITE, cdn_origin: expected.cdn_origin, output_html_sha256: expected.html_sha256,
      entry_receipt_sha256: sha256(receiptRaw), entry_input_sha256: Object.fromEntries(Object.entries(receipt).filter(([key, value]) => key.endsWith('_sha256') && HASH.test(value))),
      pairs_per_viewport: options.pairs, ...(options.maxFcpMs !== undefined ? { explicit_limits_ms: { fcp: options.maxFcpMs, lcp: options.maxLcpMs } } : {}),
      rows, ...facts, browser_started: browserStarted, elapsed_ms: clock.now() - started, playwright_routing_used: false,
      http_cache_enabled: true, same_context_first_refresh: true, normal_refresh: true, service_workers_blocked: true,
      cpu_throttled: false, network_throttled: false, user_profile_read: false, logged_in: false, model_requests: 0, production_writes: 0,
      caveats: ['Cache requires a CDP served-from-cache event, disk flag or actual 304; transferSize=0 alone is insufficient.',
        'memory_cache_inferred is derived, not a native fromMemoryCache flag.', 'Blob LCP URLs are local resources, not network requests.',
        'Chrome mobile viewports do not verify physical Safari.', 'OS DNS/TLS cache was not forcibly cleared.'] }
    await writeFile(path.join(options.outputDir, 'report.json'), JSON.stringify(report, null, 2) + '\n', { flag: 'wx' })
    console.log(JSON.stringify({ status: report.status, passed: report.passed, measurements_valid: report.measurements_valid,
      cacheReuseVerified: report.cacheReuseVerified, budget_assessed: report.budget_assessed, summaries: report.summaries, browser_closed: report.browser_closed }))
    return report
  }
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  Promise.resolve().then(() => runLive(parseOptions(process.argv.slice(2)))).then(report => { if (!report.passed) process.exitCode = 1 })
    .catch(error => { console.error(JSON.stringify({ status: 'LIVE_RELEASE_INPUT_REJECTED', passed: false, reason: error.code ?? 'INPUT_OR_OUTPUT_SETUP_FAILED' })); process.exitCode = 1 })
}
