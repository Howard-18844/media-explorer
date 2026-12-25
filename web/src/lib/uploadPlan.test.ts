import { describe, expect, it } from 'vitest'
import { PIECE, SERVER_TRIES, canUploadTo, giveUp, pieceEnd, retryWait, retryable, secondsLeft, speedOf, type Mark } from './uploadPlan'

describe('uploading in pieces', () => {
  it('cuts pieces up to the end', () => {
    expect(pieceEnd(0, 10)).toBe(10)
    expect(pieceEnd(0, PIECE * 2 + 1)).toBe(PIECE)
    expect(pieceEnd(PIECE * 2, PIECE * 2 + 1)).toBe(PIECE * 2 + 1)
  })
  it('waits longer each time, up to half a minute', () => {
    expect([0, 1, 2, 3].map(retryWait)).toEqual([1000, 2000, 4000, 8000])
    expect(retryWait(50)).toBe(30_000)
  })
  it('knows what is worth another try', () => {
    for (const s of [0, 408, 429, 500, 502, 503]) expect(retryable(s)).toBe(true)
    for (const s of [400, 401, 403, 404, 413, 507]) expect(retryable(s)).toBe(false)
    expect(retryable(409, 'offline')).toBe(true)
    expect(retryable(409, 'offset')).toBe(true)
  })
  it('gives up on a server that keeps failing, not on a lost connection', () => {
    expect(giveUp(500, SERVER_TRIES)).toBe(false)
    expect(giveUp(500, SERVER_TRIES + 1)).toBe(true)
    expect(giveUp(0, 1000)).toBe(false)
    expect(giveUp(409, 1000)).toBe(false)
  })
  it('tells the speed of the last seconds', () => {
    const marks: Mark[] = []
    expect(speedOf(marks, { at: 0, bytes: 0 })).toBe(0)
    expect(speedOf(marks, { at: 1000, bytes: 500 })).toBe(500)
    for (let s = 2; s <= 20; s++) speedOf(marks, { at: s * 1000, bytes: s * 1000 })
    expect(speedOf(marks, { at: 21_000, bytes: 21_000 })).toBe(1000)
    expect(speedOf(marks, { at: 22_000, bytes: 10 })).toBe(0)
    expect(secondsLeft(1000, 500, 100)).toBe(5)
    expect(secondsLeft(1000, 500, 0)).toBeNull()
  })
  it('allows only folders of connected drives', () => {
    const v = [{ root: 'media', name: '', online: true }, { root: 'drives', name: 'A', online: true }, { root: 'drives', name: 'B', online: false }]
    expect(canUploadTo('media', v)).toBe(true)
    expect(canUploadTo('media/x', v)).toBe(true)
    expect(canUploadTo('drives', v)).toBe(false)
    expect(canUploadTo('drives/A/x', v)).toBe(true)
    expect(canUploadTo('drives/B', v)).toBe(false)
    expect(canUploadTo('other', v)).toBe(false)
  })
})
