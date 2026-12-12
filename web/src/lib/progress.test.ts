import { describe, it, expect } from 'vitest'
import { countsAsWatched } from './progress'
import { FAVORITES, folderOf, fromHash, isFavorites, parentOf, toHash } from './nav'

describe('countsAsWatched', () => {
  it('needs the last stretch, and most of a short clip', () => {
    expect(countsAsWatched(570_000, 600_000)).toBe(true)
    expect(countsAsWatched(560_000, 600_000)).toBe(false)
    expect(countsAsWatched(10_000, 35_000)).toBe(false)
    expect(countsAsWatched(30_000, 35_000)).toBe(true)
    expect(countsAsWatched(5_000, 0)).toBe(false)
  })
})

describe('favourites location', () => {
  it('round-trips through the address bar and is not a folder', () => {
    expect(fromHash(toHash(FAVORITES))).toBe(FAVORITES)
    expect(isFavorites(FAVORITES)).toBe(true)
    expect(folderOf(FAVORITES)).toBe('')
    expect(parentOf(FAVORITES)).toBeNull()
  })
})
