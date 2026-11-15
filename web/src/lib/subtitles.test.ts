import { describe, it, expect } from 'vitest'
import { parseVTT, activeCues, lyricIndex, pickTrack, prefFor, cueText, type SubTrack } from './subtitles'

const VTT = `WEBVTT

1
00:00:01.000 --> 00:00:03.500 line:90%
<i>Hello</i> &amp; welcome

00:02.000 --> 00:04.000
Second
line

00:00:10.000 --> 00:00:09.000
backwards

00:00:20.000 --> 00:00:21.000
<c.yellow></c>
`

describe('parseVTT', () => {
  it('reads cues, strips markup and drops empty ones', () => {
    const c = parseVTT('﻿' + VTT.replace(/\n/g, '\r\n'))
    expect(c).toEqual([
      { start: 1, end: 3.5, text: 'Hello & welcome' },
      { start: 2, end: 4, text: 'Second\nline' },
      { start: 10, end: 10, text: 'backwards' },
    ])
  })
  it('accepts commas and hours over 99', () => {
    expect(parseVTT('WEBVTT\n\n100:00:00,5 --> 100:00:01,25\nx')[0]).toEqual({ start: 360000.5, end: 360001.25, text: 'x' })
  })
  it('decodes numeric entities', () => {
    expect(cueText('&#26085;&#x672C; &bogus;')).toBe('日本 &bogus;')
  })
})

describe('activeCues and lyricIndex', () => {
  const c = parseVTT(VTT)
  it('finds overlapping cues', () => {
    expect(activeCues(c, 0.5)).toEqual([])
    expect(activeCues(c, 2.5).map((x) => x.text)).toEqual(['Hello & welcome', 'Second\nline'])
    expect(activeCues(c, 3.5).map((x) => x.text)).toEqual(['Second\nline'])
    expect(activeCues(c, 50)).toEqual([])
  })
  it('finds a long cue behind many short ones', () => {
    const many = [{ start: 0, end: 500, text: 'sign' }, ...Array.from({ length: 200 }, (_, i) => ({ start: 1 + i, end: 1.5 + i, text: 'l' + i }))]
    expect(activeCues(many, 150.2).map((x) => x.text)).toEqual(['sign', 'l149'])
    expect(activeCues(many, 400).map((x) => x.text)).toEqual(['sign'])
  })
  it('lyrics keep the last line started', () => {
    expect(lyricIndex(c, 0)).toBe(-1)
    expect(lyricIndex(c, 5)).toBe(1)
    expect(lyricIndex(c, 99)).toBe(2)
  })
})

describe('pickTrack', () => {
  const t = (id: string, lang?: string, extra: Partial<SubTrack> = {}): SubTrack => ({ id, label: id, lang, format: 'srt', url: '/' + id, ...extra })
  const tracks = [t('a', 'en', { forced: true }), t('b', 'en'), t('c', 'zh-tw'), t('d', undefined, { default: true })]
  it('follows the remembered language, preferring full tracks', () => {
    expect(pickTrack(tracks, 'en', false)?.id).toBe('b')
    expect(pickTrack(tracks, 'zh-hk', false)?.id).toBe('c')
  })
  it('off stays off; never chosen uses the file default', () => {
    expect(pickTrack(tracks, 'off', false)).toBeNull()
    expect(pickTrack(tracks, null, false)?.id).toBe('d')
    expect(pickTrack([t('x')], null, false)).toBeNull()
  })
  it('on picks a track without a language', () => {
    expect(pickTrack([t('a', 'en', { forced: true }), t('x')], 'on', false)?.id).toBe('x')
  })
  it('lyrics show by default', () => {
    expect(pickTrack([t('l')], null, true)?.id).toBe('l')
    expect(pickTrack([t('l')], 'off', true)).toBeNull()
    expect(pickTrack([t('a'), t('l', undefined, { format: 'lrc' })], null, true)?.id).toBe('l')
  })
  it('prefFor', () => {
    expect(prefFor(null)).toBe('off')
    expect(prefFor(t('x'))).toBe('on')
    expect(prefFor(t('y', 'ja'))).toBe('ja')
  })
})
