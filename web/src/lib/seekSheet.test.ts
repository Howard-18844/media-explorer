import { describe, expect, it } from 'vitest'
import { bubbleLeft, frameAt, frameCount, knobX, tileStyle, timeAt } from './seekSheet'

describe('seek sheet', () => {
  // The same numbers as internal/thumbs TestSeekFrames.
  it('counts frames from the length', () => {
    const cases: [number, number][] = [[1, 10], [60_000, 10], [109_999, 10], [110_000, 11], [180_000, 18], [999_999, 99], [1_000_000, 100], [7_200_000, 100]]
    for (const [ms, n] of cases) expect([ms, frameCount(ms)]).toEqual([ms, n])
  })
  it('picks the frame of a time', () => {
    expect([frameAt(0, 18), frameAt(0.5, 18), frameAt(1, 18), frameAt(-1, 18), frameAt(NaN, 18)]).toEqual([0, 9, 17, 0, 0])
  })
  it('places a frame in the sheet', () => {
    expect(tileStyle(17, 18)).toEqual({ size: '1000% 200%', position: '77.7778% 100%' })
    expect(tileStyle(9, 10)).toEqual({ size: '1000% 100%', position: '100% 0%' })
  })
  it('maps the pointer to the time the knob would have', () => {
    expect([timeAt(7, 214, 100), timeAt(107, 214, 100), timeAt(300, 214, 100), timeAt(0, 214, 100)]).toEqual([0, 50, 100, 0])
    expect(knobX(0.5, 214)).toBe(107)
  })
  it('keeps the bubble on the screen', () => {
    expect([bubbleLeft(5, 160, 360), bubbleLeft(180, 160, 360), bubbleLeft(355, 160, 360)]).toEqual([8, 100, 192])
  })
})
