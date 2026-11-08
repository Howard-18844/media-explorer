import { describe, it, expect, vi, afterEach } from 'vitest'
import { imageSrc, createViewer } from './viewer'
import type { Entry } from './api'

const mk = (id: number, name: string): Entry => ({ id, name, path: 'R/' + name, kind: 'image', size: 1, mtime: 0 })
const imgs = [mk(1, 'a.jpg'), mk(2, 'b.png'), mk(3, 'c.HEIC')]

afterEach(() => vi.useRealTimers())

describe('imageSrc', () => {
  it('browser-native -> file', () => {
    for (const n of ['a.jpg', 'a.JPEG', 'a.png', 'a.webp', 'a.gif', 'a.bmp', 'a.avif']) expect(imageSrc(mk(7, n))).toBe('/api/file/7')
  })
  it('heic and raw -> preview', () => {
    for (const n of ['a.HEIC', 'a.heif', 'a.cr2', 'a.NEF', 'a.arw', 'a.dng']) expect(imageSrc(mk(7, n))).toBe('/api/preview/7')
  })
})

describe('viewer', () => {
  it('starts at startId', () => {
    const v = createViewer(imgs, 2)
    expect(v.index).toBe(1)
    expect(v.current.id).toBe(2)
  })
  it('wraps', () => {
    const v = createViewer(imgs, 3)
    expect(v.next().id).toBe(1)
    expect(v.prev().id).toBe(3)
    expect(v.index).toBe(2)
  })
  it('zoom clamps 1..8 and reset', () => {
    const v = createViewer(imgs, 1)
    v.zoomAt(100, 0, 0)
    expect(v.zoom).toBe(8)
    v.zoomAt(0.0001, 0, 0)
    expect(v.zoom).toBe(1)
    v.zoomAt(2, 10, 10)
    v.pan(5, 7)
    v.reset()
    expect(v.zoom).toBe(1)
    expect([v.panX, v.panY]).toEqual([0, 0])
  })
  it('pan ignored at zoom 1', () => {
    const v = createViewer(imgs, 1)
    v.pan(10, 10)
    expect([v.panX, v.panY]).toEqual([0, 0])
  })
  it('zoomAt keeps point under cursor', () => {
    const v = createViewer(imgs, 1)
    const at = (cx: number, cy: number) => [(cx - v.panX) / v.zoom, (cy - v.panY) / v.zoom]
    v.zoomAt(2, 120, -80)
    v.pan(13, -9)
    const before = at(50, 30)
    v.zoomAt(1.7, 50, 30)
    const after = at(50, 30)
    expect(Math.abs(after[0] - before[0])).toBeLessThan(0.5)
    expect(Math.abs(after[1] - before[1])).toBeLessThan(0.5)
  })
  it('navigation resets zoom', () => {
    const v = createViewer(imgs, 1)
    v.zoomAt(3, 5, 5)
    v.next()
    expect(v.zoom).toBe(1)
  })
  it('slideshow ticks every 5s and wraps', () => {
    vi.useFakeTimers()
    const changes = vi.fn()
    const v = createViewer(imgs, 1, changes)
    expect(v.slideshow.intervalMs).toBe(5000)
    v.slideshow.toggle()
    expect(v.slideshow.running).toBe(true)
    vi.advanceTimersByTime(4999)
    expect(v.index).toBe(0)
    vi.advanceTimersByTime(1)
    expect(v.index).toBe(1)
    vi.advanceTimersByTime(10000)
    expect(v.index).toBe(0)
    expect(v.slideshow.running).toBe(true)
    expect(changes).toHaveBeenCalled()
  })
  it('slideshow stops on manual next, prev and zoom; toggle stops', () => {
    vi.useFakeTimers()
    const v = createViewer(imgs, 1)
    v.slideshow.toggle(); v.next()
    expect(v.slideshow.running).toBe(false)
    vi.advanceTimersByTime(20000)
    expect(v.index).toBe(1)
    v.slideshow.toggle(); v.prev()
    expect(v.slideshow.running).toBe(false)
    v.slideshow.toggle(); v.zoomAt(2, 0, 0)
    expect(v.slideshow.running).toBe(false)
    v.reset(); v.slideshow.toggle(); v.slideshow.toggle()
    expect(v.slideshow.running).toBe(false)
  })
  it('zoomAt that does not change zoom keeps slideshow running', () => {
    vi.useFakeTimers()
    const v = createViewer(imgs, 1)
    v.slideshow.toggle(); v.zoomAt(0.5, 0, 0)
    expect(v.slideshow.running).toBe(true)
  })
  it('destroy clears timer', () => {
    vi.useFakeTimers()
    const v = createViewer(imgs, 1)
    v.slideshow.toggle(); v.destroy()
    vi.advanceTimersByTime(20000)
    expect(v.index).toBe(0)
  })
})
