import { describe, it, expect, vi } from 'vitest'
import { createThumbTracker, parseAsset } from './thumbs'

describe('thumbs', () => {
  it('ready triggers callback once', () => {
    const t = createThumbTracker()
    const cb = vi.fn()
    t.want(1, '256', cb)
    t.ready(1, '256')
    t.ready(1, '256')
    expect(cb).toHaveBeenCalledTimes(1)
  })
  it('dropped id never fires', () => {
    const t = createThumbTracker()
    const cb = vi.fn()
    t.want(1, '256', cb)
    t.drop(1)
    t.ready(1, '256')
    expect(cb).not.toHaveBeenCalled()
  })
  it('want after ready is a no-op until next ready', () => {
    const t = createThumbTracker()
    const cb = vi.fn()
    t.ready(1, '256')
    t.want(1, '256', cb)
    expect(cb).not.toHaveBeenCalled()
    t.ready(1, '256')
    expect(cb).toHaveBeenCalledTimes(1)
  })
  it('only matching variant fires; drop removes all variants of id', () => {
    const t = createThumbTracker()
    const a = vi.fn(), b = vi.fn(), c = vi.fn()
    t.want(1, '256', a); t.want(1, 'sprite', b); t.want(2, '256', c)
    t.ready(1, 'sprite')
    expect(b).toHaveBeenCalledTimes(1)
    expect(a).not.toHaveBeenCalled()
    t.drop(1)
    t.ready(1, '256'); t.ready(2, '256')
    expect(a).not.toHaveBeenCalled()
    expect(c).toHaveBeenCalledTimes(1)
  })
  it('parseAsset derives id and variant', () => {
    expect(parseAsset('/api/thumb/12?k=ab&v=256')).toEqual({ id: 12, v: '256' })
    expect(parseAsset('/api/art/7?k=ab&v=512')).toEqual({ id: 7, v: 'art512' })
    expect(parseAsset('/api/sprite/9?k=ab')).toEqual({ id: 9, v: 'sprite' })
    expect(parseAsset('/api/file/9')).toBeNull()
  })
})
