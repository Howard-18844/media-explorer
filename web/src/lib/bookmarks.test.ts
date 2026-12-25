import { describe, expect, it } from 'vitest'
import type { Entry } from './api'
import { addsBookmark, byTrack, insert, paired, type Bookmark } from './bookmarks'

const b = (id: number, path: string, atMs: number): Bookmark => ({ id, path, atMs, note: '' })
const e = (path: string) => ({ path, name: path }) as Entry

describe('bookmarks', () => {
  it('keeps them in the order of their times', () => {
    const list = insert(insert([b(1, 'a', 500)], b(2, 'a', 100)), b(3, 'a', 500))
    expect(list.map((x) => x.id)).toEqual([2, 1, 3])
    expect(insert(list, b(2, 'a', 900)).map((x) => x.id)).toEqual([1, 3, 2])
  })
  it('pairs them with their files and drops those without', () => {
    expect(paired([b(1, 'a', 1), b(2, 'gone', 1)], [e('a')]).map((x) => x.mark.id)).toEqual([1])
  })
  it('groups them by track', () => {
    const g = byTrack([b(1, 'x', 1), b(2, 'y', 1), b(3, 'x', 2)], [e('y'), e('x')])
    expect(g.map((t) => [t.entry.path, t.marks.map((m) => m.id)])).toEqual([['x', [1, 3]], ['y', [2]]])
  })
  it('adds with a plain B only, outside fields', () => {
    const key = { key: 'b', ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, repeat: false, target: { tagName: 'BUTTON' } }
    expect(addsBookmark(key)).toBe(true)
    expect(addsBookmark({ ...key, ctrlKey: true })).toBe(false)
    expect(addsBookmark({ ...key, repeat: true })).toBe(false)
    expect(addsBookmark({ ...key, key: 'n' })).toBe(false)
    for (const tagName of ['TEXTAREA', 'SELECT']) expect(addsBookmark({ ...key, target: { tagName } })).toBe(false)
    for (const type of ['text', 'search', 'password', 'number']) expect(addsBookmark({ ...key, target: { tagName: 'INPUT', type } })).toBe(false)
    for (const type of ['range', 'checkbox']) expect(addsBookmark({ ...key, target: { tagName: 'INPUT', type } })).toBe(true)
  })
})
