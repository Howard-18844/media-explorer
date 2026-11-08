import { describe, it, expect } from 'vitest'
import { createNav, toHash, fromHash, affectsListing } from './nav'

describe('affectsListing', () => {
  it('matches the folder itself and its direct children only', () => {
    expect(affectsListing('media/a', 'media/a')).toBe(true)
    expect(affectsListing('media/a/b', 'media/a')).toBe(true)
    expect(affectsListing('media/a/b/c', 'media/a')).toBe(false)
    expect(affectsListing('media', 'media/a')).toBe(false)
    expect(affectsListing('media/ab', 'media/a')).toBe(false)
    expect(affectsListing('media/a', 'media')).toBe(true)
    expect(affectsListing('other', 'media')).toBe(false)
  })
  it('ignores malformed data and an empty current path', () => {
    expect(affectsListing(undefined, 'media')).toBe(false)
    expect(affectsListing(42, 'media')).toBe(false)
    expect(affectsListing('media', '')).toBe(false)
  })
})

describe('nav', () => {
  it('back/forward/up', () => {
    const n = createNav('a')
    n.go('a/b')
    n.go('a/b/c')
    expect(n.back()).toBe('a/b')
    expect(n.current).toBe('a/b')
    expect(n.forward()).toBe('a/b/c')
    expect(n.up()).toBe('a/b')
    expect(n.current).toBe('a/b')
  })
  it('go clears forward history', () => {
    const n = createNav('a')
    n.go('a/b')
    n.back()
    expect(n.canForward).toBe(true)
    n.go('a/x')
    expect(n.canForward).toBe(false)
    expect(n.forward()).toBeNull()
  })
  it('up at a root is null', () => {
    const n = createNav('media')
    expect(n.up()).toBeNull()
    expect(n.current).toBe('media')
  })
  it('back at start is null', () => {
    const n = createNav('a')
    expect(n.back()).toBeNull()
    expect(n.canBack).toBe(false)
  })
  it('peek methods do not move; failed move leaves position', () => {
    const n = createNav('a')
    n.go('a/b')
    expect(n.peekBack()).toBe('a')
    expect(n.peekForward()).toBeNull()
    expect(n.peekUp()).toBe('a')
    expect(n.current).toBe('a/b')
    expect(n.canBack).toBe(true)
    expect(n.canForward).toBe(false)
    // a caller whose load failed simply never commits
    expect(createNav('media').peekUp()).toBeNull()
  })
  it('hash round-trip', () => {
    expect(fromHash(toHash('media/日本 #1'))).toBe('media/日本 #1')
    expect(toHash('media/a b')).toBe('#/b/media/a%20b')
  })
  it('unknown or empty hash gives empty string', () => {
    expect(fromHash('')).toBe('')
    expect(fromHash('#/x/y')).toBe('')
  })
})
