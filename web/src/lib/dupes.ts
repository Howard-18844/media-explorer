import type { Copy, DupeGroup } from './files'

// What can be chosen in a group of copies: all but one, and that one on a connected drive.
export function canChoose(g: DupeGroup, chosen: Set<string>, path: string): boolean {
  if (g.copies.find((c) => c.path === path)?.offline) return false
  return g.copies.some((c) => c.path !== path && !c.offline && !chosen.has(c.path))
}

export type Keep = 'oldest' | 'newest'
// pick chooses all copies but one in every group: the oldest or the newest stays.
export function pick(groups: DupeGroup[], keep: Keep): Set<string> {
  const out = new Set<string>()
  for (const g of groups) {
    const here = g.copies.filter((c) => !c.offline)
    const by = (a: Copy, b: Copy) => (keep === 'oldest' ? a.mtime - b.mtime : b.mtime - a.mtime) || a.path.length - b.path.length
    for (const c of [...here].sort(by).slice(1)) out.add(c.path)
  }
  return out
}

export const chosenSize = (groups: DupeGroup[], chosen: Set<string>) =>
  groups.reduce((s, g) => s + g.copies.reduce((t, c) => t + (chosen.has(c.path) ? c.total : 0), 0), 0)
