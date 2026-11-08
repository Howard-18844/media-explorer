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
