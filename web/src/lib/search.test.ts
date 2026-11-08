import { describe, it, expect } from 'vitest'
import { NO_FILTERS, searchActive, searchParams } from './search'

describe('search', () => {
  it('is active with text or a tag', () => {
    expect(searchActive('  ', NO_FILTERS)).toBe(false)
    expect(searchActive('cat', NO_FILTERS)).toBe(true)
    expect(searchActive('', { ...NO_FILTERS, tag: 'Comedy' })).toBe(true)
    expect(searchActive('', { ...NO_FILTERS, kind: 'video' })).toBe(false)
  })
  it('builds the request', () => {
    expect(searchParams(' cat ', NO_FILTERS, 'media/a')).toEqual({ q: 'cat', limit: 200 })
    expect(searchParams('x', { kind: 'video', tag: 't', here: true }, 'media/a')).toEqual({ q: 'x', limit: 200, kind: 'video', tag: 't', in: 'media/a' })
    expect(searchParams('x', { ...NO_FILTERS, here: true }, '')).toEqual({ q: 'x', limit: 200 })
  })
})
