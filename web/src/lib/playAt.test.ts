import { describe, expect, it, vi } from 'vitest'
import { api, type Entry } from './api'
import { player } from './player.svelte'
import type { SubTrack } from './subtitles'

describe('playAt', () => {
  it('keeps the newest wish while the tracks are still loading', async () => {
    let answer!: (t: SubTrack[]) => void
    vi.spyOn(api, 'subtitles').mockReturnValue(new Promise((r) => (answer = r)))
    vi.spyOn(api, 'play').mockReturnValue(new Promise(() => {}))
    vi.spyOn(api, 'subtitleText').mockResolvedValue('WEBVTT\n')
    const song = { id: 1, path: 'a/b.mp3', name: 'b.mp3', kind: 'audio', size: 1, mtime: 1 } as Entry
    const source = { folder: '', title: '' }
    void player.playAt(song, 0, 'a1', source)
    void player.playAt(song, 5000, 'a2', source)
    const track = (id: string) => ({ id, label: id, format: 'lrc', url: '/' + id }) as SubTrack
    answer([track('f9'), track('a1'), track('a2')])
    await vi.waitFor(() => expect(player.subId).toBe('a2'))
  })
})
