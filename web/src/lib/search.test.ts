import { describe, it, expect } from 'vitest'
import { NO_FILTERS, addTerm, applied, cycleTerm, dropTerm, onlyTerm, opened, searchActive, searchQuery, suggestions, fromRule, ruleOf, ruleWords, termState, type AllTerms, type Filters } from './search'
import { settle } from './sheet'

const F = (f: Partial<Filters>): Filters => ({ ...NO_FILTERS, ...f })
const query = (q: string, f: Filters, folder = '') => decodeURIComponent(searchQuery(q, f, folder)).replace(/&?limit=200$/, '')

describe('search', () => {
  it('is active with text or something to look for', () => {
    expect(searchActive('  ', NO_FILTERS)).toBe(false)
    expect(searchActive('cat', NO_FILTERS)).toBe(true)
    for (const f of [{ tags: ['Comedy'] }, { terms: [{ kind: 'actor' as const, name: 'A' }] }, { favorite: true }, { progress: ['new' as const] },
      { rating: { from: 0, to: 3 } }, { ages: ['all' as const] }, { subs: true }]) expect(searchActive('', F(f))).toBe(true)
    expect(searchActive('', F({ kinds: ['video'], here: true, any: ['tag'] }))).toBe(false)
  })
  it('builds the request', () => {
    expect(query(' cat ', NO_FILTERS, 'media/a')).toBe('q=cat')
    expect(query('x', F({ kinds: ['video', 'audio'], tags: ['t'], notTags: ['u'], progress: ['new', 'started'], here: true }), 'media/a'))
      .toBe('q=x&kind=video,audio&tag=t&notag=u&progress=new,started&in=media/a')
    expect(query('x', F({ here: true }))).toBe('q=x')
    expect(query('', F({ stars: { from: 3, to: 0 }, rating: { from: 4, to: 4.5 }, minutes: { from: 0, to: 10 }, ages: ['r18'], langs: ['ja'], subs: true })))
      .toBe('age=r18&lang=ja&stars=3&rating=4&ratingTo=4.5&minutesTo=10&subs=1')
  })
  it('asks for any or all of several names', () => {
    const two = F({ tags: ['a', 'b'], terms: [{ kind: 'maker', name: 'x' }, { kind: 'maker', name: 'y' }, { kind: 'actor', name: 'z' }] })
    expect(query('', two)).toContain('any=maker')
    expect(query('', { ...two, any: ['tag', 'actor'] })).toContain('any=tag,maker') // one voice: nothing to choose between
  })
  it('sends the order, with the seed of a shuffled one', () => {
    expect(searchQuery('x', NO_FILTERS, '', { by: 'name', order: 'asc', seed: 's' })).toBe('q=x&limit=200')
    expect(searchQuery('x', NO_FILTERS, '', { by: 'rating', order: 'desc', seed: 's' }, true)).toBe('q=x&sort=rating&order=desc&blocked=show&limit=200')
    expect(searchQuery('x', NO_FILTERS, '', { by: 'random', order: 'asc', seed: 's' })).toContain('seed=s')
  })
  it('cycles a tag through wanted, ruled out and off, a person through wanted and off', () => {
    let f = cycleTerm(NO_FILTERS, 'tag', 'a')
    expect(termState(f, 'tag', 'a')).toBe('in')
    f = cycleTerm(f, 'tag', 'a')
    expect(termState(f, 'tag', 'a')).toBe('out')
    expect(cycleTerm(f, 'tag', 'a')).toEqual(NO_FILTERS)
    f = cycleTerm(NO_FILTERS, 'actor', 'a')
    expect(termState(f, 'author', 'a')).toBe('') // the same name in another role is something else
    expect(cycleTerm(f, 'actor', 'a')).toEqual(NO_FILTERS)
  })
  it('takes several release dates', () => {
    const f = cycleTerm(cycleTerm(NO_FILTERS, 'month', '2025'), 'month', '2024-08')
    expect(f.released).toEqual(['2025', '2024-08'])
    expect(dropTerm(f, 'month', '2025').released).toEqual(['2024-08'])
  })
  it('a chip replaces the other filters', () => {
    expect(onlyTerm(F({ tags: ['x'], kinds: ['dir'] }), 'maker', 'm')).toEqual(F({ kinds: ['dir'], terms: [{ kind: 'maker', name: 'm' }] }))
  })
})

describe('the filters in use', () => {
  const all = F({
    kinds: ['video'], tags: ['a'], notTags: ['b'], terms: [{ kind: 'actor', name: 'c' }, { kind: 'series', name: 'd' }], released: ['2025'], ages: ['unknown'], langs: ['ja'],
    stars: { from: 4, to: 0 }, rating: { from: 3, to: 4.5 }, minutes: { from: 15, to: 20 }, progress: ['started'], subs: true, favorite: true, here: true,
  })
  it('are each named and can each be taken away', () => {
    const list = applied(all)
    expect(list.map((a) => a.label)).toEqual(['a', 'b', 'c', 'd', 'My stars: 4 or more', 'DLsite: 3 to 4.5', 'Age not known', 'Japanese', 'In progress', '15 to 20 min',
      '2025', 'Videos', 'Favourites', 'Has subtitles', 'This folder only'])
    expect(new Set(list.map((a) => a.key)).size).toBe(list.length)
    let f = all
    while (applied(f).length) {
      const n = applied(f).length
      f = applied(f)[0].without
      expect(applied(f)).toHaveLength(n - 1)
    }
    expect(f).toEqual(NO_FILTERS)
  })
  it('come back from a saved search as they were', () => {
    expect(opened(JSON.parse(JSON.stringify({ q: 'x', filters: all })))).toEqual({ q: 'x', filters: all })
    expect(opened(null)).toEqual({ q: '', filters: NO_FILTERS })
    expect(opened({ q: 5, filters: { tags: 'no', ages: ['old', 'all'], stars: { from: 'x' }, terms: [{ kind: 'nope', name: 'a' }, null], later: 1 } }))
      .toEqual({ q: '', filters: F({ ages: ['all'] }) })
  })
})

describe('suggestions', () => {
  const t = (name: string, count: number, alt?: string) => ({ name, count, alt })
  const terms = { tags: [t('睡眠', 5, 'Sleep'), t('深い睡眠', 90)], actors: [t('Sleepy', 9)], makers: [], series: [], authors: [], scenarios: [], illusts: [], musics: [], months: [t('2025', 4)], ages: [], langs: [] } as AllTerms
  it('puts the whole name first, then its beginning, then the best known', () => {
    expect(suggestions('睡眠', terms, (s) => s).map((x) => x.name)).toEqual(['睡眠', '深い睡眠'])
    expect(suggestions('sleep', terms, (s) => s.toLowerCase()).map((x) => [x.name, x.what])).toEqual([['睡眠', 'Tags'], ['Sleepy', 'Voices']])
    expect(suggestions(' ', terms, (s) => s)).toEqual([])
  })
  it('a suggestion is added once', () => expect(addTerm(addTerm(NO_FILTERS, 'tag', 'a'), 'tag', 'a').tags).toEqual(['a']))
})

describe('letting go of the filter sheet', () => {
  it('goes to the nearer end, or the way it was flicked', () => {
    expect(settle(40, 200, 0)).toBe(true)
    expect(settle(140, 200, 0)).toBe(false)
    expect(settle(40, 200, 0.8)).toBe(false)
    expect(settle(190, 200, -0.8)).toBe(true)
  })
})

describe('the rule of a smart playlist', () => {
  const how = { sort: 'added' as const, desc: true, limit: 50, shuffle: false }
  const f = F({ kinds: ['audio'], tags: ['a', 'b'], any: ['tag'], terms: [{ kind: 'actor', name: 'V' }], progress: ['new'], minutes: { from: 0, to: 30 }, here: true })

  it('is the parameters of the search', () => {
    expect(ruleOf('x', f, 'media/a', how)).toEqual({
      search: { q: 'x', kind: 'audio', tag: ['a', 'b'], actor: 'V', any: 'tag', progress: 'new', minutesTo: '30', in: 'media/a' },
      sort: 'added', desc: true, limit: 50,
    })
  })
  it('reads back into the same filters', () => {
    expect(fromRule(ruleOf('x', f, 'media/a', how))).toEqual({ q: 'x', filters: f, folder: 'media/a' })
  })
  it('says itself in words', () => {
    const words = ruleWords(ruleOf('', f, 'media/a', { ...how, shuffle: true }), (p) => 'the folder ' + p)
    expect(words).toContain('V')
    expect(words).toContain('In the folder media/a')
    expect(words.slice(-2)).toEqual(['Shuffled, a new order each day', 'at most 50'])
  })
})
