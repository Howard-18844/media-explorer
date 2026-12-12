import { describe, it, expect } from 'vitest'
import { NO_FILTERS, cycleTerm, onlyTerm, searchActive, searchParams, termState } from './search'

describe('search', () => {
  it('is active with text or something to look for', () => {
    expect(searchActive('  ', NO_FILTERS)).toBe(false)
    expect(searchActive('cat', NO_FILTERS)).toBe(true)
    expect(searchActive('', { ...NO_FILTERS, tags: ['Comedy'] })).toBe(true)
    expect(searchActive('', { ...NO_FILTERS, actors: ['A'] })).toBe(true)
    expect(searchActive('', { ...NO_FILTERS, favorite: true })).toBe(true)
    expect(searchActive('', { ...NO_FILTERS, kinds: ['video'], watched: 'no' })).toBe(false)
  })
  it('builds the request', () => {
    expect(searchParams(' cat ', NO_FILTERS, 'media/a')).toEqual({ q: 'cat', limit: 200 })
    expect(searchParams('x', { ...NO_FILTERS, kinds: ['video'], tags: ['t'], notTags: ['u'], watched: 'no', here: true }, 'media/a')).toEqual({
      q: 'x', limit: 200, kinds: ['video'], tags: ['t'], notTags: ['u'], watched: 'no', in: 'media/a',
    })
    expect(searchParams('x', { ...NO_FILTERS, here: true }, '')).toEqual({ q: 'x', limit: 200 })
  })
  it('cycles a tag through wanted, ruled out and off', () => {
    let f = cycleTerm(NO_FILTERS, 'tag', 'a')
    expect(termState(f, 'tag', 'a')).toBe('in')
    f = cycleTerm(f, 'tag', 'a')
    expect(termState(f, 'tag', 'a')).toBe('out')
    expect(f.tags).toEqual([])
    f = cycleTerm(f, 'tag', 'a')
    expect(f).toEqual(NO_FILTERS)
  })
  it('cycles a person through wanted and off', () => {
    const f = cycleTerm(NO_FILTERS, 'actor', 'a')
    expect(f.actors).toEqual(['a'])
    expect(cycleTerm(f, 'actor', 'a')).toEqual(NO_FILTERS)
  })
  it('a chip replaces the other filters', () => {
    expect(onlyTerm({ ...NO_FILTERS, tags: ['x'], kinds: ['dir'] }, 'maker', 'm')).toEqual({ ...NO_FILTERS, kinds: ['dir'], makers: ['m'] })
    expect(onlyTerm(NO_FILTERS, 'series', 's')).toBeNull()
  })
})
