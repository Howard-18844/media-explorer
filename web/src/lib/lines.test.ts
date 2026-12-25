import { describe, expect, it } from 'vitest'
import { byFile, parts, type Line } from './lines'

describe('lines', () => {
  it('marks by characters, not UTF-16 units', () => {
    expect(parts('𠮷野家で食べる', [[1, 3]])).toEqual(['𠮷', '野家', 'で食べる'])
    expect(parts('ab', [])).toEqual(['ab'])
  })
  it('keeps the lines of a file together, by time', () => {
    const l = (id: number, startMs: number) => ({ entry: { id }, startMs }) as Line
    const g = byFile([l(1, 9), l(2, 1), l(1, 3)])
    expect(g.map((x) => x.lines.map((y) => y.startMs))).toEqual([[3, 9], [1]])
  })
})
