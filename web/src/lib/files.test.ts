import { describe, expect, it, vi } from 'vitest'
import { ApiError, type Entry } from './api'
import { filesApi, tasks, canGuess, onDrive, failures, movedEntries, movedPath, nameParts, told } from './files'
import { files } from './files.svelte'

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
  it('shows no guess when the new name is taken', () => {
    const l = [e('M/a.mp3'), e('M/b.mp3')]
    expect(canGuess(l, [{ from: 'M/a.mp3', to: 'M/b.mp3' }])).toBe(false)
    expect(canGuess(l, [{ from: 'M/a.mp3', to: 'M/c.mp3' }])).toBe(true)
    expect(canGuess(l, [{ from: 'M/a.mp3' }])).toBe(true)
  })
  it('a refused change leads a selection back, and no answer is not called a refusal', async () => {
    const seen: unknown[] = []
    files.changed = (done, sure) => { seen.push([done, sure, files.last]); return true }
    const guess = [{ from: 'M/a', to: 'M/b' }]
    await files.run('rename', () => Promise.reject(new ApiError('No.', 400)), guess)
    expect(seen).toEqual([[guess, false, guess], [[], true, [{ from: 'M/b', to: 'M/a' }]]])
    expect(files.said?.text).toBe('Nothing was changed')
    await files.run('rename', () => Promise.reject(new TypeError('Failed to fetch')), guess)
    expect(files.said?.text).toBe('No answer from the server')
    seen.length = 0
    files.changed = (done, sure) => { seen.push([sure, files.last]); return sure }
    await files.run('rename', () => Promise.reject(new ApiError('No.', 400)), guess)
    expect(seen[1]).toEqual([true, []])
  })
  it('waits for work that takes long, and says how far it is', async () => {
    const done = { batch: 5, done: [{ from: 'M/a' }], failed: [] }
    const answers = [{ task: 9, count: 0, total: 2 }, new TypeError('Failed to fetch'), { task: 9, count: 1, total: 2 }, { task: 9, count: 2, total: 2, result: done }]
    const asked: string[] = []
    vi.stubGlobal('fetch', async (u: string) => {
      asked.push(u)
      const a = answers.shift()!
      if (a instanceof Error) throw a
      return new Response(JSON.stringify(a), { status: 200, headers: { 'content-type': 'application/json' } })
    })
    const seen: string[] = []
    const old = { ...tasks }
    tasks.working = (n, t) => seen.push(`${n}/${t}`)
    tasks.wait = 0
    expect(await filesApi.delete(['M/a', 'M/b'])).toEqual(done)
    expect(asked[3]).toContain('/api/files/task?id=9')
    expect(seen).toEqual(['0/2', '0/2', '1/2'])
    Object.assign(tasks, old)
    vi.unstubAllGlobals()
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
