import { describe, it, expect } from 'vitest'
import { NO_FILTERS, cycleTerm, dropTerm, onlyTerm, searchActive, searchParams, termState } from './search'

describe('search', () => {
  it('is active with text or something to look for', () => {
    expect(searchActive('  ', NO_FILTERS)).toBe(false)
    expect(searchActive('cat', NO_FILTERS)).toBe(true)
    expect(searchActive('', { ...NO_FILTERS, tags: ['Comedy'] })).toBe(true)
    expect(searchActive('', { ...NO_FILTERS, terms: [{ kind: 'actor', name: 'A' }] })).toBe(true)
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
    expect(f.terms).toEqual([{ kind: 'actor', name: 'a' }])
    expect(termState(f, 'author', 'a')).toBe('') // the same name in another role is something else
    expect(cycleTerm(f, 'actor', 'a')).toEqual(NO_FILTERS)
  })
  it('asks for one release date at a time, beside people', () => {
    let f = cycleTerm(cycleTerm(NO_FILTERS, 'month', '2025'), 'month', '2025-08')
    expect(f.released).toBe('2025-08')
    f = cycleTerm(f, 'illust', 'x')
    expect(searchActive('', f)).toBe(true)
    expect(searchParams('', f, '')).toMatchObject({ released: '2025-08', terms: [{ kind: 'illust', name: 'x' }] })
    expect(dropTerm(dropTerm(f, 'month', '2025-08'), 'illust', 'x')).toEqual(NO_FILTERS)
  })
  it('a chip replaces the other filters', () => {
    expect(onlyTerm({ ...NO_FILTERS, tags: ['x'], kinds: ['dir'] }, 'maker', 'm')).toEqual({ ...NO_FILTERS, kinds: ['dir'], terms: [{ kind: 'maker', name: 'm' }] })
    expect(onlyTerm(NO_FILTERS, 'month', '2025-08')).toEqual({ ...NO_FILTERS, released: '2025-08' })
  })
})
