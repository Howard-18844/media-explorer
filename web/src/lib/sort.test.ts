import { describe, it, expect } from 'vitest'
import { sortEntries, type SortBy } from './sort'
import type { Entry } from './api'

const e = (name: string, kind: Entry['kind'], size = 0, mtime = 0): Entry =>
  ({ id: 0, name, path: name, kind, size, mtime })

describe('sortEntries', () => {
  it('size desc keeps dirs first', () => {
    const r = sortEntries([e('a', 'image', 5), e('d', 'dir'), e('b', 'image', 50)], 'size', 'desc')
    expect(r.map((x) => x.name)).toEqual(['d', 'b', 'a'])
  })
  it('dirs first even for asc', () => {
    const r = sortEntries([e('a', 'image', 5), e('d', 'dir')], 'name', 'desc')
    expect(r[0].name).toBe('d')
  })
  it('natural, case-insensitive name', () => {
    const r = sortEntries([e('ep10', 'other'), e('Ep2', 'other'), e('ep1', 'other')], 'name', 'asc')
    expect(r.map((x) => x.name)).toEqual(['ep1', 'Ep2', 'ep10'])
  })
  it('does not mutate and sorts by mtime', () => {
    const src = [e('a', 'other', 0, 9), e('b', 'other', 0, 1)]
    const r = sortEntries(src, 'mtime', 'asc')
    expect(r.map((x) => x.name)).toEqual(['b', 'a'])
    expect(src[0].name).toBe('a')
  })
})

describe('sortEntries library keys', () => {
  const r = (name: string, width?: number, height?: number, durationMs?: number, added?: number): Entry =>
    ({ id: 0, name, path: name, kind: 'video', size: 0, mtime: 0, width, height, durationMs, added })
  it('resolution desc puts 4K before 1080p, missing last', () => {
    const src = [r('hd', 1920, 1080), r('none'), r('uhd', 3840, 2160)]
    expect(sortEntries(src, 'resolution', 'desc').map((x) => x.name)).toEqual(['uhd', 'hd', 'none'])
    expect(sortEntries(src, 'resolution', 'asc').map((x) => x.name)).toEqual(['hd', 'uhd', 'none'])
  })
  it('duration and added sort with missing last in both orders', () => {
    const d = [r('a', 0, 0, 5), r('b'), r('c', 0, 0, 9)]
    expect(sortEntries(d, 'duration', 'desc').map((x) => x.name)).toEqual(['c', 'a', 'b'])
    expect(sortEntries(d, 'duration', 'asc').map((x) => x.name)).toEqual(['a', 'c', 'b'])
    const a = [r('x'), r('y', 0, 0, 0, 100), r('z', 0, 0, 0, 200)]
    expect(sortEntries(a, 'added', 'desc').map((x) => x.name)).toEqual(['z', 'y', 'x'])
    expect(sortEntries(a, 'added', 'asc').map((x) => x.name)).toEqual(['y', 'z', 'x'])
  })
})

describe('sortEntries without dirs first (library views)', () => {
  it('sorts items and files together', () => {
    const src = [e('b.jpg', 'image', 0, 3), e('Album', 'dir', 0, 1), e('a.jpg', 'image', 0, 2)]
    expect(sortEntries(src, 'mtime', 'desc', false).map((x) => x.name)).toEqual(['b.jpg', 'a.jpg', 'Album'])
    expect(sortEntries(src, 'name', 'asc', false).map((x) => x.name)).toEqual(['a.jpg', 'Album', 'b.jpg'])
  })
  it('keeps dirs first by default', () => {
    const src = [e('b.jpg', 'image', 0, 3), e('Album', 'dir', 0, 1)]
    expect(sortEntries(src, 'mtime', 'desc').map((x) => x.name)).toEqual(['Album', 'b.jpg'])
  })
})

describe('sortEntries count and tag', () => {
  const d = (name: string, count?: number, tags?: string[]): Entry =>
    ({ id: 0, name, path: name, kind: 'dir', size: 0, mtime: 0, count, tags })
  it('count sorts numerically with missing last', () => {
    const src = [d('a', 3), d('b'), d('c', 10), d('e', 0)]
    expect(sortEntries(src, 'count', 'desc').map((x) => x.name)).toEqual(['c', 'a', 'e', 'b'])
    expect(sortEntries(src, 'count', 'asc').map((x) => x.name)).toEqual(['e', 'a', 'c', 'b'])
  })
  it('tag sorts by the first tag A to Z, untagged last', () => {
    const src = [d('x'), d('y', 0, ['Zoo', 'action']), d('z', 0, ['Comedy']), d('w', 0, ['comedy'])]
    expect(sortEntries(src, 'tag', 'asc').map((x) => x.name)).toEqual(['y', 'w', 'z', 'x'])
    expect(sortEntries(src, 'tag', 'desc').map((x) => x.name)).toEqual(['z', 'w', 'y', 'x'])
  })
})

describe('sortEntries by what is known of a work', () => {
  const w = (name: string, stars?: number, rating?: number, released?: string): Entry =>
    ({ id: name.charCodeAt(0), name, path: name, kind: 'dir', size: 0, mtime: 0, stars, work: rating || released ? { source: 'dlsite', code: name, title: name, rating, released } : undefined })
  const src = [w('a', 2, 4.1, '2024-01-01'), w('b'), w('c', 5, 4.9, '2020-05-05')]
  const by = (k: SortBy, o: 'asc' | 'desc') => sortEntries(src, k, o).map((x) => x.name).join('')
  it('puts the best and newest on top and what has none last', () => {
    expect(by('stars', 'desc')).toBe('cab')
    expect(by('rating', 'desc')).toBe('cab')
    expect(by('rating', 'asc')).toBe('acb')
    expect(by('released', 'desc')).toBe('acb')
  })
  it('sorts folders by the time of everything in them', () => {
    expect(sortEntries(src, 'duration', 'desc', true, { folderMs: { 97: 5, 98: 9 } }).map((x) => x.name).join('')).toBe('bac')
  })
  it('shuffles the same way for one seed, another way for others', () => {
    const many = Array.from({ length: 30 }, (_, i) => w('n' + i))
    const order = (seed: string) => sortEntries(many, 'random', 'asc', true, { seed }).map((x) => x.name).join()
    expect(order('1')).toBe(order('1'))
    expect(order('1')).not.toBe(order('2'))
    expect(order('1')).not.toBe(many.map((x) => x.name).join())
    // A new entry finds its place without moving the others.
    const without = sortEntries(many.slice(1), 'random', 'asc', true, { seed: '1' }).map((x) => x.name)
    expect(order('1').split(',').filter((n) => n !== 'n0')).toEqual(without)
  })
})
