import { describe, expect, it } from 'vitest'
import { canChoose, chosenSize, pick } from './dupes'
import type { Copy, DupeGroup } from './files'

const c = (path: string, mtime: number, offline = false) => ({ path, mtime, offline, total: 10 }) as Copy
const g = (...copies: Copy[]): DupeGroup => ({ key: copies[0].path, wasted: 0, copies })

describe('copies', () => {
  it('one that can be reached always stays', () => {
    const a = g(c('A/1', 1), c('A/2', 2), c('B/3', 3, true))
    expect(canChoose(a, new Set(), 'A/1')).toBe(true)
    expect(canChoose(a, new Set(['A/1']), 'A/2')).toBe(false)
    expect(canChoose(a, new Set(), 'B/3')).toBe(false)
  })
  it('chooses all but the oldest or newest', () => {
    const l = [g(c('A/1', 1), c('A/2', 2), c('B/3', 0, true)), g(c('A/long/4', 5), c('A/5', 5))]
    expect([...pick(l, 'oldest')]).toEqual(['A/2', 'A/long/4'])
    expect([...pick(l, 'newest')]).toEqual(['A/1', 'A/long/4'])
    expect(chosenSize(l, pick(l, 'oldest'))).toBe(20)
    for (const x of l) expect(x.copies.filter((y) => !y.offline && !pick(l, 'oldest').has(y.path))).toHaveLength(1)
  })
})
