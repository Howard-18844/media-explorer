import { describe, it, expect } from 'vitest'
import { sortEntries } from './sort'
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
