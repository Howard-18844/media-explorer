import { describe, it, expect } from 'vitest'
import { around, hole, loaded, plan, toDrop, type Piece, type Range } from './piecePlan'

const p = (start: number, more: Partial<Piece> = {}): Piece => ({ start, done: true, tries: 1, ...more })

describe('plan', () => {
  it('asks for the moment itself when it is not loaded', () => {
    expect(plan([], [], 100, 40)).toEqual({ at: 100 })
    expect(plan([p(0)], [[0, 4]], 100, 40)).toEqual({ at: 100 })
    expect(plan([p(96)], [[96, 100]], 20, 40)).toEqual({ at: 20 })
  })
  it('goes on after the last piece of the part that plays', () => {
    expect(plan([p(0), p(4)], [[0, 8]], 1, 40)).toEqual({ at: 8, after: 4 })
    expect(plan([p(0), p(4)], [[0, 50]], 1, 40)).toBe('enough')
    expect(plan([p(0), p(4, { last: true })], [[0, 8]], 1, 40)).toBe('end')
  })
  it('loads a broken piece again', () => {
    expect(plan([p(0), p(4, { done: false })], [[0, 5]], 1, 40)).toEqual({ at: 4 })
  })
  it('does not bring the same piece again when it ends before the moment', () => {
    expect(plan([p(96)], [[96, 99]], 99.5, 40)).toEqual({ at: 99, after: 96 })
    expect(plan([p(96, { last: true })], [[96, 99]], 99.5, 40)).toBe('end')
  })
})

describe('holes', () => {
  const r: Range[] = [[0, 8], [8.2, 12], [30, 34]]
  it('takes a part that begins just after', () => {
    expect(around(r, 8.05)).toEqual([8.2, 12])
    expect(around(r, 20)).toBeUndefined()
  })
  it('jumps only small ones', () => {
    expect(hole(r, 7.95)).toBeCloseTo(8.21)
    expect(hole(r, 4)).toBeNull()
    expect(hole(r, 11.9)).toBeNull()
  })
  it('forgets pieces the browser threw away', () => {
    expect(loaded([p(0), p(20), p(30)], r).map((x) => x.start)).toEqual([0, 30])
  })
})

describe('toDrop', () => {
  it('drops what is far behind', () => {
    expect(toDrop([[0, 200]], 100, 60)).toEqual([[0, 40]])
    expect(toDrop([[50, 200]], 100, 60)).toEqual([])
  })
  it('drops far parts ahead only when the browser is full', () => {
    const r: Range[] = [[90, 130], [500, 540]]
    expect(toDrop(r, 100, 60)).toEqual([])
    expect(toDrop(r, 100, 15, true)).toEqual([[500, 540]])
    expect(toDrop(r, 100, 3, true)).toEqual([[0, 97], [500, 540]])
  })
})
