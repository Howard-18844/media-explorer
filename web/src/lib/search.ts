import type { SearchParams } from './api'

export type Filters = { kind: string; tag: string; here: boolean }
export const NO_FILTERS: Filters = { kind: '', tag: '', here: false }

// searchActive: the results view shows while there is text or a tag to search for.
export function searchActive(q: string, f: Filters): boolean {
  return q.trim() !== '' || f.tag !== ''
}

// searchParams: the request for the current box and filters; `folder` is the open folder ('' if none).
export function searchParams(q: string, f: Filters, folder: string): SearchParams {
  const p: SearchParams = { q: q.trim(), limit: 200 }
  if (f.kind) p.kind = f.kind
  if (f.tag) p.tag = f.tag
  if (f.here && folder) p.in = folder
  return p
}

// SEARCH_DEBOUNCE_MS: the delay between the last keystroke and the request.
export const SEARCH_DEBOUNCE_MS = 200
