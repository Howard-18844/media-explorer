import { beforeEach, describe, expect, it, vi } from 'vitest'
import { HIDDEN, nameOf, sfw, tipOf } from './sfw.svelte'
import { blockedTags } from './blocked.svelte'
import type { Entry } from './api'

const e = (id: number, path: string, more: Partial<Entry> = {}): Entry =>
  ({ id, name: path.split('/').pop()!, path, kind: 'dir', size: 0, mtime: 0, thumb: `/api/thumb/${id}?k=x`, ...more })
const answer = (body: unknown, status = 200) => Promise.resolve(new Response(JSON.stringify(body), { status }))

describe('SFW mode', () => {
  const asked: { ids: number[]; paths: string[] }[] = []
  beforeEach(() => {
    asked.length = 0
    vi.stubGlobal('fetch', vi.fn((_u: string, init: RequestInit) => {
      const q = JSON.parse(String(init.body))
      asked.push(q)
      return answer({ ids: q.ids.filter((i: number) => i < 10), paths: q.paths.filter((p: string) => p.includes('adult')) })
    }))
  })
  it('hides nothing and asks nothing while off', () => {
    sfw.set(false)
    expect(nameOf(e(1, 'm/adult'))).toBe('adult')
    expect(sfw.pic('/api/file/1')).toBe('/api/file/1')
    expect(asked).toEqual([])
  })
  it('hides everything until the answer, then what is adult', async () => {
    sfw.set(true)
    const a = e(1, 'm/adult one'), b = e(20, 'm/film')
    expect(nameOf(b)).toBe('…')
    expect(sfw.hidesPic(b.thumb)).toBe(true)
    await sfw.know([a, b])
    expect([nameOf(a), nameOf(b)]).toEqual([HIDDEN, 'film'])
    expect([tipOf(a), tipOf(b)]).toEqual([undefined, 'film'])
    expect([sfw.pic(a.thumb), sfw.hidesPic(b.thumb), sfw.beside(a.path, 'where')]).toEqual(['', false, ''])
    expect(asked).toHaveLength(1)
    await sfw.know([a, b]) // known by now
    expect(asked).toHaveLength(1)
  })
  it('keeps hiding when the server does not answer', async () => {
    sfw.set(true)
    vi.stubGlobal('fetch', vi.fn(() => answer({ error: 'no' }, 500)))
    await sfw.know([e(30, 'm/other')])
    expect(sfw.hides('m/other')).toBe(true)
    sfw.set(false)
  })
})

describe('blocked tags', () => {
  it('shows a change at once and takes it back when it was refused', async () => {
    vi.stubGlobal('fetch', vi.fn(() => answer({ tags: ['a'] })))
    await blockedTags.set('a', true)
    expect(blockedTags.changed).toBe(1)
    vi.stubGlobal('fetch', vi.fn(() => answer({ error: 'the list is full' }, 400)))
    const p = blockedTags.set('B', true)
    expect(blockedTags.has('b')).toBe(true)
    await expect(p).rejects.toThrow('full')
    expect(blockedTags.names).toEqual(['a'])
    expect(blockedTags.changed).toBe(1)
  })
  it('leaves entries out until they are asked for', () => {
    const list = [e(1, 'x', { blocked: true }), e(2, 'y')]
    expect(blockedTags.seen(list)).toHaveLength(1)
    blockedTags.show = true
    expect(blockedTags.seen(list)).toBe(list)
    blockedTags.show = false
  })
})

it('hides pictures kept from DLsite unless their work is for all ages', () => {
  sfw.set(true)
  expect(sfw.hidesPic('/api/cover/ab.jpg?rated=0&v=256')).toBe(true)
  expect(sfw.hidesPic('/api/cover/ab.jpg?rated=1&v=256')).toBe(false)
  expect(sfw.hidesPic('/api/covers/sample?code=RJ1&rated=0')).toBe(true)
  sfw.set(false)
  expect(sfw.hidesPic('/api/cover/ab.jpg?rated=0&v=256')).toBe(false)
})
