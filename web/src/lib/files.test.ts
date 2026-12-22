import { describe, expect, it } from 'vitest'
import type { Entry } from './api'
import { onDrive, failures, movedEntries, movedPath, nameParts, told } from './files'

const e = (path: string, p: Partial<Entry> = {}) => ({ id: 1, name: path.slice(path.lastIndexOf('/') + 1), path, kind: 'audio', size: 1, mtime: 1, ...p }) as Entry

describe('after a change', () => {
  it('paths follow, with everything below, and never a namesake', () => {
    const done = [{ from: 'M/a', to: 'M/b' }]
    expect(movedPath('M/a', done)).toBe('M/b')
    expect(movedPath('M/a/x/1.mp3', done)).toBe('M/b/x/1.mp3')
    expect(movedPath('M/ab', done)).toBe('M/ab')
    expect(movedPath('M/a/1', [{ from: 'M/a' }])).toBeNull()
    // What is in a folder, and then the folder.
    expect(movedPath('M/a/1', [{ from: 'M/a/1', to: 'M/1' }, { from: 'M/a' }])).toBe('M/1')
  })
  it('a list loses what left its folder', () => {
    const l = [e('M/a/1.mp3'), e('M/a/2.mp3', { label: 'Two' }), e('M/a/3.mp3')]
    const done = [{ from: 'M/a/1.mp3', to: 'M/1.mp3' }, { from: 'M/a/2.mp3', to: 'M/a/zwei.mp3' }, { from: 'M/a/3.mp3' }]
    expect(movedEntries(l, done, 'M/a').map((x) => [x.name, x.label])).toEqual([['zwei.mp3', undefined]])
    expect(movedEntries(l, done, null).map((x) => x.path)).toEqual(['M/1.mp3', 'M/a/zwei.mp3'])
    expect(movedEntries(l, [{ from: 'M/x', to: 'M/y' }], 'M/a')).toBe(l)
  })
  it('names a copy without its drive', () => {
    expect(onDrive({ path: 'Movies/a/b.mkv', drive: 'Movies' })).toBe('a/b.mkv')
    expect(onDrive({ path: 'drives/T7/a/b.mkv', drive: 'T7' })).toBe('a/b.mkv')
    expect(onDrive({ path: 'Movies/Movies/b.mkv', drive: 'Movies' })).toBe('Movies/b.mkv')
  })
  it('says it in one line', () => {
    expect(told('delete', 1, 'a')).toBe('“a” moved to Delete')
    expect(told('rename', 3, 'a')).toBe('Renamed 3 items')
    const f = (name: string, error: string) => ({ path: name, name, error })
    expect(failures([f('a', 'No.')])).toBe('“a”: No.')
    expect(failures([f('a', 'No.'), f('b', 'No.')])).toBe('2 were left as they are. No.')
  })
  it('keeps the ending of a file apart', () => {
    expect(nameParts('01 はじめに.mp3', false)).toEqual({ stem: '01 はじめに', ext: '.mp3' })
    expect(nameParts('v1.0 final', true)).toEqual({ stem: 'v1.0 final', ext: '' })
    expect(nameParts('.hidden', false).ext).toBe('')
    expect(nameParts('Mr. Big thing', false).ext).toBe('')
  })
})
