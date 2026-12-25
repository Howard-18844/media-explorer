// Finding the moment in a song or video where words are said (GET /api/lines).
import { call, type Entry } from './api'

export type Line = {
  entry: Entry
  startMs: number
  endMs: number
  text: string
  before?: string
  after?: string
  marks: [number, number][] // of the words in text, in characters
  track: string
}
export type Lines = { results: Line[]; total: number; more?: boolean; indexed: number; left: number }

export function searchLines(q: string, folder: string, showBlocked: boolean, signal?: AbortSignal) {
  const p = new URLSearchParams({ q: q.trim() })
  if (folder) p.set('in', folder)
  if (showBlocked) p.set('blocked', 'show')
  return call<Lines>('GET', '/api/lines?' + p.toString(), undefined, signal)
}

// parts splits text at the marks: every second part is a found word.
export function parts(text: string, marks: [number, number][]): string[] {
  const c = Array.from(text) // the server counts characters, not UTF-16 units
  const out: string[] = []
  let at = 0
  for (const [from, to] of marks) {
    out.push(c.slice(at, from).join(''), c.slice(from, to).join(''))
    at = to
  }
  out.push(c.slice(at).join(''))
  return out
}

// byFile keeps the lines of one file together, files in the order they first appear.
export function byFile(lines: Line[]): { entry: Entry; lines: Line[] }[] {
  const groups = new Map<number, { entry: Entry; lines: Line[] }>()
  for (const l of lines) {
    let g = groups.get(l.entry.id)
    if (!g) groups.set(l.entry.id, (g = { entry: l.entry, lines: [] }))
    g.lines.push(l)
  }
  for (const g of groups.values()) g.lines.sort((a, b) => a.startMs - b.startMs)
  return [...groups.values()]
}
