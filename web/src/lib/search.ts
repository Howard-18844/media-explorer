import type { SearchParams, TermKind, TermList } from './api'

export type CreditKind = Exclude<TermKind, 'tag' | 'month'>
export type Filters = {
  kinds: string[] // [] = everything
  tags: string[]
  notTags: string[]
  terms: { kind: CreditKind; name: string }[] // people, circles and series: all of them
  released: string // '2025-08' or '2025', '': any time
  watched: '' | 'yes' | 'no'
  favorite: boolean
  stars: number // at least this many, 0: any
  here: boolean
}
export const NO_FILTERS: Filters = { kinds: [], tags: [], notTags: [], terms: [], released: '', watched: '', favorite: false, stars: 0, here: false }

// searchActive: the results view shows while there is something to search for. Kinds, "here" and
// watched only narrow a search down; on their own they would list the whole library.
export function searchActive(q: string, f: Filters): boolean {
  return q.trim() !== '' || f.favorite || f.stars > 0 || f.released !== '' || f.tags.length + f.notTags.length + f.terms.length > 0
}

// searchParams: the request for the current box and filters; `folder` is the open folder ('' if none).
export function searchParams(q: string, f: Filters, folder: string): SearchParams {
  const p: SearchParams = { q: q.trim(), limit: 200 }
  for (const k of ['kinds', 'tags', 'notTags'] as const) if (f[k].length) p[k] = f[k]
  if (f.terms.length) p.terms = f.terms
  if (f.released) p.released = f.released
  if (f.watched) p.watched = f.watched
  if (f.favorite) p.favorite = true
  if (f.stars) p.stars = f.stars
  if (f.here && folder) p.in = folder
  return p
}

// What a search can be narrowed to, in the order a DLsite page lists it.
export const PICKS: { kind: TermKind; list: TermList; label: string }[] = [
  { kind: 'tag', list: 'tags', label: 'Tags' },
  { kind: 'maker', list: 'makers', label: 'Circles & studios' },
  { kind: 'month', list: 'months', label: 'Release date' },
  { kind: 'series', list: 'series', label: 'Series' },
  { kind: 'author', list: 'authors', label: 'Authors' },
  { kind: 'scenario', list: 'scenarios', label: 'Scenario' },
  { kind: 'illust', list: 'illusts', label: 'Illustrators' },
  { kind: 'actor', list: 'actors', label: 'Voice actors & actresses' },
  { kind: 'music', list: 'musics', label: 'Music' },
]

// termState: whether a name is asked for, ruled out, or neither.
export function termState(f: Filters, kind: TermKind, name: string): 'in' | 'out' | '' {
  if (kind === 'month') return f.released === name ? 'in' : ''
  if (kind === 'tag') return f.tags.includes(name) ? 'in' : f.notTags.includes(name) ? 'out' : ''
  return f.terms.some((t) => t.kind === kind && t.name === name) ? 'in' : ''
}

// dropTerm: the filters without a name, however it was asked for.
export function dropTerm(f: Filters, kind: TermKind, name: string): Filters {
  const without = (l: string[]) => l.filter((x) => x !== name)
  if (kind === 'month') return { ...f, released: '' }
  if (kind === 'tag') return { ...f, tags: without(f.tags), notTags: without(f.notTags) }
  return { ...f, terms: f.terms.filter((t) => t.kind !== kind || t.name !== name) }
}

function addTerm(f: Filters, kind: TermKind, name: string): Filters {
  if (kind === 'month') return { ...f, released: name }
  return kind === 'tag' ? { ...f, tags: [...f.tags, name] } : { ...f, terms: [...f.terms, { kind, name }] }
}

// cycleTerm: a tap adds a name; on a tag the next one rules it out; the last one clears it.
export function cycleTerm(f: Filters, kind: TermKind, name: string): Filters {
  const s = termState(f, kind, name)
  const next = dropTerm(f, kind, name)
  if (s === '') return addTerm(next, kind, name)
  return s === 'in' && kind === 'tag' ? { ...next, notTags: [...next.notTags, name] } : next
}

// onlyTerm: the filters for "show everything with this name" (a chip on a work's page).
export function onlyTerm(f: Filters, kind: TermKind, name: string): Filters {
  return addTerm({ ...NO_FILTERS, kinds: f.kinds }, kind, name)
}

// SEARCH_DEBOUNCE_MS: the delay between the last keystroke and the request.
export const SEARCH_DEBOUNCE_MS = 200
