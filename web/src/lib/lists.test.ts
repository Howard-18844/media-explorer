import { describe, expect, it } from 'vitest'
import { HISTORY, PLAYLISTS, affectsListing, folderOf, fromHash, isListPage, parentOf, playlistLoc, toHash } from './nav'
import { nextIndex, prevIndex, shuffled } from './playlist'
import { NO_FILTERS, searchActive, searchQuery } from './search'

describe('queue order', () => {
  it('shuffles every track once, the current one first', () => {
    for (let n = 0; n < 20; n++) {
      const o = shuffled(6, 3)
      expect(o[0]).toBe(3)
      expect([...o].sort()).toEqual([0, 1, 2, 3, 4, 5])
    }
    expect(shuffled(0, -1)).toEqual([])
  })
  it('follows the shuffled order and goes round when repeating', () => {
    const o = [2, 0, 1]
    expect(nextIndex(2, 3, o)).toBe(0)
    expect(nextIndex(1, 3, o)).toBe(-1)
    expect(nextIndex(1, 3, o, true)).toBe(2)
    expect(nextIndex(2, 3, null, true)).toBe(0)
    expect(nextIndex(0, 1, null, true)).toBe(0)
    expect(nextIndex(-1, 3, null, true)).toBe(-1)
  })
  it('goes back the way it came', () => {
    const o = [2, 0, 1]
    expect(prevIndex(1, 3, 0, o)).toEqual({ index: 0, restart: false })
    expect(prevIndex(2, 3, 0, o)).toEqual({ index: 2, restart: true })
    expect(prevIndex(1, 3, 10, o)).toEqual({ index: 1, restart: true })
  })
})

describe('list pages', () => {
  it('have addresses of their own and no folder', () => {
    for (const loc of [PLAYLISTS, HISTORY, playlistLoc(12)]) {
      expect(fromHash(toHash(loc))).toBe(loc)
      expect(isListPage(loc)).toBe(true)
      expect(folderOf(loc)).toBe('')
      expect(affectsListing('media/a', loc)).toBe(false)
    }
    expect(parentOf(playlistLoc(12))).toBe(PLAYLISTS)
    expect(parentOf(HISTORY)).toBeNull()
    expect(isListPage('media/:pl')).toBe(false)
  })
})

it('stars alone are a search', () => {
  const f = { ...NO_FILTERS, stars: { from: 4, to: 0 } }
  expect(searchActive('', f)).toBe(true)
  expect(searchQuery('', f, '')).toContain('stars=4')
})
