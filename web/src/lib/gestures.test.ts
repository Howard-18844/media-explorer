import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { clampZoom, createGestures, swipeSpan, type GestureHost, type Hud, type Zoom } from './gestures'

function setup(over: Partial<GestureHost> = {}) {
  const s = { volume: 0.5, brightness: 0.5, zoom: { scale: 1, x: 0, y: 0 } as Zoom, locked: false, log: [] as string[], hud: null as Hud | null }
  const host: GestureHost = {
    size: () => ({ w: 1000, h: 500, left: 0, top: 0 }), time: () => 100, duration: () => 600, canSeek: () => true,
    volume: () => s.volume, brightness: () => s.brightness, zoom: () => s.zoom, locked: () => s.locked,
    seek: (t) => s.log.push('seek ' + Math.round(t)), seekBy: (d) => s.log.push('by ' + d), skip: () => ({ back: 10, forward: 10 }),
    setVolume: (v) => (s.volume = v), setBrightness: (v) => (s.brightness = v), setZoom: (z) => (s.zoom = z),
    tap: () => s.log.push('tap'), togglePlay: () => s.log.push('toggle'), fast: (on) => s.log.push('fast ' + on),
    hud: (h) => (s.hud = h), fmt: (x) => String(Math.round(x)), ...over,
  }
  const g = createGestures(host)
  const swipe = (x0: number, y0: number, x1: number, y1: number) => { g.down(1, x0, y0); g.move(1, (x0 + x1) / 2, (y0 + y1) / 2); g.move(1, x1, y1); g.up(1, x1, y1, 0) }
  const tap = (x: number, now: number) => { g.down(1, x, 250); g.up(1, x, 250, now) }
  return { s, g, swipe, tap }
}

describe('gestures', () => {
  beforeEach(() => { vi.useFakeTimers() })
  afterEach(() => { vi.useRealTimers() })

  it('swipes: sideways seeks, right half volume, left half brightness', () => {
    const { s, swipe } = setup()
    swipe(300, 250, 800, 260)
    expect(s.log).toEqual(['seek 145']) // half the width of a 90 s span
    swipe(800, 400, 800, 225)
    expect(s.volume).toBeCloseTo(1)
    swipe(200, 100, 205, 275)
    expect(s.brightness).toBeCloseTo(0)
    expect(s.log).toHaveLength(1)
  })
  it('a second finger does not move a swipe', () => {
    const { s, g } = setup()
    g.down(1, 800, 300); g.move(1, 800, 270)
    const v = s.volume
    g.down(2, 800, 60); g.move(2, 800, 50)
    expect(s.volume).toBe(v)
  })
  it('leaves the phone its own swipes from the edges', () => {
    const { s, swipe } = setup()
    swipe(800, 5, 800, 300)
    expect(s.volume).toBe(0.5)
    expect(s.log).toEqual([])
  })
  it('taps: one for the controls, two on a side to skip, two in the middle to pause', () => {
    const { s, tap } = setup()
    tap(500, 0)
    vi.advanceTimersByTime(300)
    expect(s.log).toEqual(['tap'])
    tap(900, 1000); tap(900, 1150); tap(900, 1300)
    vi.advanceTimersByTime(300)
    expect(s.log.slice(1)).toEqual(['by 10', 'by 10'])
    tap(500, 3000); tap(500, 3100)
    vi.advanceTimersByTime(300)
    expect(s.log.slice(3)).toEqual(['toggle'])
  })
  it('holds for double speed', () => {
    const { s, g } = setup()
    g.down(1, 500, 250)
    vi.advanceTimersByTime(600)
    g.up(1, 500, 250, 600)
    vi.advanceTimersByTime(600)
    expect(s.log).toEqual(['fast true', 'fast false'])
  })
  it('pinches around the fingers, then pans, and lifting one finger does nothing more', () => {
    const { s, g, swipe } = setup()
    g.down(1, 400, 250); g.down(2, 600, 250)
    g.move(1, 300, 250); g.move(2, 700, 250)
    expect(s.zoom).toEqual({ scale: 2, x: 0, y: 0 })
    g.up(1, 300, 250, 0); g.move(2, 900, 250); g.up(2, 900, 250, 0)
    expect(s.zoom.scale).toBe(2)
    swipe(500, 250, 600, 250)
    expect(s.zoom.x).toBe(100)
    vi.advanceTimersByTime(1000)
    expect(s.log).toEqual([])
  })
  it('locked: only a tap gets through', () => {
    const { s, swipe, tap } = setup()
    s.locked = true
    swipe(300, 250, 800, 250)
    expect(s.log).toEqual([])
    tap(500, 0)
    expect(s.log).toEqual(['tap'])
  })
  it('keeps the zoomed picture on screen and long films in reach', () => {
    expect(clampZoom({ scale: 9, x: 99999, y: 0 }, 100, 100)).toEqual({ scale: 5, x: 200, y: 0 })
    expect(clampZoom({ scale: 0.5, x: 50, y: 50 }, 100, 100)).toEqual({ scale: 1, x: 0, y: 0 })
    expect([swipeSpan(60), swipeSpan(7200), swipeSpan(90000)]).toEqual([90, 600, 600])
  })
})
