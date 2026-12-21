import { describe, it, expect } from 'vitest'
import { computeLayout, fillTile, fitTile, visibleRange, indexAt, indicesInRect } from './virtual'

describe('virtual', () => {
  it('computeLayout cols and rows', () => {
    const l = computeLayout(1000, 1000, 160)
    expect(l.cols).toBe(5)
    expect(l.rows).toBe(200)
    expect(l.rowH).toBe(160 + 36 + 8)
    expect(l.totalH).toBe(200 * l.rowH)
  })
  it('at least one column', () => {
    expect(computeLayout(10, 50, 160).cols).toBe(1)
  })
  it('visibleRange with overscan', () => {
    const l = computeLayout(1000, 1000, 160)
    expect(visibleRange(l, l.rowH * 50, l.rowH * 4)).toEqual([(50 - 2) * 5, (54 + 2) * 5])
  })
  it('visibleRange clamps', () => {
    const l = computeLayout(12, 1000, 160)
    expect(visibleRange(l, 0, l.rowH * 10)).toEqual([0, 12])
    expect(visibleRange(computeLayout(0, 1000, 160), 0, 500)).toEqual([0, 0])
  })
  it('visibleRange is bounded on 10k items', () => {
    const l = computeLayout(10000, 1000, 160)
    const [a, b] = visibleRange(l, 12345, 700)
    expect(b - a).toBeLessThanOrEqual((Math.ceil(700 / l.rowH) + 1 + 4) * l.cols)
    expect(b - a).toBeLessThanOrEqual(Math.ceil(700 / l.rowH + 4) * l.cols + l.cols)
  })
  it('indicesInRect 2x2', () => {
    const l = computeLayout(1000, 1000, 160)
    expect(indicesInRect(l, { x: 0, y: 0, w: 170, h: l.rowH + 10 })).toEqual([0, 1, 5, 6])
  })
  it('indicesInRect ignores gaps and count overflow', () => {
    const l = computeLayout(3, 1000, 160)
    expect(indicesInRect(l, { x: 161, y: 0, w: 5, h: 10 })).toEqual([])
    expect(indicesInRect(l, { x: 0, y: 0, w: 1000, h: 1000 })).toEqual([0, 1, 2])
  })
  it('indexAt', () => {
    const l = computeLayout(100, 1000, 160)
    expect(indexAt(l, 10, 10)).toBe(0)
    expect(indexAt(l, 168 + 5, l.rowH + 5)).toBe(6)
    expect(indexAt(l, 162, 10)).toBeNull() // in the gap
    expect(indexAt(l, 10, 1e7)).toBeNull()
  })
})

describe('fitTile', () => {
  it('keeps the chosen size on wide screens', () => {
    expect(fitTile(1000, 160)).toBe(160)
    expect(fitTile(600, 160)).toBe(160)
  })
  it('fits at least three tiles across a phone and fills the row', () => {
    const t = fitTile(344, 160)
    expect(t).toBe(106)
    const l = computeLayout(10, 344, t)
    expect(l.cols).toBe(3)
    expect(l.cols * (t + 8)).toBeGreaterThan(344 - 3)
  })
  it('leaves the chosen size alone when three or more already fit', () => {
    expect(fitTile(500, 96)).toBe(96)
    expect(fitTile(590, 160)).toBe(160)
  })
})

describe('fillTile', () => {
  it('fills the row and keeps the number of columns', () => {
    const t = fillTile(1000, 160, 16)
    const l = computeLayout(10, 1016, t, 16)
    expect(l.cols).toBe(5)
    expect(l.cols * (t + 16) - 16).toBeGreaterThan(994)
    expect(l.cols * (t + 16) - 16).toBeLessThanOrEqual(1000)
  })
  it('never goes below one column', () => expect(fillTile(300, 384, 16)).toBe(300))
})
