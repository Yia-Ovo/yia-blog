import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import catalog from '../../blog-server/assets/appearance/catalog.json'
import { loadArtwork } from '../src/lib/artwork'
import type { LoadedArtwork } from '../src/lib/artwork'
import { loadPublicArtwork, parsePublicCdnOrigin, publicArtworkURL, publicCdnOrigin } from '../src/lib/publicCdn'

vi.mock('../src/lib/artwork', async importOriginal => ({
  ...await importOriginal<typeof import('../src/lib/artwork')>(), loadArtwork: vi.fn(),
}))

const origin = 'https://yia-static-pilot.pages.dev'
const id = catalog[0]!
const source = `/api/blog/v1/appearance/images/${id}`
const original = () => new URL(source, window.location.href).href
const loaded = (name: string): LoadedArtwork => ({ color: [40, 100, 180], objectURL: `blob:${name}` })
const revoke = vi.fn()
function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((done, fail) => { resolve = done; reject = fail })
  return { promise, resolve, reject }
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubEnv('VITE_API_BASE_URL', '/api/blog/v1')
  vi.stubEnv('VITE_PUBLIC_CDN_ORIGIN', '')
  const OriginalURL = URL
  vi.stubGlobal('URL', class extends OriginalURL { static revokeObjectURL = revoke })
  revoke.mockReset()
  vi.mocked(loadArtwork).mockReset().mockResolvedValue(loaded('cdn'))
})
afterEach(() => {
  vi.useRealTimers(); vi.unstubAllEnvs(); vi.unstubAllGlobals(); vi.restoreAllMocks()
})

it.each([origin, `${origin}/`, 'https://1234abcd.yia-static-pilot.pages.dev', 'https://static.sryia.cn:443'])('allows the configured public CDN origin %s', value => {
  expect(parsePublicCdnOrigin(value)).toBe(new URL(value).origin)
})

it.each(['', undefined, 'http://yia-static-pilot.pages.dev', 'https://user@yia-static-pilot.pages.dev',
  `${origin}/assets`, `${origin}?`, `${origin}#`, `${origin}:444`, 'https://other.pages.dev',
  'https://branch.yia-static-pilot.pages.dev', 'https://nested.1234abcd.yia-static-pilot.pages.dev', `${origin}.evil.test`])('disables an unapproved CDN configuration %s', value => {
  expect(parsePublicCdnOrigin(value)).toBeUndefined()
})

it('uses the fixed module deployment only after CDN is explicitly enabled', () => {
  const moduleURL = 'https://1234abcd.yia-static-pilot.pages.dev/assets/index.js'
  expect(publicCdnOrigin(origin, moduleURL)).toBe('https://1234abcd.yia-static-pilot.pages.dev')
  expect(publicCdnOrigin('', moduleURL)).toBeUndefined()
  expect(publicCdnOrigin(origin, 'https://sryia.cn/assets/index.js')).toBe(origin)
  expect(publicCdnOrigin(origin, 'https://other.pages.dev/assets/index.js')).toBe(origin)
})

it('maps only a catalog member from the actual API origin', () => {
  expect(publicArtworkURL(source, origin)).toBe(`${origin}/appearance/${id}`)
  vi.stubEnv('VITE_API_BASE_URL', 'https://api.example.test/api/blog/v1')
  expect(publicArtworkURL(`https://api.example.test${source}`, origin)).toBe(`${origin}/appearance/${id}`)
  expect(publicArtworkURL(`https://sryia.cn${source}`, origin)).toBeUndefined()
})

it.each([`/api/blog/v1/article/images/${id}`, `/api/blog/v1/avatar/images/${id}`, `/api/blog/v1/admin/ai/bridge/attachment/${id}`,
  '/api/blog/v1/appearance/images/00000000000000000000.jpg', `${source}?`, `${source}#`, `/private/..${source}`,
  source.replace('/images/', '/images/%2f'), `https://other.test${source}`])('does not map the non-public or noncanonical path %s', value => {
  expect(publicArtworkURL(value, origin)).toBeUndefined()
})

it('keeps CDN disabled by default and preserves the original loader signal', async () => {
  const parent = new AbortController()
  await loadPublicArtwork(source, parent.signal)
  expect(loadArtwork).toHaveBeenCalledExactlyOnceWith(original(), parent.signal)
  expect(vi.getTimerCount()).toBe(0)
})

it('never starts a load for a foreign source URL supplied to the loader', async () => {
  await expect(loadPublicArtwork(`https://foreign.test${source}`, new AbortController().signal, origin)).rejects.toThrow('Invalid artwork URL')
  expect(loadArtwork).not.toHaveBeenCalled()
})

it('returns CDN success and removes its timer and parent listener', async () => {
  const parent = new AbortController()
  const remove = vi.spyOn(parent.signal, 'removeEventListener')
  expect(await loadPublicArtwork(source, parent.signal, origin)).toEqual(loaded('cdn'))
  expect(loadArtwork).toHaveBeenCalledTimes(1)
  expect(vi.mocked(loadArtwork).mock.calls[0]?.[0]).toBe(`${origin}/appearance/${id}`)
  const child = vi.mocked(loadArtwork).mock.calls[0]![1]
  expect(child).not.toBe(parent.signal)
  expect(remove).toHaveBeenCalledWith('abort', expect.any(Function))
  expect(vi.getTimerCount()).toBe(0)
  parent.abort()
  expect(child.aborted).toBe(false)
})

it('falls back on CDN failure using the same parent budget', async () => {
  const parent = new AbortController()
  vi.mocked(loadArtwork).mockRejectedValueOnce(new Error('CDN unavailable')).mockResolvedValueOnce(loaded('original'))
  expect(await loadPublicArtwork(source, parent.signal, origin)).toEqual(loaded('original'))
  expect(vi.mocked(loadArtwork).mock.calls[1]).toEqual([original(), parent.signal])
  expect(vi.getTimerCount()).toBe(0)
})

it('keeps the original decoder Blob cleanup when a CDN image fails to decode', async () => {
  const actual = await vi.importActual<typeof import('../src/lib/artwork')>('../src/lib/artwork')
  const OriginalURL = URL
  vi.stubGlobal('URL', class extends OriginalURL {
    static createObjectURL() { return 'blob:failed-cdn-decode' }
    static revokeObjectURL = revoke
  })
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(new Uint8Array([0xff, 0xd8, 0xff]), { headers: { 'Content-Type': 'image/jpeg' } })))
  vi.stubGlobal('Image', class {
    onload: (() => void) | null = null
    onerror: (() => void) | null = null
    set src(_value: string) { void Promise.resolve().then(() => this.onerror?.()) }
  })
  vi.mocked(loadArtwork).mockImplementationOnce(actual.loadArtwork).mockResolvedValueOnce(loaded('original'))
  expect(await loadPublicArtwork(source, new AbortController().signal, origin)).toEqual(loaded('original'))
  expect(revoke).toHaveBeenCalledExactlyOnceWith('blob:failed-cdn-decode')
  expect(loadArtwork).toHaveBeenCalledTimes(2)
  expect(vi.getTimerCount()).toBe(0)
})

it('times out the CDN at five seconds and revokes a late decoded Blob', async () => {
  const parent = new AbortController()
  const cdn = deferred<LoadedArtwork>()
  vi.mocked(loadArtwork).mockReturnValueOnce(cdn.promise).mockResolvedValueOnce(loaded('original'))
  const pending = loadPublicArtwork(source, parent.signal, origin)
  await vi.advanceTimersByTimeAsync(4999)
  expect(loadArtwork).toHaveBeenCalledTimes(1)
  await vi.advanceTimersByTimeAsync(1)
  expect(await pending).toEqual(loaded('original'))
  expect(vi.mocked(loadArtwork).mock.calls[0]![1].aborted).toBe(true)
  cdn.resolve(loaded('late-cdn'))
  await Promise.resolve(); await Promise.resolve()
  expect(revoke).toHaveBeenCalledWith('blob:late-cdn')
  expect(vi.getTimerCount()).toBe(0)
})

it('does not start or fall back when the parent is cancelled', async () => {
  const parent = new AbortController()
  parent.abort()
  await expect(loadPublicArtwork(source, parent.signal, origin)).rejects.toMatchObject({ name: 'AbortError' })
  expect(loadArtwork).not.toHaveBeenCalled()
  const active = new AbortController()
  const cdn = deferred<LoadedArtwork>()
  vi.mocked(loadArtwork).mockReturnValueOnce(cdn.promise)
  const pending = loadPublicArtwork(source, active.signal, origin)
  const rejected = expect(pending).rejects.toMatchObject({ name: 'AbortError' })
  await Promise.resolve(); await Promise.resolve()
  active.abort()
  await rejected
  expect(loadArtwork).toHaveBeenCalledTimes(1)
  cdn.resolve(loaded('late-aborted'))
  await Promise.resolve(); await Promise.resolve()
  expect(revoke).toHaveBeenCalledWith('blob:late-aborted')
  expect(vi.getTimerCount()).toBe(0)
})

it('does not extend the parent twenty-second deadline when metadata was slow', async () => {
  const parent = new AbortController()
  setTimeout(() => parent.abort(), 20_000)
  await vi.advanceTimersByTimeAsync(18_000)
  vi.mocked(loadArtwork).mockReturnValueOnce(new Promise(() => {}))
  const pending = loadPublicArtwork(source, parent.signal, origin)
  const rejected = expect(pending).rejects.toMatchObject({ name: 'AbortError' })
  await vi.advanceTimersByTimeAsync(2000)
  await rejected
  expect(loadArtwork).toHaveBeenCalledTimes(1)
  expect(vi.getTimerCount()).toBe(0)
})
