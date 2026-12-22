import type { SortBy } from './sort'

export type ColumnId = 'name' | 'folder' | 'kind' | 'duration' | 'size' | 'mtime' | 'resolution' | 'added' | 'location'
export type Column = { id: ColumnId; label: string; px: number; by?: SortBy; right?: boolean; grow?: boolean }

const ALL: Record<ColumnId, Column> = {
  name: { id: 'name', label: 'Name', px: 220, by: 'name', grow: true },
  folder: { id: 'folder', label: 'Folder', px: 150, grow: true },
  kind: { id: 'kind', label: 'Type', px: 88, by: 'kind' },
  duration: { id: 'duration', label: 'Duration', px: 72, by: 'duration', right: true },
  size: { id: 'size', label: 'Size', px: 72, by: 'size', right: true },
  mtime: { id: 'mtime', label: 'Date modified', px: 128, by: 'mtime' },
  resolution: { id: 'resolution', label: 'Resolution', px: 88, by: 'resolution' },
  added: { id: 'added', label: 'Date added', px: 128, by: 'added' },
  location: { id: 'location', label: 'Location', px: 110 },
}

// folder: one folder. library: from many places, with the drive each is on. below: a folder and
// everything under it, with the folder each file is in.
export type ListKind = 'folder' | 'library' | 'below'
const ORDER: Record<ListKind, ColumnId[]> = {
  folder: ['name', 'kind', 'duration', 'size', 'mtime', 'resolution'],
  library: ['name', 'kind', 'duration', 'size', 'mtime', 'resolution', 'added', 'location'],
  below: ['name', 'folder', 'kind', 'duration', 'mtime', 'size', 'resolution'],
}
// What goes first when there is no room for all of them.
const SPARE: ColumnId[] = ['resolution', 'added', 'size', 'folder', 'location', 'kind', 'mtime', 'duration']

export const COL_GAP = 16
export const ROW_PAD = 12

// detailColumns: the columns of a list that fit into width, so it never scrolls sideways.
export function detailColumns(list: ListKind, width = Infinity): Column[] {
  let cols = ORDER[list].map((id) => ALL[id])
  const needs = () => cols.reduce((s, c) => s + c.px, 0) + COL_GAP * (cols.length - 1) + 2 * ROW_PAD
  for (const id of SPARE) {
    if (needs() <= width) break
    cols = cols.filter((c) => c.id !== id)
  }
  return cols
}

export const gridColumns = (cols: Column[]) =>
  cols.map((c) => (c.grow ? `minmax(0, ${c.id === 'name' ? 3 : 1.4}fr)` : c.px + 'px')).join(' ')
