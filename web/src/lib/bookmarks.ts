import type { Entry } from './api'

// Bookmarks: moments in songs and videos, with a note. What needs no page or player is here.
export type Bookmark = { id: number; path: string; atMs: number; note: string }
export type Marked = { entry: Entry; marks: Bookmark[] }

// insert keeps the bookmarks of one file in the order of their times.
export function insert(list: Bookmark[], b: Bookmark): Bookmark[] {
  return [...list.filter((x) => x.id !== b.id), b].sort((x, y) => x.atMs - y.atMs || x.id - y.id)
}

// paired is each bookmark with its file, in the order given; one whose file is not named is dropped.
export function paired(marks: Bookmark[], entries: Entry[]): { entry: Entry; mark: Bookmark }[] {
  const at = new Map(entries.map((e) => [e.path, e]))
  return marks.flatMap((mark) => (at.has(mark.path) ? [{ entry: at.get(mark.path)!, mark }] : []))
}

// byTrack groups them under their files, in the order the files first come up.
export function byTrack(marks: Bookmark[], entries: Entry[]): Marked[] {
  const out = new Map<string, Marked>()
  for (const { entry, mark } of paired(marks, entries)) {
    const g = out.get(entry.path)
    if (g) g.marks.push(mark)
    else out.set(entry.path, { entry, marks: [mark] })
  }
  return [...out.values()]
}

// addsBookmark: the key is a plain B outside anything typed into. A slider or a box to tick that
// kept the focus after a click takes no letters.
export function addsBookmark(e: { key: string; ctrlKey: boolean; metaKey: boolean; altKey: boolean; shiftKey: boolean; repeat: boolean; target: unknown }): boolean {
  if (e.key.toLowerCase() !== 'b' || e.ctrlKey || e.metaKey || e.altKey || e.shiftKey || e.repeat) return false
  const t = e.target as { tagName?: string; type?: string; isContentEditable?: boolean } | null
  if (t?.tagName === 'INPUT') return /^(range|checkbox|radio|button|submit|reset|file|color|image)$/.test(t.type ?? '')
  return !(t && (/^(TEXTAREA|SELECT)$/.test(t.tagName ?? '') || t.isContentEditable))
}
