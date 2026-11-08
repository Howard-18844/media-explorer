import { describe, it, expect, vi } from 'vitest'
import type { Entry } from './api'
import { fmtPair, fmtTime } from './time'
import { fraction, isFinished, resumeAt, shouldSave } from './progress'
import { nextIndex, playable, prevIndex } from './playlist'
import { clampSeek, displayTime, withStart } from './remux'
import { debounce } from './debounce'

const e = (name: string, kind: Entry['kind'], extra: Partial<Entry> = {}): Entry =>
  ({ id: 0, name, path: name, kind, size: 0, mtime: 0, ...extra })

describe('fmtTime', () => {
  it('formats minutes and hours', () => {
    expect(fmtTime(7_000)).toBe('0:07')
    expect(fmtTime(754_999)).toBe('12:34')
    expect(fmtTime(6_302_000)).toBe('1:45:02')
  })
  it('treats bad input as zero', () => {
    expect(fmtTime(-5)).toBe('0:00')
    expect(fmtTime(NaN)).toBe('0:00')
  })
  it('pairs with matching precision', () => {
    expect(fmtPair(754_000, 6_302_000)).toBe('0:12:34 / 1:45:02')
    expect(fmtPair(5_000, 200_000)).toBe('0:05 / 3:20')
  })
})

describe('progress', () => {
  it('ignores the first 10 s', () => {
    expect(resumeAt({ positionMs: 9_999, durationMs: 600_000 })).toBe(0)
    expect(resumeAt({ positionMs: 10_000, durationMs: 600_000 })).toBe(10_000)
  })
  it('treats the end as finished (5 % or 30 s)', () => {
    expect(isFinished(5_700_000, 6_000_000)).toBe(true)
    expect(isFinished(5_600_000, 6_000_000)).toBe(false)
    expect(isFinished(171_000, 200_000)).toBe(true)
    expect(resumeAt({ positionMs: 171_000, durationMs: 200_000 })).toBe(0)
  })
  it('unknown duration is never finished', () => {
    expect(isFinished(50_000, 0)).toBe(false)
    expect(resumeAt({ positionMs: 50_000, durationMs: 0 })).toBe(50_000)
  })
  it('fraction is clamped', () => {
    expect(fraction({ positionMs: 50, durationMs: 100 })).toBe(0.5)
    expect(fraction({ positionMs: 500, durationMs: 100 })).toBe(1)
    expect(fraction(null)).toBe(0)
  })
  it('saves every 10 s', () => {
    expect(shouldSave(19_999, 10_000)).toBe(false)
    expect(shouldSave(20_000, 10_000)).toBe(true)
  })
})

describe('playlist', () => {
  it('keeps only playable files', () => {
    const r = playable([e('a', 'video'), e('b', 'image'), e('c', 'audio'), e('d', 'video', { offline: true }), e('f', 'video', { broken: 'x' })])
    expect(r.map((x) => x.name)).toEqual(['a', 'c'])
  })
  it('next stops at the end', () => {
    expect(nextIndex(0, 2)).toBe(1)
    expect(nextIndex(1, 2)).toBe(-1)
    expect(nextIndex(-1, 2)).toBe(-1)
  })
  it('prev restarts after 3 s or on the first track', () => {
    expect(prevIndex(2, 3, 10)).toEqual({ index: 2, restart: true })
    expect(prevIndex(2, 3, 1)).toEqual({ index: 1, restart: false })
    expect(prevIndex(0, 3, 1)).toEqual({ index: 0, restart: true })
    expect(prevIndex(0, 0, 0)).toEqual({ index: -1, restart: false })
  })
})

describe('remux time', () => {
  it('adds the stream offset', () => {
    expect(displayTime(600, 12.5)).toBe(612.5)
    expect(displayTime(600, NaN)).toBe(600)
  })
  it('clamps seeks inside the media', () => {
    expect(clampSeek(-3, 100)).toBe(0)
    expect(clampSeek(500, 100)).toBe(99)
    expect(clampSeek(50, 0)).toBe(50)
  })
  it('builds the start URL', () => {
    expect(withStart('/api/remux/7', 0)).toBe('/api/remux/7')
    expect(withStart('/api/remux/7', 12.345)).toBe('/api/remux/7?t=12.345')
    expect(withStart('/api/remux/7', 20.0401)).toBe('/api/remux/7?t=20.041')
    expect(withStart('/api/remux/7?x=1', 5)).toBe('/api/remux/7?x=1&t=5')
  })
})

describe('debounce', () => {
  it('calls once with the latest args', () => {
    vi.useFakeTimers()
    const fn = vi.fn()
    const d = debounce(fn, 200)
    d('a')
    d('b')
    vi.advanceTimersByTime(199)
    expect(fn).not.toHaveBeenCalled()
    vi.advanceTimersByTime(1)
    expect(fn).toHaveBeenCalledTimes(1)
    expect(fn).toHaveBeenLastCalledWith('b')
    d('c')
    d.cancel()
    vi.advanceTimersByTime(500)
    expect(fn).toHaveBeenCalledTimes(1)
    d('d')
    d.flush()
    expect(fn).toHaveBeenLastCalledWith('d')
    vi.useRealTimers()
  })
})
