import { describe, it, expect } from 'vitest'
import { affectsLibrary, defaultSort, visibleEntries, TYPE_ICONS } from './library'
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
  })
})

describe('TYPE_ICONS', () => {
  it('covers every type', () => {
    expect(Object.keys(TYPE_ICONS).sort()).toEqual(['mixed', 'movies', 'music', 'photos', 'tv'])
  })
})
