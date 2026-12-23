import { readFileSync } from 'node:fs'
import { afterEach, expect, it } from 'vitest'
import { PRESETS } from './soundWords'
import { playerText, say, sayTrack, ZH } from './playerText.svelte'

afterEach(() => playerText.set('en'))

it('switches, remembers, and leaves unknown words alone', () => {
  expect(say('Rotate')).toBe('Rotate')
  playerText.toggle()
  expect(say('Rotate')).toBe('旋轉')
  expect(say('some server message')).toBe('some server message')
  expect(localStorage.getItem('me.playerLang')).toBe('zh')
  playerText.toggle()
  expect(say('Rotate')).toBe('Rotate')
})

it('turns what the server adds to a subtitle label, not its name', () => {
  expect(sayTrack('Track 2 · forced (embedded)')).toBe('Track 2 · forced (embedded)')
  playerText.set('zh')
  expect(sayTrack('Track 2 · forced (embedded)')).toBe('字幕 2 · 強制（內嵌）')
  expect(sayTrack('日本語 · Signs (embedded)')).toBe('日本語 · Signs（內嵌）')
})

it('has Chinese for every word the player shows', () => {
  const read = (f: string) => readFileSync(`src/${f}`, 'utf8')
  const used = new Set<string>()
  for (const f of ['PlayerBar', 'PlayerMore', 'PlayerStage', 'MarkButtons', 'Stars', 'BarPanel', 'SoundPanel', 'SoundControls', 'EqEditor', 'SubsLook', 'HearingDialog', 'HearingChart', 'HearingTones', 'HearingMatch', 'SoundSettings', 'SubsPanel', 'FloatingLine', 'FloatingLyrics']) {
    for (const call of read(`components/${f}.svelte`).matchAll(/say\(([^()]*(?:\([^()]*\))?[^()]*)\)/g))
      for (const m of call[1].matchAll(/'((?:[^'\\]|\\.)+)'|"([^"]+)"/g)) used.add(m[1] ?? m[2])
  }
  // Messages are kept in English and turned when shown.
  for (const m of read('lib/player.svelte.ts').matchAll(/'([A-Z][^'\n]* [^'\n]*\.)'|"([A-Z][^"\n]* [^"\n]*\.)"/g))
    used.add((m[1] ?? m[2]).replace('\\u2019', '\u2019'))
  // Words kept in a table and turned where they are shown.
  for (const f of ['SoundControls', 'HearingDialog', 'HearingMatch', 'SubsLook', 'SubsPanel'])
    for (const m of read(`components/${f}.svelte`).matchAll(/(?:TITLES|TEXT)[^=\n]* = \{([\s\S]*?)\}/g))
      for (const w of m[1].matchAll(/: '([^']+)'/g)) used.add(w[1])
  for (const w of Object.values(PRESETS)) used.add(w)
  for (const notWords of ['one', 'lrc', 'Back', 'custom', 'centre', 'quiet', 'main', 'found', 'inside', 'added', 'untimed', 'done', 'failed']) used.delete(notWords)
  expect(used.size).toBeGreaterThan(60)
  expect([...used].filter((w) => !(w in ZH))).toEqual([])
})
