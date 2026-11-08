import { describe, it, expect, vi, beforeEach } from 'vitest'
import { api, onUnauthorized, ApiError } from './api'

function res(status: number, body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } }))
}

beforeEach(() => vi.restoreAllMocks())

describe('api', () => {
  it('csrf header on PUT', async () => {
    const f = vi.fn()
      .mockImplementationOnce(() => res(200, { username: 'u', isAdmin: true, csrf: 'tok123' }))
      .mockImplementationOnce(() => res(200, { hoverSound: false, hoverDelayMs: 300, hoverVolume: 0.5, tileSize: 200, view: 'grid' }))
    vi.stubGlobal('fetch', f)
    await api.me()
    await api.saveSettings({ tileSize: 200 })
    const [url, init] = f.mock.calls[1]
    expect(url).toBe('/api/settings')
    expect(init.method).toBe('PUT')
    expect(new Headers(init.headers).get('X-CSRF-Token')).toBe('tok123')
    expect(init.credentials).toBe('same-origin')
  })

  it('401 emits unauthorized', async () => {
    vi.stubGlobal('fetch', vi.fn(() => res(401, { error: 'unauthorized' })))
    const cb = vi.fn()
    const off = onUnauthorized(cb)
    await expect(api.roots()).rejects.toThrow()
    expect(cb).toHaveBeenCalledTimes(1)
    off()
  })

  it('error carries server message and status', async () => {
    vi.stubGlobal('fetch', vi.fn(() => res(404, { error: 'not found' })))
    await expect(api.ls('x')).rejects.toMatchObject({ message: 'not found', status: 404 })
  })

  it('a 409 offline carries the volume label', async () => {
    vi.stubGlobal('fetch', vi.fn(() => res(409, { error: 'offline', volume: 'USB1' })))
    await expect(api.ls('drives/USB1/Films')).rejects.toMatchObject({ message: 'offline', status: 409, volume: 'USB1' })
  })

  it('ls encodes query', async () => {
    const f = vi.fn((..._a: unknown[]) => res(200, { path: 'a b', entries: [] }))
    vi.stubGlobal('fetch', f)
    await api.ls('a b', 'size', 'desc')
    expect(f.mock.calls[0][0]).toBe('/api/ls?path=a%20b&sort=size&order=desc')
  })
})

describe('library api', () => {
  it('createLibrary sends the csrf token and maps a 400 to field/msg', async () => {
    const f = vi.fn()
      .mockImplementationOnce(() => res(200, { username: 'u', isAdmin: true, csrf: 'tok9' }))
      .mockImplementationOnce(() => res(400, { error: 'invalid', field: 'folders', msg: 'overlaps' }))
    vi.stubGlobal('fetch', f)
    await api.me()
    const err = await api.createLibrary({ name: 'M', type: 'movies', icon: '', folders: ['media/M'] }).catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 400, field: 'folders', msg: 'overlaps' })
    const [url, init] = f.mock.calls[1]
    expect(url).toBe('/api/libraries')
    expect(init.method).toBe('POST')
    expect(new Headers(init.headers).get('X-CSRF-Token')).toBe('tok9')
  })
  it('library() builds the items url', async () => {
    const f = vi.fn((..._a: unknown[]) => res(200, { library: {}, folders: [], entries: [] }))
    vi.stubGlobal('fetch', f)
    await api.library(3, 'items', 'added', 'desc')
    expect(f.mock.calls[0][0]).toBe('/api/libraries/3/items?view=items&sort=added&order=desc')
  })
})
