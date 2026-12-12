import type { Entry, Library, LibraryType } from './api'

export type { Library, LibraryFolder, LibraryType, LibraryView, Volume } from './api'

export const TYPE_ICONS: Record<LibraryType, string> = {
  movies: '🎬',
  tv: '📺',
  music: '🎵',
  photos: '🖼',
  mixed: '📚',
}

export function defaultSort(t: LibraryType): { sort: 'name' | 'mtime'; order: 'asc' | 'desc' } {
  return t === 'photos' ? { sort: 'mtime', order: 'desc' } : { sort: 'name', order: 'asc' }
}

export function visibleEntries(entries: Entry[], hideOffline: boolean, hideWatched = false): Entry[] {
  return hideOffline || hideWatched ? entries.filter((e) => !(hideOffline && e.offline) && !(hideWatched && e.watched)) : entries
}

// affectsLibrary: eventPath ("<root>/<rel>") lies in the subtree of any folder of lib.
export function affectsLibrary(eventPath: string, lib: Library): boolean {
  return lib.folders.some((f) => {
    if (f.rel === '') return eventPath === f.root || eventPath.startsWith(f.root + '/')
    const base = f.root + '/' + f.rel
    return eventPath === base || eventPath.startsWith(base + '/')
  })
}

// libViewKey is the localStorage key of a library's chosen view.
export function libViewKey(id: number): string {
  return 'me.libview.' + id
}

// tileBadges: the source badge shows only in library views; offline mirrors the entry.
export function tileBadges(e: Entry, inLibrary: boolean): { location?: string; offline: boolean } {
  const b: { location?: string; offline: boolean } = { offline: !!e.offline }
  if (inLibrary && e.location) b.location = e.location
  return b
}

export function offlineMessage(location: string): string {
  return `Drive offline: ${location}. Reconnect it to open this.`
}

// inVolume: path ("<root>/<rel>") is on the volume (root, rel) — the volume's top folder or below.
export function inVolume(path: string, root: string, rel: string): boolean {
  const base = rel ? root + '/' + rel : root
  return path === base || path.startsWith(base + '/')
}

const under = (path: string, base: string) => path.startsWith(base + '/')

// togglePick: un-picks a picked path; otherwise picks it, dropping its picked descendants.
// A path below an already-picked folder is already covered, so it is a no-op.
export function togglePick(picked: string[], path: string): string[] {
  if (picked.includes(path)) return picked.filter((p) => p !== path)
  if (picked.some((p) => under(path, p))) return picked
  return [...picked.filter((p) => !under(p, path)), path]
}

// formatBytes: "1.8 TB", "512 GB"; '' when the size is unknown.
export function formatBytes(n: number): string {
  if (!n || n < 0) return ''
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let i = 0
  while (n >= 1000 && i < units.length - 1) {
    n /= 1000
    i++
  }
  const v = n >= 100 || i === 0 ? Math.round(n) : Math.round(n * 10) / 10
  return `${v} ${units[i]}`
}
