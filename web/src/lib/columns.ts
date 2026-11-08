import type { SortBy } from './sort'

export type Column = { label: string; width: string; by?: SortBy; right?: boolean }

const BASE: Column[] = [
  { label: 'Name', width: 'minmax(220px, 1fr)', by: 'name' },
  { label: 'Type', width: '110px', by: 'kind' },
  { label: 'Size', width: '90px', by: 'size', right: true },
  { label: 'Date modified', width: '170px', by: 'mtime' },
  { label: 'Resolution', width: '110px', by: 'resolution' },
  { label: 'Duration', width: '80px', by: 'duration', right: true },
]

// Library views add Date added and a Location column (the root or drive name), so same-named
// items can be told apart.
const LIBRARY: Column[] = [
  { label: 'Date added', width: '170px', by: 'added' },
  { label: 'Location', width: '120px' },
]

export function detailColumns(inLibrary: boolean): Column[] {
  return inLibrary ? [...BASE, ...LIBRARY] : BASE
}
