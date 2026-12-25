import { tagName, tagWords } from './tagWords.svelte'
import { msg, t as tx, locale } from './i18n.svelte'
import { call, type SearchResult, type TermCount, type TermKind, type TermList, type TermLists } from './api'
import { SORT_LABELS, type SortBy } from './sort'

export type CreditKind = Exclude<TermKind, 'tag' | 'month'>
export type Age = 'all' | 'r15' | 'r18' | 'unknown'
export type Progress = 'new' | 'started' | 'finished'
export type Range = { from: number; to: number } // both ends included, 0: open
export type Filters = {
  kinds: string[] // [] = everything
  tags: string[]
  notTags: string[]
  terms: { kind: CreditKind; name: string }[] // people, circles and series
  any: ('tag' | 'actor')[] // where one of the chosen names is enough; of circles and the like it always is
  released: string[] // '2025-08' or '2025': one of them
  ages: Age[]
  langs: string[]
  stars: Range // the user's
  rating: Range // DLsite's
  minutes: Range
  progress: Progress[]
  subs: boolean
  favorite: boolean
  here: boolean
}
const ANY: Range = { from: 0, to: 0 }
export const NO_FILTERS: Filters = {
  kinds: [], tags: [], notTags: [], terms: [], any: [], released: [], ages: [], langs: [],
  stars: ANY, rating: ANY, minutes: ANY, progress: [], subs: false, favorite: false, here: false,
}
export type SearchSort = { by: SortBy; order: 'asc' | 'desc'; seed: string }

const isSet = (r: Range) => r.from > 0 || r.to > 0

// searchActive: the results view shows while there is something to search for. Kinds and "here"
// only narrow a search down; on their own they would list the whole library.
export function searchActive(q: string, f: Filters): boolean {
  return q.trim() !== '' || f.favorite || f.subs || isSet(f.stars) || isSet(f.rating) || isSet(f.minutes) ||
    f.tags.length + f.notTags.length + f.terms.length + f.released.length + f.ages.length + f.langs.length + f.progress.length > 0
}

// searchQuery: the request for the current box, filters and order; `folder` is the open folder ('' if none).
export function searchQuery(q: string, f: Filters, folder: string, sort?: SearchSort, showBlocked = false): string {
  const p = new URLSearchParams()
  if (q.trim()) p.set('q', q.trim())
  const each = (key: string, list: string[]) => list.forEach((v) => p.append(key, v))
  if (f.kinds.length) p.set('kind', f.kinds.join())
  each('tag', f.tags)
  each('notag', f.notTags)
  for (const t of f.terms) p.append(t.kind, t.name)
  // Nothing has two circles, and asking for two series means either.
  const any = [...f.any, ...PICKS.map((x) => x.kind).filter((k) => k !== 'tag' && k !== 'actor' && k !== 'month')]
    .filter((k) => (k === 'tag' ? f.tags.length : f.terms.filter((t) => t.kind === k).length) > 1)
  if (any.length) p.set('any', any.join())
  each('released', f.released)
  each('age', f.ages)
  each('lang', f.langs)
  for (const k of ['stars', 'rating', 'minutes'] as const) {
    if (f[k].from) p.set(k, String(f[k].from))
    if (f[k].to) p.set(k + 'To', String(f[k].to))
  }
  if (f.progress.length) p.set('progress', f.progress.join())
  if (f.subs) p.set('subs', '1')
  if (f.favorite) p.set('favorite', '1')
  if (f.here && folder) p.set('in', folder)
  if (sort && (sort.by !== 'name' || sort.order !== 'asc')) {
    p.set('sort', sort.by)
    p.set('order', sort.order)
    if (sort.by === 'random') p.set('seed', sort.seed)
  }
  if (showBlocked) p.set('blocked', 'show')
  p.set('limit', '200')
  return p.toString()
}

// total counts everything that matches, hidden what was left out for a blocked tag.
export type Found = SearchResult & { total: number; hidden?: number }
// search: signal calls it off, on the server too.
export const search = (query: string, signal?: AbortSignal) => call<Found>('GET', '/api/search?' + query, undefined, signal)

// allTerms: everything to filter by, with how many works each has.
export type AllTerms = TermLists & { ages: TermCount[]; langs: TermCount[] }
export const allTerms = () => call<AllTerms>('GET', '/api/terms')

// ---- searches kept under a name ----

export type SavedSearch = { id: number; name: string; search: unknown }
export const savedSearches = {
  list: () => call<SavedSearch[]>('GET', '/api/searches'),
  save: (name: string, q: string, filters: Filters) => call<SavedSearch>('PUT', '/api/searches', { name, search: { q, filters } }),
  remove: (id: number) => call<void>('DELETE', `/api/searches/${id}`),
}

// opened reads a kept search back. It may be from another version of the page: what is not
// understood is left out.
export function opened(s: unknown): { q: string; filters: Filters } {
  const o = (v: unknown) => (v && typeof v === 'object' ? (v as Record<string, unknown>) : {})
  const { q, filters } = o(s)
  const f = o(filters)
  const list = (v: unknown) => (Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string' && x !== '') : [])
  const oneOf = <T extends string>(v: unknown, of: readonly T[]) => list(v).filter((x): x is T => (of as readonly string[]).includes(x))
  const num = (v: unknown) => (typeof v === 'number' && v > 0 && Number.isFinite(v) ? v : 0)
  const range = (v: unknown): Range => ({ from: num(o(v).from), to: num(o(v).to) })
  return {
    q: typeof q === 'string' ? q : '',
    filters: {
      kinds: oneOf(f.kinds, KINDS.map((k) => k.v)), tags: list(f.tags), notTags: list(f.notTags),
      terms: (Array.isArray(f.terms) ? f.terms : []).map(o)
        .filter((t) => typeof t.name === 'string' && PICKS.some((p) => p.kind === t.kind && p.kind !== 'tag' && p.kind !== 'month'))
        .map((t) => ({ kind: t.kind as CreditKind, name: t.name as string })),
      any: oneOf(f.any, ['tag', 'actor'] as const), released: list(f.released).filter((r) => /^\d{4}(-\d{2}){0,2}$/.test(r)),
      ages: oneOf(f.ages, AGES.map((a) => a.v)), langs: list(f.langs), stars: range(f.stars), rating: range(f.rating), minutes: range(f.minutes),
      progress: oneOf(f.progress, PROGRESS.map((x) => x.v)), subs: f.subs === true, favorite: f.favorite === true, here: f.here === true,
    },
  }
}

// ---- the rule of a playlist that fills itself ----

// Rule: the parameters of a search, and how much of what it finds, in which order.
export type Rule = { search: Record<string, string | string[]>; sort?: SortBy; desc?: boolean; limit: number; shuffle?: boolean }
export type RuleOrder = { sort: SortBy; desc: boolean; limit: number; shuffle: boolean }

export function ruleOf(q: string, f: Filters, folder: string, how: RuleOrder): Rule {
  const p = new URLSearchParams(searchQuery(q, f, folder))
  p.delete('limit')
  const search: Rule['search'] = {}
  for (const k of new Set(p.keys())) {
    const v = p.getAll(k)
    search[k] = v.length > 1 ? v : v[0]
  }
  return { search, sort: how.sort, desc: how.desc, limit: how.limit, ...(how.shuffle ? { shuffle: true } : {}) }
}

// fromRule: a rule as the search page holds it; folder is the one it is limited to ('' is none).
export function fromRule(rule: Rule): { q: string; filters: Filters; folder: string } {
  const s = rule.search ?? {}
  const all = (k: string) => [s[k] ?? []].flat()
  const one = (k: string) => all(k)[0] ?? ''
  const range = (from: string, to: string) => ({ from: Number(one(from)) || 0, to: Number(one(to)) || 0 })
  const split = (k: string) => one(k).split(',')
  const terms = PICKS.filter((p) => p.kind !== 'tag' && p.kind !== 'month').flatMap((p) => all(p.kind).map((name) => ({ kind: p.kind, name })))
  return {
    ...opened({ q: one('q'), filters: {
      kinds: split('kind'), tags: all('tag'), notTags: all('notag'), terms, any: split('any'), released: all('released'), ages: all('age'), langs: all('lang'),
      stars: range('stars', 'starsTo'), rating: range('rating', 'ratingTo'), minutes: range('minutes', 'minutesTo'), progress: split('progress'),
      subs: one('subs') === '1', favorite: one('favorite') === '1', here: one('in') !== '',
    } }),
    folder: one('in'),
  }
}

// ruleWords: what a rule asks for, filter by filter; folder is how its folder is called.
export function ruleWords(rule: Rule, folder: (path: string) => string): string[] {
  const { q, filters, folder: path } = fromRule(rule)
  const by = SORT_LABELS.find((x) => x.by === (rule.sort ?? 'name'))
  const order = rule.shuffle || rule.sort === 'random' ? tx('Shuffled, a new order each day')
    : tx('Sort by') + tx(': ') + (by ? tx(by.label) : '') + (rule.desc ? ' ↓' : ' ↑')
  return [
    q && `“${q}”`,
    ...applied({ ...filters, here: false }).map((a) => (a.out ? tx('Not ') : '') + a.label),
    path && tx('In {name}', { name: folder(path) }),
    order,
    tx('at most {n}', { n: rule.limit }),
  ].filter(Boolean) as string[]
}

// ---- what there is to choose ----

export const KINDS = [
  { v: 'dir', label: msg('Folders') }, { v: 'video', label: msg('Videos') }, { v: 'audio', label: msg('Audio') },
  { v: 'image', label: msg('Pictures') }, { v: 'subtitle', label: msg('Subtitles') }, { v: 'other', label: msg('Other files') },
]
export const AGES: { v: Age; label: string }[] = [
  { v: 'all', label: msg('All ages') }, { v: 'r15', label: 'R-15' }, { v: 'r18', label: msg('Adults only') }, { v: 'unknown', label: msg('Not known') },
]
export const PROGRESS: { v: Progress; label: string }[] = [
  { v: 'new', label: msg('Not started') }, { v: 'started', label: msg('In progress') }, { v: 'finished', label: msg('Finished') },
]
export const LENGTHS: { label: string; r: Range }[] = [
  { label: msg('Up to 10 min'), r: { from: 0, to: 10 } }, { label: msg('10 to 30 min'), r: { from: 10, to: 30 } }, { label: msg('30 to 60 min'), r: { from: 30, to: 60 } },
  { label: msg('1 to 2 h'), r: { from: 60, to: 120 } }, { label: msg('2 h or more'), r: { from: 120, to: 0 } },
]
// What a search can be narrowed to, in the order a DLsite page lists it.
export const PICKS: { kind: TermKind; list: TermList; label: string }[] = [
  { kind: 'tag', list: 'tags', label: msg('Tags') },
  { kind: 'actor', list: 'actors', label: msg('Voices') },
  { kind: 'maker', list: 'makers', label: msg('Circles') },
  { kind: 'month', list: 'months', label: msg('Released') },
  { kind: 'series', list: 'series', label: msg('Series') },
  { kind: 'author', list: 'authors', label: msg('Authors') },
  { kind: 'scenario', list: 'scenarios', label: msg('Scenario') },
  { kind: 'illust', list: 'illusts', label: msg('Illustrators') },
  { kind: 'music', list: 'musics', label: msg('Music') },
]


export function langLabel(code: string): string {
  try { return new Intl.DisplayNames([locale()], { type: 'language' }).of(code) ?? code } catch { return code }
}

// ---- changing the filters ----

// toggled adds a value to a list, or takes it out.
export const toggled = <T>(list: T[], v: T): T[] => (list.includes(v) ? list.filter((x) => x !== v) : [...list, v])

// termState: whether a name is asked for, ruled out, or neither.
export function termState(f: Filters, kind: TermKind, name: string): 'in' | 'out' | '' {
  if (kind === 'month') return f.released.includes(name) ? 'in' : ''
  if (kind === 'tag') return f.tags.includes(name) ? 'in' : f.notTags.includes(name) ? 'out' : ''
  return f.terms.some((t) => t.kind === kind && t.name === name) ? 'in' : ''
}

// dropTerm: the filters without a name, however it was asked for.
export function dropTerm(f: Filters, kind: TermKind, name: string): Filters {
  const without = (l: string[]) => l.filter((x) => x !== name)
  if (kind === 'month') return { ...f, released: without(f.released) }
  if (kind === 'tag') return { ...f, tags: without(f.tags), notTags: without(f.notTags) }
  return { ...f, terms: f.terms.filter((t) => t.kind !== kind || t.name !== name) }
}

export function addTerm(f: Filters, kind: TermKind, name: string): Filters {
  const g = dropTerm(f, kind, name)
  if (kind === 'month') return { ...g, released: [...g.released, name] }
  return kind === 'tag' ? { ...g, tags: [...g.tags, name] } : { ...g, terms: [...g.terms, { kind, name }] }
}

// cycleTerm: a tap adds a name; on a tag the next one rules it out; the last one clears it.
export function cycleTerm(f: Filters, kind: TermKind, name: string): Filters {
  const s = termState(f, kind, name)
  if (s === '') return addTerm(f, kind, name)
  const next = dropTerm(f, kind, name)
  return s === 'in' && kind === 'tag' ? { ...next, notTags: [...next.notTags, name] } : next
}

// onlyTerm: the filters for "show everything with this name" (a chip on a work's page).
export function onlyTerm(f: Filters, kind: TermKind, name: string): Filters {
  return addTerm({ ...NO_FILTERS, kinds: f.kinds }, kind, name)
}

function rangeText(r: Range, unit = ''): string {
  if (r.from && r.to) return r.from === r.to ? `${r.from}${unit}` : `${r.from} to ${r.to}${unit}`
  return r.from ? tx('{n} or more', { n: `${r.from}${unit}` }) : tx('up to {n}', { n: `${r.to}${unit}` })
}

// applied: the filters in use one by one, each with what is left without it.
export type Applied = { key: string; label: string; out?: boolean; section: Section; without: Filters }
export function applied(f: Filters): Applied[] {
  const out: Applied[] = []
  const add = (section: Section, key: string, label: string, without: Partial<Filters>, not = false) =>
    out.push({ key: section + ':' + key, label, section, without: { ...f, ...without }, ...(not ? { out: true } : {}) })
  const section = (k: TermKind): Section => (k === 'tag' || k === 'actor' || k === 'maker' ? k : 'more')
  for (const n of f.tags) add('tag', n, tagName(n), dropTerm(f, 'tag', n))
  for (const n of f.notTags) add('tag', 'not ' + n, tagName(n), dropTerm(f, 'tag', n), true)
  for (const t of f.terms) add(section(t.kind), t.kind + ' ' + t.name, t.name, dropTerm(f, t.kind, t.name))
  if (isSet(f.stars)) add('rating', 'stars', tx('My stars') + tx(': ') + rangeText(f.stars), { stars: ANY })
  if (isSet(f.rating)) add('rating', 'dlsite', 'DLsite: ' + rangeText(f.rating), { rating: ANY })
  for (const a of f.ages) add('age', a, a === 'unknown' ? tx('Age not known') : tx(AGES.find((x) => x.v === a)!.label), { ages: toggled(f.ages, a) })
  for (const l of f.langs) add('lang', l, langLabel(l), { langs: toggled(f.langs, l) })
  for (const p of f.progress) add('progress', p, tx(PROGRESS.find((x) => x.v === p)!.label), { progress: toggled(f.progress, p) })
  if (isSet(f.minutes)) {
    const known = LENGTHS.find((l) => l.r.from === f.minutes.from && l.r.to === f.minutes.to)
    add('length', 'length', (known ? tx(known.label) : undefined) ?? rangeText(f.minutes, tx(' min')), { minutes: ANY })
  }
  for (const r of f.released) add('more', r, r, dropTerm(f, 'month', r))
  for (const k of f.kinds) add('kind', k, tx(KINDS.find((x) => x.v === k)?.label ?? k), { kinds: toggled(f.kinds, k) })
  if (f.favorite) add('more', 'favorite', tx('Favourites'), { favorite: false })
  if (f.subs) add('more', 'subs', tx('Has subtitles'), { subs: false })
  if (f.here) add('more', 'here', tx('This folder only'), { here: false })
  return out
}
export type Section = 'tag' | 'actor' | 'maker' | 'rating' | 'age' | 'lang' | 'progress' | 'length' | 'kind' | 'more' | 'saved'

// suggestions: names that contain what is being typed, the best known first. fold makes the
// spellings of a character one.
export type Suggestion = TermCount & { kind: TermKind; what: string }
export function suggestions(q: string, terms: AllTerms, fold: (s: string) => string, max = 8): Suggestion[] {
  const f = fold(q.trim())
  if (!f) return []
  const out: (Suggestion & { rank: number })[] = []
  for (const p of PICKS) {
    if (p.kind === 'month') continue
    for (const t of terms[p.list]) {
      const all = (p.kind === 'tag' ? [...tagWords.all(t.name), t.alt ?? ''] : [t.name, t.alt ?? '']).map(fold)
      if (all.some((n) => n.includes(f))) out.push({ ...t, kind: p.kind, what: tx(p.label), rank: all.some((n) => n === f) ? 2 : all.some((n) => n.startsWith(f)) ? 1 : 0 })
    }
  }
  return out.sort((a, b) => b.rank - a.rank || b.count - a.count).slice(0, max).map(({ rank: _, ...s }) => s)
}

// SEARCH_DEBOUNCE_MS: the delay between the last keystroke and the request.
export const SEARCH_DEBOUNCE_MS = 200
