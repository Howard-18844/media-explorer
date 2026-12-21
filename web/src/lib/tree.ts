import type { Entry, FolderData } from './api'

// The tracks of a work with its subfolders. The server sends them as one list in the order they
// play; here it becomes folders within folders again, which also only differ in what is open.

export type TreeNode = { entry: Entry; children: TreeNode[]; files: number; ms: number }

export const tracksOf = (d: FolderData): Entry[] => d.tree?.filter((e) => e.kind !== 'dir') ?? d.tracks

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

// openAtFirst: what is open on a first visit. A lone folder says nothing closed, and with nothing
// but folders the first one is what is played first.
export function openAtFirst(nodes: TreeNode[]): string[] {
  const n = nodes[0]
  return n && n.entry.kind === 'dir' ? [n.entry.path, ...openAtFirst(n.children)] : []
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
