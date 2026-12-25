import { describe, it, expect } from 'vitest'
import { HOME, createNav, toHash, fromHash, affectsListing, isLibrary, libraryId, parentOf, childToward, belowLoc, folderOf, STATS, FAVORITES, BOOKMARKS, isListPage } from './nav'

describe('all files below a folder', () => {
  it('has an address of its own and goes up to the folder', () => {
    const loc = belowLoc('M/作品 #1')
    expect(fromHash(toHash(loc))).toBe(loc)
    expect(folderOf(loc)).toBe('M/作品 #1')
    expect(parentOf(loc)).toBe('M/作品 #1')
  })
  it('changes with anything below it', () => {
    expect(affectsListing('M/a/b/c', belowLoc('M/a'))).toBe(true)
    expect(affectsListing('M/a', belowLoc('M/a'))).toBe(true)
    expect(affectsListing('M/ab', belowLoc('M/a'))).toBe(false)
  })
})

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
  it('jump follows the browser to a known entry', () => {
    const n = createNav('a')
    n.go('a/b')
    n.go('a/b/c')
    n.jump(0, 'a')
    expect(n.index).toBe(0)
    expect(n.current).toBe('a')
    expect(n.peekForward()).toBe('a/b')
  })
  it('jump after a reload fills unknown entries', () => {
    const n = createNav('x')
    n.jump(3, 'x')
    expect(n.index).toBe(3)
    expect(n.canBack).toBe(true)
    expect(n.peekBack()).toBeNull() // only the browser knows it
    n.jump(2, 'w')
    expect(n.current).toBe('w')
    expect(n.canForward).toBe(true) // the browser still has entry 3
  })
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

describe('library locations', () => {
  it('round-trips through the hash', () => {
    expect(toHash('lib:3')).toBe('#/l/3')
    expect(fromHash('#/l/3')).toBe('lib:3')
    expect(fromHash(toHash('lib:12'))).toBe('lib:12')
    expect(fromHash('#/l/x')).toBe('')
  })
  it('identifies libraries and has no parent', () => {
    expect(isLibrary('lib:3')).toBe(true)
    expect(isLibrary('media/lib:3')).toBe(false)
    expect(libraryId('lib:3')).toBe(3)
    expect(libraryId('media/a')).toBeNull()
    expect(parentOf('lib:3')).toBeNull()
    expect(createNav('lib:3').up()).toBeNull()
  })
  it('back/forward across a library and a folder', () => {
    const n = createNav('media')
    n.go('lib:3')
    n.go('media/a')
    expect(n.back()).toBe('lib:3')
    expect(n.back()).toBe('media')
    expect(n.forward()).toBe('lib:3')
    expect(n.forward()).toBe('media/a')
  })
})

describe('home and folder pages', () => {
  it('round-trips through the hash', () => {
    expect(toHash(HOME)).toBe('#/home')
    expect(fromHash('#/home')).toBe(HOME)
    expect(toHash('item:media/Movies/日本 #1')).toBe('#/i/media/Movies/%E6%97%A5%E6%9C%AC%20%231')
    expect(fromHash(toHash('item:media/Movies/日本 #1'))).toBe('item:media/Movies/日本 #1')
    expect(fromHash('#/i/')).toBe('')
  })
  it('up from a folder page is the folder that holds it', () => {
    expect(parentOf('item:media/Movies/Item A')).toBe('media/Movies')
    expect(parentOf(HOME)).toBeNull()
  })
  it('folder events reach the folder page', () => {
    expect(affectsListing('media/Movies/Item A', 'item:media/Movies/Item A')).toBe(true)
    expect(affectsListing('media', HOME)).toBe(false)
  })
})

describe('childToward', () => {
  it('points at the child on the way to a deeper path', () => {
    expect(childToward('Demo/Movies', 'Demo/Movies/Film/Extras')).toBe('Demo/Movies/Film')
    expect(childToward('Demo', 'Demo/Movies')).toBe('Demo/Movies')
  })
  it('is null when the path is not inside', () => {
    expect(childToward('Demo/Movies', 'Demo/Music/Album')).toBeNull()
    expect(childToward('Demo/Mov', 'Demo/Movies/Film')).toBeNull()
    expect(childToward('', 'Demo')).toBeNull()
  })
})

describe('statistics page', () => {
  it('has a hash of its own and goes up to My list', () => {
    expect(toHash(STATS)).toBe('#/stats')
    expect(fromHash('#/stats')).toBe(STATS)
    expect(parentOf(STATS)).toBe(FAVORITES)
  })
})

it('keeps the list of bookmarks in the address', () => {
  expect(toHash(BOOKMARKS)).toBe('#/bookmarks')
  expect(fromHash('#/bookmarks')).toBe(BOOKMARKS)
  expect(isListPage(BOOKMARKS)).toBe(true)
})
