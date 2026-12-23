import { msg } from './i18n.svelte'
import type { Entry } from './api'

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

export type SortBy = 'name' | 'size' | 'mtime' | 'kind' | 'added' | 'duration' | 'resolution' | 'count' | 'tag' | 'stars' | 'rating' | 'released' | 'random'
export type Order = 'asc' | 'desc'

// SORT_LABELS: the sort menu, in menu order.
export const SORT_LABELS: { by: SortBy; label: string }[] = [
  { by: 'name', label: msg('Name') },
  { by: 'added', label: msg('Date added') },
  { by: 'released', label: msg('Release date') },
  { by: 'stars', label: msg('My stars') },
  { by: 'rating', label: msg('DLsite rating') },
  { by: 'duration', label: msg('Duration') },
  { by: 'random', label: msg('Random') },
  { by: 'count', label: msg('Item count') },
  { by: 'tag', label: msg('Tags') },
  { by: 'mtime', label: msg('Date modified') },
  { by: 'size', label: msg('Size') },
  { by: 'kind', label: msg('Type') },
  { by: 'resolution', label: msg('Resolution') },
]

// firstOrder: the order one expects on choosing a sort: the best and the newest on top.
export const firstOrder = (by: SortBy): Order => (['added', 'released', 'stars', 'rating'].includes(by) ? 'desc' : 'asc')

// firstTag: the tag a 'tag' sort uses (the alphabetically first one), or undefined.
export function firstTag(e: Entry): string | undefined {
  if (!e.tags?.length) return undefined
  return [...e.tags].sort(collator.compare)[0]
}

// shuffleKey: a number for a path that looks random but stays the same for one seed.
export function shuffleKey(seed: string, path: string): number {
  let h = 0x811c9dc5
  for (const c of seed + '\0' + path) h = Math.imul(h ^ c.codePointAt(0)!, 0x01000193)
  h = Math.imul(h ^ (h >>> 16), 0x85ebca6b)
  h = Math.imul(h ^ (h >>> 13), 0xc2b2ae35)
  return (h ^ (h >>> 16)) >>> 0
}

// dirsFirst lists folders before files (folder views); library views sort items and files together.
// folderMs: the playing time of folders by id, which a listing does not know.
export function sortEntries(e: Entry[], by: SortBy, order: Order, dirsFirst = true, more: { seed?: string; folderMs?: Record<number, number> } = {}): Entry[] {
  const dir = order === 'asc' ? 1 : -1
  // What has no key goes last in both orders.
  const key = (x: Entry): number | string | undefined => {
    if (by === 'added') return x.added || undefined
    if (by === 'duration') return (x.kind === 'dir' && more.folderMs?.[x.id]) || x.durationMs || undefined
    if (by === 'resolution') return x.width && x.height ? x.width * x.height : undefined
    if (by === 'count') return x.count ?? undefined
    if (by === 'stars') return x.stars || undefined
    if (by === 'rating') return x.work?.rating || undefined
    if (by === 'released') return x.work?.released || undefined
    if (by === 'tag') return firstTag(x)
    if (by === 'size') return x.size
    if (by === 'mtime') return x.mtime
    if (by === 'kind') return x.kind
    return undefined
  }
  const keys = new Map(e.map((x) => [x, by === 'random' ? shuffleKey(more.seed ?? '', x.path) : key(x)]))
  const cmp = (a: Entry, b: Entry): number => {
    const ka = keys.get(a)
    const kb = keys.get(b)
    if (ka === undefined && kb !== undefined) return 1
    if (ka !== undefined && kb === undefined) return -1
    let r = 0
    if (typeof ka === 'number' && typeof kb === 'number') r = ka - kb
    else if (typeof ka === 'string' && typeof kb === 'string') r = collator.compare(ka, kb)
    if (by === 'random') return r
    if (r === 0) r = collator.compare(a.label ?? a.name, b.label ?? b.name)
    return r * dir
  }
  if (!dirsFirst) return [...e].sort(cmp)
  const dirs = e.filter((x) => x.kind === 'dir').sort(cmp)
  const rest = e.filter((x) => x.kind !== 'dir').sort(cmp)
  return [...dirs, ...rest]
}

// ---- what was chosen, per place: 'folders' (all of them together), a library, 'search', … ----

const kept = new Map<string, string>() // covers unavailable storage
function read(key: string): string | null {
  try { return localStorage.getItem(key) ?? kept.get(key) ?? null } catch { return kept.get(key) ?? null }
}
function write(key: string, v: string) {
  kept.set(key, v)
  try { localStorage.setItem(key, v) } catch { /* storage unavailable */ }
}

export function readSort(place: string): { by: SortBy; order: Order } | null {
  const [by, order] = (read('me.sort.' + place) ?? '').split(' ')
  return SORT_LABELS.some((s) => s.by === by) && (order === 'asc' || order === 'desc') ? { by: by as SortBy, order } : null
}
export const keepSort = (place: string, by: SortBy, order: Order) => write('me.sort.' + place, by + ' ' + order)

// The shuffled order stays until shuffled again, also after a reload.
export function readSeed(): string {
  return read('me.shuffleSeed') ?? newSeed()
}
export function newSeed(): string {
  const s = Math.floor(Math.random() * 1e9).toString(36)
  write('me.shuffleSeed', s)
  return s
}
