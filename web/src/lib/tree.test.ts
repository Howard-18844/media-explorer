import { beforeEach, describe, expect, it } from 'vitest'
import type { Entry, FolderData } from './api'
import { foldersAbove, keepOpen, openAtFirst, openIn, shownTracks, tracksOf, treeOf } from './tree'

const e = (path: string, kind: Entry['kind'] = 'audio', durationMs = 10): Entry => ({ id: 1, name: path, path, kind, size: 0, mtime: 0, durationMs })
const list = [e('W/0.mp4', 'video'), e('W/mp3', 'dir'), e('W/mp3/1.mp3'), e('W/mp3/x', 'dir'), e('W/mp3/x/2.mp3'), e('W/mp3 b', 'dir'), e('W/mp3 b/3.mp3')]

describe('treeOf', () => {
  it('puts folders within folders and adds up what is in them', () => {
    const t = treeOf(list)
    expect(t.map((n) => n.entry.path)).toEqual(['W/0.mp4', 'W/mp3', 'W/mp3 b'])
    expect(t[1]).toMatchObject({ files: 2, ms: 20 })
    expect(t[1].children.map((n) => n.entry.path)).toEqual(['W/mp3/1.mp3', 'W/mp3/x'])
    expect(t[2]).toMatchObject({ files: 1 })
  })
  it('keeps a plain list as it is', () => expect(treeOf([e('W/1'), e('W/2')]).map((n) => n.children)).toEqual([[], []]))
})

it('plays the tracks in the order shown', () => {
  expect(tracksOf({ tracks: [], tree: list } as unknown as FolderData).map((t) => t.path)).toEqual(['W/0.mp4', 'W/mp3/1.mp3', 'W/mp3/x/2.mp3', 'W/mp3 b/3.mp3'])
  expect(tracksOf({ tracks: [e('W/1')] } as unknown as FolderData)).toHaveLength(1)
})

describe('what is open', () => {
  beforeEach(() => localStorage.clear())
  it('starts with the first folder when the tracks are all in folders', () => {
    expect(openAtFirst(treeOf(list))).toEqual(['W/mp3'])
    expect(openAtFirst(treeOf([e('W/1.mp3'), e('W/x', 'dir'), e('W/x/2.mp3')]))).toEqual([])
    expect(openAtFirst(treeOf([e('W/a', 'dir'), e('W/a/b', 'dir'), e('W/a/b/1.mp3')]))).toEqual(['W/a', 'W/a/b'])
  })
  it('opens the way to a track', () => {
    expect(foldersAbove(list, 'W/mp3/x/2.mp3')).toEqual(['W/mp3', 'W/mp3/x'])
    expect(foldersAbove(list, null)).toEqual([])
  })
  it('is remembered for each work, everything closed too', () => {
    expect(openIn('W')).toBeUndefined()
    keepOpen('W', ['W/mp3'])
    keepOpen('V', [])
    expect(openIn('W')).toEqual(['W/mp3'])
    expect(openIn('V')).toEqual([])
    for (let i = 0; i < 160; i++) keepOpen('w' + i, [])
    expect(openIn('W')).toBeUndefined() // the ones longest ago go
  })
  it('survives a broken store', () => {
    localStorage.setItem('me.openFolders', '{"x":1}')
    expect(openIn('W')).toBeUndefined()
    localStorage.setItem('me.openFolders', 'x')
    keepOpen('W', ['a'])
    expect(openIn('W')).toEqual(['a'])
  })
})

it('leaves out what has a blocked tag, folder and all', () => {
  const b = (path: string, kind = 'audio') => ({ path, kind, blocked: true }) as Entry
  const d = { tracks: [], tree: [e('W/1'), b('W/x', 'dir'), b('W/x/2')] } as unknown as FolderData
  expect(shownTracks(d).map((t) => t.path)).toEqual(['W/1'])
})
