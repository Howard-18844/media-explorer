import { describe, expect, it } from 'vitest'
import { trackNames } from './audioTracks'

describe('trackNames', () => {
  const list = [
    { n: 0, lang: 'ja', codec: 'aac', channels: 6 },
    { n: 1, lang: 'en', codec: 'aac', channels: 2, title: 'Commentary' },
    { n: 2, codec: 'ac3', channels: 1, title: 'Director' },
  ]
  it('says language, layout and title', () => {
    expect(trackNames(list)).toEqual(['Japanese · 5.1', 'English · Stereo · Commentary', 'Track 3 · Mono · Director'])
  })
  it('can leave out the titles', () => {
    expect(trackNames(list, true)[2]).toBe('Track 3 · Mono')
  })
  it('tells equal names apart', () => {
    expect(trackNames([{ n: 0, lang: 'en', codec: 'aac', channels: 2 }, { n: 1, lang: 'en', codec: 'ac3', channels: 2 }]))
      .toEqual(['English · Stereo · AAC 1', 'English · Stereo · AC3 2'])
  })
  it('does not fail on an odd language code', () => {
    expect(trackNames([{ n: 0, lang: 'x!', codec: 'aac' }])).toEqual(['x!'])
  })
})
