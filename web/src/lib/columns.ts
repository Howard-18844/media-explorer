import { msg } from './i18n.svelte'
import type { SortBy } from './sort'

export type ColumnId = 'name' | 'kind' | 'duration' | 'size' | 'mtime' | 'resolution' | 'added' | 'location'
export type Column = { id: ColumnId; label: string; px: number; by?: SortBy; right?: boolean; grow?: boolean }

const ALL: Record<ColumnId, Column> = {
  name: { id: 'name', label: msg('Name'), px: 220, by: 'name', grow: true },
  kind: { id: 'kind', label: msg('Type'), px: 88, by: 'kind' },
  duration: { id: 'duration', label: msg('Duration'), px: 72, by: 'duration', right: true },
  size: { id: 'size', label: msg('Size'), px: 72, by: 'size', right: true },
  mtime: { id: 'mtime', label: msg('Date modified'), px: 128, by: 'mtime' },
  resolution: { id: 'resolution', label: msg('Resolution'), px: 88, by: 'resolution' },
  added: { id: 'added', label: msg('Date added'), px: 128, by: 'added' },
  location: { id: 'location', label: msg('Location'), px: 110 },
}

// folder: one folder. library: from many places, with the drive each is on. below: a folder and
// everything under it; the folder each file is in stands under its name.
export type ListKind = 'folder' | 'library' | 'below'
const ORDER: Record<ListKind, ColumnId[]> = {
  folder: ['name', 'kind', 'duration', 'size', 'mtime', 'resolution'],
  library: ['name', 'kind', 'duration', 'size', 'mtime', 'resolution', 'added', 'location'],
  below: ['name', 'kind', 'duration', 'mtime', 'size', 'resolution'],
}
// What goes first when there is no room for all of them.
const SPARE: ColumnId[] = ['resolution', 'added', 'size', 'location', 'kind', 'mtime', 'duration']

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
  cols.map((c) => (c.grow ? 'minmax(0, 1fr)' : c.px + 'px')).join(' ')
