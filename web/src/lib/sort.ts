import type { Entry } from './api'

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

export type SortBy = 'name' | 'size' | 'mtime' | 'kind'

export function sortEntries(e: Entry[], by: SortBy, order: 'asc' | 'desc'): Entry[] {
  const dir = order === 'asc' ? 1 : -1
  const cmp = (a: Entry, b: Entry): number => {
    let r = 0
    if (by === 'size') r = a.size - b.size
    else if (by === 'mtime') r = a.mtime - b.mtime
    else if (by === 'kind') r = collator.compare(a.kind, b.kind)
    if (r === 0) r = collator.compare(a.name, b.name)
    return r * dir
  }
  const dirs = e.filter((x) => x.kind === 'dir').sort(cmp)
  const rest = e.filter((x) => x.kind !== 'dir').sort(cmp)
  return [...dirs, ...rest]
}
