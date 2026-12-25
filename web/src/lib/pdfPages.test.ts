import { describe, expect, it } from 'vitest'
import { anchorAt, canvasScale, clampZoom, current, GAP, layout, pageAt, wanted, yOf } from './pdfPages'

const pages = (n: number, ratio = 1.5, width = 200) => layout(Array(n).fill(ratio), width)

describe('pdf pages', () => {
  it('stacks pages with a gap', () => {
    const l = pages(3)
    expect(l.tops).toEqual([GAP, GAP * 2 + 300, GAP * 3 + 600])
    expect(l.total).toBe(GAP * 4 + 900)
  })
  it('finds the page at a height', () => {
    const l = pages(3)
    expect([0, 100, 320, 5000].map((y) => pageAt(l, y))).toEqual([0, 0, 1, 2])
  })
  it('keeps the place when the width changes', () => {
    const a = anchorAt(pages(5), pages(5).tops[2] + 150)
    expect(a).toEqual({ page: 2, part: 0.5 })
    const wide = pages(5, 1.5, 400)
    expect(yOf(wide, a)).toBe(wide.tops[2] + 300)
  })
  it('names the page that fills the screen', () => {
    const l = pages(4)
    expect(current(l, 0, 400)).toBe(0)
    expect(current(l, 250, 400)).toBe(1)
    expect(current(l, l.total - 400, 400)).toBe(3)
  })
  it('draws the pages on screen first, then those near', () => {
    const w = wanted(pages(100), pages(100).tops[50], 400)
    expect(w.slice(0, 2)).toEqual([50, 51])
    expect([...w].sort((a, b) => a - b)).toEqual([48, 49, 50, 51, 52])
  })
  it('limits the live pages, but never leaves one on screen out', () => {
    expect(wanted(pages(100, 0.5), 0, 600)).toHaveLength(8)
    expect(wanted(pages(100, 0.2), 0, 600).length).toBeGreaterThan(8)
    expect(wanted(pages(0), 0, 600)).toEqual([])
  })
  it('caps the canvas', () => {
    expect(canvasScale(360, 509, 3)).toBe(3)
    const k = canvasScale(1440, 2036, 3)
    expect(1440 * k * 2036 * k).toBeLessThanOrEqual(4_000_001)
    expect(20000 * canvasScale(100, 20000, 2)).toBeLessThanOrEqual(4096)
  })
  it('keeps the zoom in range', () => {
    expect([0.3, 2, 9].map(clampZoom)).toEqual([1, 2, 4])
  })
})
