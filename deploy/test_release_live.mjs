import test from 'node:test'
import assert from 'node:assert/strict'
import { SITE, sha256, median, parseOptions, validateEntry, safeUrl, isAllowedRequest, hasHttpCacheEvidence, assessMeasurements } from './check_release_live.mjs'

const CDN = 'https://1234abcd.yia-static-pilot.pages.dev'
function fixture() {
  const bodies = { 'assets/main-12345678.js': Buffer.from('export const message = "verified release fixture";'),
    'assets/main-12345678.css': Buffer.from('body { color: #123456; background: #ffffff; }') }
  const html = Buffer.from(`<html><head><script type="module" src="${CDN}/assets/main-12345678.js"></script><link rel="stylesheet" href="${CDN}/assets/main-12345678.css"></head><body></body></html>`)
  const asset_files = Object.fromEntries(Object.entries(bodies).map(([name, body]) => [name, { bytes: body.length, sha256: sha256(body) }]))
  const receipt = { schema: 1, status: 'RELEASE_GATE_ENTRY_VERIFIED', passed: true, cdn_origin: CDN, output_html_sha256: sha256(html), asset_files,
    asset_refs: Object.entries(asset_files).map(([name, value]) => ({ tag: name.endsWith('.js') ? 'script' : 'link', attribute: name.endsWith('.js') ? 'src' : 'href', path: name, url: CDN + '/' + name, ...value })) }
  for (const key of ['source_html_sha256', 'manifest_sha256', 'cdn_acceptance_sha256', 'gate_sha256', 'build_proof_sha256', 'test_result_sha256']) receipt[key] = 'a'.repeat(64)
  const expected = validateEntry(receipt, html)
  function rows(pairs = 3) {
    return [390, 1366].flatMap(width => Array.from({ length: pairs }, (_, index) => ['first', 'refresh'].map(phase => ({
      width, height: width === 390 ? 844 : 900, pair: index + 1, phase, status: 'measured', html_sha256: expected.html_sha256,
      html_http_status: 200, html_headers: { content_type: 'text/html; charset=utf-8', cache_control: 'no-cache' },
      entry_refs_match: true, fcp_ms: phase === 'first' ? [1000, 2000, 3000][index] : 200,
      lcp: { start_time: phase === 'first' ? [2000, 3000, 4000][index] : 500 }, navigation: { ttfb_ms: 100 },
      resource_checks: Object.entries(asset_files).map(([name, item]) => ({ url: CDN + '/' + name, http_status: 200,
        body_sha256: item.sha256, decoded_bytes: item.bytes, headers: { content_type: name.endsWith('.js') ? 'text/javascript' : 'text/css' },
        request_served_from_cache: phase === 'refresh', from_disk_cache: false, actual_http_status: phase === 'first' ? 200 : undefined, transfer_size: phase === 'refresh' ? 0 : item.bytes }))
    }))).flat())
  }
  return { bodies, html, receipt, expected, rows }
}
const facts = () => ({ browser_closed: true, inputs_unchanged: true, network_errors: [], runtime_errors: [], blocked_requests: [], collection_errors: [] })
const clone = value => structuredClone(value)

test('valid Gate entry binds the original HTML bytes, exact domain and resources larger than 25 bytes', () => {
  const value = fixture()
  assert.equal(value.expected.html_sha256, sha256(value.html))
  assert.equal(value.expected.entry_urls.length, 2)
  assert.ok(Object.values(value.expected.assets).every(item => item.bytes > 25))
})
test('HTTP success cannot replace a matching HTML hash', () => {
  const value = fixture()
  assert.throws(() => validateEntry(value.receipt, Buffer.from('<html>other version</html>')), /ENTRY_HTML_SHA_MISMATCH/)
  const rows = value.rows(); rows[0].html_sha256 = 'b'.repeat(64)
  assert.equal(assessMeasurements(rows, value.expected, { pairs: 3 }, facts()).measurements_valid, false)
})
test('HTML status, MIME and revalidation must be valid even with the right content hash', () => {
  const value = fixture()
  for (const mutate of [row => { row.html_http_status = 404 }, row => { row.html_headers.content_type = 'application/json' },
    row => { row.html_headers.cache_control = 'no-cache, immutable' }, row => { row.html_headers.cache_control = 'no-store, s-maxage=60' }]) {
    const rows = value.rows(); mutate(rows[0]); assert.equal(assessMeasurements(rows, value.expected, { pairs: 3 }, facts()).passed, false)
  }
})
test('Gate proof input hashes and resource bindings are mandatory', () => {
  const value = fixture(), receipt = clone(value.receipt)
  delete receipt.build_proof_sha256
  assert.throws(() => validateEntry(receipt, value.html), /ENTRY_INPUT_SHA_REQUIRED/)
  receipt.build_proof_sha256 = 'a'.repeat(64); receipt.asset_refs[0].sha256 = 'b'.repeat(64)
  assert.throws(() => validateEntry(receipt, value.html), /ENTRY_MIXED_OR_UNBOUND_ASSET/)
})
test('a stable alias or mixed JS/CSS deployment is rejected', () => {
  const value = fixture(), receipt = clone(value.receipt)
  receipt.cdn_origin = 'https://yia-static-pilot.pages.dev'
  assert.throws(() => validateEntry(receipt, value.html), /VERIFIED_GATE_ENTRY_REQUIRED/)
  receipt.cdn_origin = CDN; receipt.asset_refs[1].url = 'https://87654321.yia-static-pilot.pages.dev/assets/main-12345678.css'
  assert.throws(() => validateEntry(receipt, value.html), /ENTRY_MIXED_OR_UNBOUND_ASSET/)
  const rows = value.rows(); rows[0].resource_checks[1].url = receipt.asset_refs[1].url
  assert.equal(assessMeasurements(rows, value.expected, { pairs: 3 }, facts()).passed, false)
})
for (const [name, mutate] of [
  ['resource 404', resource => { resource.http_status = 404 }],
  ['HTML served as JS', resource => { resource.headers.content_type = 'text/html' }],
  ['wrong resource hash', resource => { resource.body_sha256 = 'b'.repeat(64) }],
  ['wrong decoded size', resource => { resource.decoded_bytes += 1 }],
]) test(name + ' rejects prefilled success flags', () => {
  const value = fixture(), rows = value.rows(); mutate(rows[0].resource_checks[0]); rows[0].passed = true
  assert.equal(assessMeasurements(rows, value.expected, { pairs: 3 }, facts()).measurements_valid, false)
})
for (const key of ['network_errors', 'runtime_errors', 'blocked_requests', 'collection_errors']) test(key + ' preserves unconfirmed instead of assessing a budget', () => {
  const value = fixture(), state = facts(); state[key].push({ kind: 'failure' })
  const result = assessMeasurements(value.rows(), value.expected, { pairs: 3, maxFcpMs: 5000, maxLcpMs: 8000 }, state)
  assert.equal(result.status, 'LIVE_RELEASE_UNCONFIRMED'); assert.equal(result.passed, false); assert.equal(result.budget_assessed, false)
})
test('CDP cache event, disk flag and actual 304 are evidence; transfer zero, SW and prefetch alone are not', () => {
  for (const sample of [{ request_served_from_cache: true }, { from_disk_cache: true }, { actual_http_status: 304 }]) assert.equal(hasHttpCacheEvidence(sample), true)
  for (const sample of [{ transfer_size: 0 }, { from_service_worker: true }, { from_prefetch_cache: true }]) assert.equal(hasHttpCacheEvidence(sample), false)
  const value = fixture(), rows = value.rows()
  for (const row of rows) for (const item of row.resource_checks) item.request_served_from_cache = false
  const result = assessMeasurements(rows, value.expected, { pairs: 3 }, facts())
  assert.equal(result.measurements_valid, true); assert.equal(result.cacheReuseVerified, false); assert.equal(result.passed, false)
})
test('normal cached responses may have an actual HTTP 304 and a browser response 200', () => {
  const value = fixture(), rows = value.rows()
  for (const row of rows.filter(item => item.phase === 'refresh')) for (const item of row.resource_checks) { item.request_served_from_cache = false; item.actual_http_status = 304 }
  assert.equal(assessMeasurements(rows, value.expected, { pairs: 3 }, facts()).passed, true)
})
test('complete three-pair measurements pass without inventing a performance budget', () => {
  const value = fixture(), result = assessMeasurements(value.rows(), value.expected, { pairs: 3 }, facts())
  assert.equal(result.passed, true); assert.equal(result.measurements_valid, true); assert.equal(result.budget_assessed, false)
  assert.equal(result.budget_passed, null); assert.equal(result.performance_claim, 'not_assessed_no_limits')
})
test('missing samples and duplicate viewport/pair/phase keys fail even when all remaining rows look valid', () => {
  const value = fixture(), rows = value.rows()
  assert.equal(assessMeasurements(rows.slice(1), value.expected, { pairs: 3 }, facts()).passed, false)
  rows[rows.length - 1] = clone(rows[0])
  const result = assessMeasurements(rows, value.expected, { pairs: 3, maxFcpMs: 5000, maxLcpMs: 8000 }, facts())
  assert.equal(result.measurements_valid, false); assert.equal(result.budget_assessed, false)
})
test('first medians alone determine explicit limits; a very fast refresh cannot hide a regression', () => {
  const value = fixture(), result = assessMeasurements(value.rows(), value.expected, { pairs: 3, maxFcpMs: 1500, maxLcpMs: 8000 }, facts())
  assert.equal(result.measurements_valid, true); assert.equal(result.cacheReuseVerified, true)
  assert.equal(result.budget_assessed, true); assert.equal(result.budget_passed, false); assert.equal(result.status, 'LIVE_RELEASE_BUDGET_EXCEEDED')
  assert.equal(assessMeasurements(value.rows(), value.expected, { pairs: 3, maxFcpMs: 2000, maxLcpMs: 3000 }, facts()).budget_passed, true)
})
test('two-pair even medians use both middle values', () => {
  const value = fixture(), result = assessMeasurements(value.rows(2), value.expected, { pairs: 2, maxFcpMs: 1500, maxLcpMs: 2500 }, facts())
  assert.equal(median([1000, 2000]), 1500); assert.equal(result.passed, true)
})
test('CLI rejects half budgets, negative/nonfinite thresholds, bad pairs and relative provider paths', () => {
  const args = ['--entry-dir', 'pinned', '--output-dir', 'new-results']
  assert.equal(parseOptions(args).pairs, 3)
  assert.throws(() => parseOptions([...args, '--max-fcp-ms', '5000']), /BOTH_PERFORMANCE_LIMITS_REQUIRED/)
  for (const value of ['-1', 'NaN', 'Infinity']) assert.throws(() => parseOptions([...args, '--max-fcp-ms', value, '--max-lcp-ms', '8000']), /PERFORMANCE_LIMITS_MUST_BE_FINITE_NONNEGATIVE/)
  for (const value of ['0', '4', '1.5']) assert.throws(() => parseOptions([...args, '--pairs', value]), /PAIRS_MUST_BE_1_TO_3/)
  assert.throws(() => parseOptions([...args, '--playwright-module', 'node_modules/playwright']), /RUNTIME_PATH_MUST_BE_ABSOLUTE/)
  assert.throws(() => parseOptions([...args, '--pairs', '1', '--pairs', '2']), /INVALID_OR_DUPLICATE_OPTION/)
})
test('request guard permits only anonymous public GET and rejects private, foreign, credentials and writes', () => {
  assert.equal(isAllowedRequest(CDN + '/assets/main-12345678.js', 'GET', {}, CDN, 'Script'), true)
  assert.equal(isAllowedRequest(SITE + '/api/blog/v1/article/listArticle', 'GET', {}, CDN, 'Fetch'), true)
  assert.equal(isAllowedRequest(SITE + '/api/blog/v1/traffic/summary', 'GET', {}, CDN, 'Fetch'), true)
  assert.equal(isAllowedRequest('blob:https://sryia.cn/fixture', 'GET', {}, CDN, 'Image'), true)
  for (const [url, method, headers, type] of [
    [SITE + '/api/blog/v1/article/listArticle', 'POST', {}, 'Fetch'], [SITE + '/api/blog/v1/ai/models', 'GET', {}, 'Fetch'],
    [SITE + '/api/blog/v1/admin/profile', 'GET', {}, 'Fetch'], [SITE + '/api/blog/v1/admin/traffic/metrics', 'GET', {}, 'Fetch'], [SITE + '/', 'GET', { Authorization: 'secret' }, 'Document'],
    [SITE + '/', 'GET', { Cookie: 'identity' }, 'Document'], ['https://outside.example/app.js', 'GET', {}, 'Script'],
    [SITE + '/assets/app.js', 'GET', {}, 'Script'], ['http://sryia.cn/', 'GET', {}, 'Document'], [SITE + '/', 'HEAD', {}, 'Document'],
  ]) assert.equal(isAllowedRequest(url, method, headers, CDN, type), false)
})
test('blob URL normalization does not fabricate a duplicated HTTP host', () => {
  assert.equal(safeUrl('blob:https://sryia.cn/fixture'), 'blob:https://sryia.cn')
  assert.equal(safeUrl('https://sryia.cn/api/blog/v1/weather/current?city=example'), SITE + '/api/blog/v1/weather/current')
})
test('.mjs module assets are allowed on the verified CDN and validated with JavaScript MIME', () => {
  const value = fixture(), receipt = clone(value.receipt)
  const workerBody = Buffer.from('export const pdfWorker = "verified-module-worker";')
  receipt.asset_files['assets/pdf.worker-12345678.mjs'] = { bytes: workerBody.length, sha256: sha256(workerBody) }
  const expected = validateEntry(receipt, value.html)
  assert.equal(isAllowedRequest(CDN + '/assets/pdf.worker-12345678.mjs', 'GET', {}, CDN, 'Script'), true)
  assert.equal(isAllowedRequest(SITE + '/assets/pdf.worker-12345678.mjs', 'GET', {}, CDN, 'Other'), false)
  const rows = value.rows()
  rows[0].resource_checks.push({ url: CDN + '/assets/pdf.worker-12345678.mjs', http_status: 200,
    body_sha256: sha256(workerBody), decoded_bytes: workerBody.length, headers: { content_type: 'text/javascript; charset=utf-8' },
    request_served_from_cache: false, from_disk_cache: false, actual_http_status: 200, transfer_size: workerBody.length })
  assert.equal(assessMeasurements(rows, expected, { pairs: 3 }, facts()).passed, true)
  rows[0].resource_checks.at(-1).headers.content_type = 'text/html'
  assert.equal(assessMeasurements(rows, expected, { pairs: 3 }, facts()).measurements_valid, false)
})
