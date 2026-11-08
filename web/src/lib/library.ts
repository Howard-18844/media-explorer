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

export function visibleEntries(entries: Entry[], hideOffline: boolean): Entry[] {
  return hideOffline ? entries.filter((e) => !e.offline) : entries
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
