import { describe, expect, it } from 'vitest'
import type { Entry } from './api'
import { phoneLang, phoneQueue, phoneSubs } from './phone'
import type { SubTrack } from './subtitles'

const entry = (id: number, kind: Entry['kind']): Entry => ({ id, name: `${id}.mkv`, path: `d/${id}.mkv`, kind, size: 10 * id, mtime: 5, durationMs: 1000 })
const file: SubTrack = { id: 'f7', label: 'English (SRT)', lang: 'en', format: 'srt', url: '/api/subtitle/7' }
const inside: SubTrack = { id: 's0', label: 'Japanese', lang: 'ja', format: 'ass', url: '/x' }

describe('the phone player', () => {
  it('gets only the videos, in playing order', () => {
    const q = [entry(1, 'video'), entry(2, 'audio'), entry(3, 'video'), entry(4, 'video')]
    const r = phoneQueue(q, 3, [0, 3, 2, 1], (e) => e.id * 100)
    expect(r.items.map((x) => x.url)).toEqual(['/api/file/1', '/api/file/4', '/api/file/3'])
    expect(r).toMatchObject({ index: 1, whole: false })
    expect(r.items[0]).toMatchObject({ path: 'd/1.mkv', key: 'd/1.mkv|10|5', positionMs: 100 })
  })
  it('stops at a song, which the page plays', () => {
    const q = [entry(1, 'video'), entry(2, 'audio'), entry(3, 'video'), entry(4, 'video')]
    expect(phoneQueue(q, 0, null, () => 0).items).toHaveLength(1)
    expect(phoneQueue(q, 3, null, () => 0)).toMatchObject({ index: 1, whole: false })
    expect(phoneQueue(q.slice(2), 0, null, () => 0).whole).toBe(true)
  })
  it('gets subtitle files, the wanted one turned on', () => {
    expect(phoneSubs([file, inside], null, 'en')).toEqual([{ url: '/api/subtitle/7', name: 'English (SRT)', lang: 'en', on: true }])
    expect(phoneSubs([file, inside], null, 'ja')[0].on).toBe(false)
    expect(phoneSubs([file], null, 'off')[0].on).toBe(false)
  })
  it('is told the language to pick inside the video', () => {
    expect(phoneLang([file, inside], null, 'ja')).toBe('ja')
    expect(phoneLang([file, inside], null, 'off')).toBe('off')
    expect(phoneLang([], null, 'zh')).toBe('zh')
    expect(phoneLang([], null, null)).toBe('')
  })
})
