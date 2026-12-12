import type { SearchParams, TermKind } from './api'

export type Filters = {
  kinds: string[] // [] = everything
  tags: string[]
  notTags: string[]
  actors: string[]
  makers: string[]
  watched: '' | 'yes' | 'no'
  favorite: boolean
  stars: number // at least this many, 0: any
  here: boolean
}
export const NO_FILTERS: Filters = { kinds: [], tags: [], notTags: [], actors: [], makers: [], watched: '', favorite: false, stars: 0, here: false }

// searchActive: the results view shows while there is something to search for. Kinds, "here" and
// watched only narrow a search down; on their own they would list the whole library.
export function searchActive(q: string, f: Filters): boolean {
  return q.trim() !== '' || f.favorite || f.stars > 0 || f.tags.length + f.notTags.length + f.actors.length + f.makers.length > 0
}

// searchParams: the request for the current box and filters; `folder` is the open folder ('' if none).
export function searchParams(q: string, f: Filters, folder: string): SearchParams {
  const p: SearchParams = { q: q.trim(), limit: 200 }
  for (const k of ['kinds', 'tags', 'notTags', 'actors', 'makers'] as const) if (f[k].length) p[k] = f[k]
  if (f.watched) p.watched = f.watched
  if (f.favorite) p.favorite = true
  if (f.stars) p.stars = f.stars
  if (f.here && folder) p.in = folder
  return p
}

const LIST = { tag: 'tags', actor: 'actors', maker: 'makers' } as const
export type PickKind = keyof typeof LIST

// termState: whether a name is asked for, ruled out, or neither.
export function termState(f: Filters, kind: PickKind, name: string): 'in' | 'out' | '' {
  if (f[LIST[kind]].includes(name)) return 'in'
  return kind === 'tag' && f.notTags.includes(name) ? 'out' : ''
}

// cycleTerm: a tap adds a name; on a tag the next one rules it out; the last one clears it.
export function cycleTerm(f: Filters, kind: PickKind, name: string): Filters {
  const without = (l: string[]) => l.filter((x) => x !== name)
  const s = termState(f, kind, name)
  const next = { ...f, [LIST[kind]]: without(f[LIST[kind]]), notTags: kind === 'tag' ? without(f.notTags) : f.notTags }
  if (s === '') return { ...next, [LIST[kind]]: [...next[LIST[kind]], name] }
  if (s === 'in' && kind === 'tag') return { ...next, notTags: [...next.notTags, name] }
  return next
}

// onlyTerm: the filters for "show everything with this name" (a chip on a work's page).
export function onlyTerm(f: Filters, kind: TermKind, name: string): Filters | null {
  return kind === 'series' ? null : { ...NO_FILTERS, kinds: f.kinds, [LIST[kind]]: [name] }
}

// SEARCH_DEBOUNCE_MS: the delay between the last keystroke and the request.
export const SEARCH_DEBOUNCE_MS = 200
