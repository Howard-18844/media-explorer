import { describe, it, expect } from 'vitest'
import { affectsLibrary, defaultSort, visibleEntries, TYPE_ICONS, libViewKey, tileBadges, offlineMessage, inVolume, togglePick, formatBytes } from './library'
import type { Library, Entry } from './api'

const lib = (rel: string, root = 'media'): Library => ({
  id: 1, name: 'L', type: 'movies', icon: '', folders: [{ root, rel, path: root + '/' + rel, state: 'ok' }],
})

describe('affectsLibrary', () => {
  it('uses the subtree rule', () => {
    expect(affectsLibrary('media/Movies/x', lib('Movies'))).toBe(true)
    expect(affectsLibrary('media/Movies', lib('Movies'))).toBe(true)
    expect(affectsLibrary('media/Movies 2/x', lib('Movies'))).toBe(false)
    expect(affectsLibrary('other/Movies/x', lib('Movies'))).toBe(false)
  })
  it('empty rel covers the whole root', () => {
    expect(affectsLibrary('media/anything/deep', lib(''))).toBe(true)
    expect(affectsLibrary('media', lib(''))).toBe(true)
    expect(affectsLibrary('mediax/a', lib(''))).toBe(false)
  })
})

describe('defaultSort', () => {
  it('photos newest first, others by name', () => {
    expect(defaultSort('photos')).toEqual({ sort: 'mtime', order: 'desc' })
    for (const t of ['movies', 'tv', 'music', 'mixed'] as const) expect(defaultSort(t)).toEqual({ sort: 'name', order: 'asc' })
  })
})

describe('visibleEntries', () => {
  const es = [{ name: 'a', offline: true }, { name: 'b' }] as Entry[]
  it('drops offline only when asked', () => {
    expect(visibleEntries(es, false)).toHaveLength(2)
    expect(visibleEntries(es, true).map((e) => e.name)).toEqual(['b'])
    const seen = es.map((e, i) => ({ ...e, watched: i === 1 }))
    expect(visibleEntries(seen, false, true).map((e) => e.name)).toEqual(['a'])
    expect(visibleEntries(seen, true, true)).toEqual([])
  })
})

describe('TYPE_ICONS', () => {
  it('covers every type', () => {
    expect(Object.keys(TYPE_ICONS).sort()).toEqual(['mixed', 'movies', 'music', 'photos', 'tv'])
  })
})

describe('libViewKey', () => {
  it('is per library', () => {
    expect(libViewKey(3)).toBe('me.libview.3')
  })
})

describe('tileBadges', () => {
  const on = { name: 'a', location: 'media' } as Entry
  const off = { name: 'b', location: 'USB1', offline: true } as Entry
  it('shows no location in a folder view', () => {
    expect(tileBadges(on, false)).toEqual({ offline: false })
    expect(tileBadges(off, false)).toEqual({ offline: true })
    expect('location' in tileBadges(on, false)).toBe(false)
  })
  it('shows the location in a library', () => {
    expect(tileBadges(on, true)).toEqual({ location: 'media', offline: false })
    expect(tileBadges(off, true)).toEqual({ location: 'USB1', offline: true })
  })
})

describe('offlineMessage', () => {
  it('names the drive', () => {
    expect(offlineMessage('USB1')).toBe('Drive offline: USB1. Reconnect it to open this.')
  })
})

describe('inVolume', () => {
  it('matches folders on a removable drive by label', () => {
    expect(inVolume('drives/USB1', 'drives', 'USB1')).toBe(true)
    expect(inVolume('drives/USB1/Films/x', 'drives', 'USB1')).toBe(true)
    expect(inVolume('drives/USB10/Films', 'drives', 'USB1')).toBe(false)
    expect(inVolume('drives', 'drives', 'USB1')).toBe(false)
  })
  it('a normal root is one volume', () => {
    expect(inVolume('media/Movies', 'media', '')).toBe(true)
    expect(inVolume('media', 'media', '')).toBe(true)
    expect(inVolume('mediax/a', 'media', '')).toBe(false)
  })
})

describe('togglePick', () => {
  it('adding a parent drops its picked descendants', () => {
    expect(togglePick(['media/Movies/A', 'media/Music'], 'media/Movies')).toEqual(['media/Music', 'media/Movies'])
  })
  it('adding a descendant of a picked path is a no-op', () => {
    const l = ['media/Movies']
    expect(togglePick(l, 'media/Movies/A')).toEqual(l)
  })
  it('a sibling with a shared prefix is independent', () => {
    expect(togglePick(['media/Movies'], 'media/Movies 2')).toEqual(['media/Movies', 'media/Movies 2'])
    expect(togglePick(['media/Movies 2'], 'media/Movies')).toEqual(['media/Movies 2', 'media/Movies'])
  })
  it('toggling a picked path removes it', () => {
    expect(togglePick(['media/Movies', 'media/Music'], 'media/Movies')).toEqual(['media/Music'])
  })
})

describe('formatBytes', () => {
  it('formats with a unit', () => {
    expect(formatBytes(1.8e12)).toBe('1.8 TB')
    expect(formatBytes(512e9)).toBe('512 GB')
  })
  it('is empty for unknown', () => {
    expect(formatBytes(0)).toBe('')
  })
})
