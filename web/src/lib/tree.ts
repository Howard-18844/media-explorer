import type { Entry, FolderData } from './api'
import { blockedTags } from './blocked.svelte'

// The tracks of a work with its subfolders. The server sends them as one list in the order they
// play; here it becomes folders within folders again, which also only differ in what is open.

export type TreeNode = { entry: Entry; children: TreeNode[]; files: number; ms: number }

// shownTracks: the tracks of a folder, with the folders they are in for a work; without what has a
// tag the user never wants to see. tracksOf: only what plays.
export const shownTracks = (d: FolderData): Entry[] => blockedTags.seen(d.tree ?? d.tracks)
export const tracksOf = (d: FolderData): Entry[] => shownTracks(d).filter((e) => e.kind !== 'dir')

export function treeOf(list: Entry[]): TreeNode[] {
  const top: TreeNode[] = []
  const above: TreeNode[] = [] // the folders the current place is in
  for (const entry of list) {
    while (above.length && !entry.path.startsWith(above[above.length - 1].entry.path + '/')) above.pop()
    const node: TreeNode = { entry, children: [], files: 0, ms: 0 }
    ;(above.length ? above[above.length - 1].children : top).push(node)
    if (entry.kind === 'dir') above.push(node)
    else for (const a of above) { a.files++; a.ms += entry.durationMs ?? 0 }
  }
  return top
}

// openAtFirst: what is open on a first visit. A work whose tracks are all in folders (a trailer
// beside them does not count) shows the first of them, which is also what plays first.
export function openAtFirst(nodes: TreeNode[]): string[] {
  const dir = nodes.some((n) => n.entry.kind === 'audio') ? undefined : nodes.find((n) => n.entry.kind === 'dir')
  return dir ? [dir.entry.path, ...openAtFirst(dir.children)] : []
}

// foldersAbove: the folders to open so that path is seen.
export function foldersAbove(list: Entry[], path: string | null | undefined): string[] {
  return path ? list.filter((e) => e.kind === 'dir' && path.startsWith(e.path + '/')).map((e) => e.path) : []
}

// What was left open, for the works opened last.
const KEY = 'me.openFolders'
const MAX = 150
type Kept = [work: string, open: string[]][]
function read(): Kept {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '[]')
    return Array.isArray(v) ? v.filter((x) => Array.isArray(x) && typeof x[0] === 'string' && Array.isArray(x[1])) : []
  } catch { return [] }
}
export const openIn = (work: string): string[] | undefined => read().find(([w]) => w === work)?.[1]
export function keepOpen(work: string, open: string[]) {
  try { localStorage.setItem(KEY, JSON.stringify([[work, open], ...read().filter(([w]) => w !== work)].slice(0, MAX))) } catch { /* private mode */ }
}
