import { beforeEach, describe, expect, it } from 'vitest'
import type { Entry } from './api'
import { kindGroup, ofKinds, readHidden, saveHidden } from './kinds'

const e = (name: string, kind: Entry['kind']) => ({ name, kind }) as Entry
beforeEach(() => localStorage.clear())

describe('kinds', () => {
  it('puts subtitles and readable files together', () => {
    expect(kindGroup(e('a.srt', 'subtitle'))).toBe('text')
    expect(kindGroup(e('台本.PDF', 'other'))).toBe('text')
    expect(kindGroup(e('a.zip', 'other'))).toBe('other')
    expect(kindGroup(e('a.txt', 'dir'))).toBe('dir')
  })
  it('leaves out hidden kinds and is the same list when none are', () => {
    const l = [e('d', 'dir'), e('a.mp3', 'audio'), e('b.jpg', 'image')]
    expect(ofKinds(l, [])).toBe(l)
    expect(ofKinds(l, ['image', 'dir']).map((x) => x.name)).toEqual(['a.mp3'])
  })
  it('is remembered, and ignores what it does not know', () => {
    saveHidden(['image', 'other'])
    expect(readHidden()).toEqual(['image', 'other'])
    localStorage.setItem('me.hiddenKinds', 'x,video,')
    expect(readHidden()).toEqual(['video'])
  })
})
