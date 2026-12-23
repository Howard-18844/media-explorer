import { afterEach, expect, it } from 'vitest'
import { playerText, say, sayTrack } from './playerText.svelte'
import { ZH } from './zh-hant'

afterEach(() => playerText.set('en'))

it('switches, remembers, and leaves unknown words alone', async () => {
  expect(say('Rotate')).toBe('Rotate')
  await playerText.toggle()
  expect(say('Rotate')).toBe('旋轉')
  expect(say('Added|sub')).toBe('自行加入')
  expect(say('some server message')).toBe('some server message')
  expect(localStorage.getItem('me.playerLang')).toBe('zh')
  await playerText.toggle()
  expect(say('Rotate')).toBe('Rotate')
  expect(say('Added|sub')).toBe('Added')
})

it('turns what the server adds to a subtitle label, not its name', async () => {
  expect(sayTrack('Track 2 · forced (embedded)')).toBe('Track 2 · forced (embedded)')
  await playerText.set('zh')
  expect(sayTrack('Track 2 · forced (embedded)')).toBe('字幕 2 · 強制（內嵌）')
  expect(sayTrack('日本語 · Signs (embedded)')).toBe('日本語 · Signs（內嵌）')
})

