import type { Entry } from './api'

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

export type SortBy = 'name' | 'size' | 'mtime' | 'kind' | 'added' | 'duration' | 'resolution' | 'count' | 'tag'

// SORT_LABELS: the sort menu, in menu order.
export const SORT_LABELS: { by: SortBy; label: string }[] = [
  { by: 'name', label: 'Name' },
  { by: 'added', label: 'Date added' },
  { by: 'count', label: 'Item count' },
  { by: 'tag', label: 'Tags' },
  { by: 'mtime', label: 'Date modified' },
  { by: 'size', label: 'Size' },
  { by: 'kind', label: 'Type' },
  { by: 'duration', label: 'Duration' },
  { by: 'resolution', label: 'Resolution' },
]

// firstTag: the tag a 'tag' sort uses (the alphabetically first one), or undefined.
export function firstTag(e: Entry): string | undefined {
  if (!e.tags?.length) return undefined
  return [...e.tags].sort(collator.compare)[0]
}

// dirsFirst lists folders before files (folder views); library views sort items and files together.
export function sortEntries(e: Entry[], by: SortBy, order: 'asc' | 'desc', dirsFirst = true): Entry[] {
  const dir = order === 'asc' ? 1 : -1
  const key = (x: Entry): number | undefined => {
    if (by === 'added') return x.added || undefined
    if (by === 'duration') return x.durationMs || undefined
    if (by === 'resolution') return x.width && x.height ? x.width * x.height : undefined
    if (by === 'count') return x.count ?? undefined
    return undefined
  }
  const cmp = (a: Entry, b: Entry): number => {
    let r = 0
    if (by === 'tag') {
      // Untagged entries go last in both orders.
      const ta = firstTag(a)
      const tb = firstTag(b)
      if (ta === undefined && tb !== undefined) return 1
      if (ta !== undefined && tb === undefined) return -1
      if (ta !== undefined && tb !== undefined) r = collator.compare(ta, tb)
      if (r === 0) r = collator.compare(a.label ?? a.name, b.label ?? b.name)
      return r * dir
    }
    if (by === 'count' || by === 'added' || by === 'duration' || by === 'resolution') {
      const ka = key(a)
      const kb = key(b)
      if (ka === undefined && kb !== undefined) return 1
      if (ka !== undefined && kb === undefined) return -1
      if (ka !== undefined && kb !== undefined) r = ka - kb
      if (r === 0) r = collator.compare(a.label ?? a.name, b.label ?? b.name)
      return r * dir
    }
    if (by === 'size') r = a.size - b.size
    else if (by === 'mtime') r = a.mtime - b.mtime
    else if (by === 'kind') r = collator.compare(a.kind, b.kind)
    if (r === 0) r = collator.compare(a.label ?? a.name, b.label ?? b.name)
    return r * dir
  }
  if (!dirsFirst) return [...e].sort(cmp)
  const dirs = e.filter((x) => x.kind === 'dir').sort(cmp)
  const rest = e.filter((x) => x.kind !== 'dir').sort(cmp)
  return [...dirs, ...rest]
}
