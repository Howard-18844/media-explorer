import { describe, expect, it } from 'vitest'
import type { Entry } from './api'
import { workQueue } from './playlist'

const t = (path: string, durationMs?: number) => ({ path: 'm/W/' + path, name: path.split('/').pop(), kind: 'audio', durationMs }) as Entry
const names = (list: Entry[]) => list.map((e) => e.path.slice(4))

describe('workQueue', () => {
  const pv = t('pv.mp4', 30000)
  const list = [pv, t('mp3/01.mp3', 60000), t('mp3/02.mp3', 90000), t('wav/01.wav', 60900), t('wav/02.wav', 90000)]
  it('keeps the copies of the folder of the pressed track, without the PV', () => {
    expect(names(workQueue(list, list[1], pv.path))).toEqual(['mp3/01.mp3', 'mp3/02.mp3'])
    expect(names(workQueue(list, list[4], pv.path))).toEqual(['wav/01.wav', 'wav/02.wav'])
  })
  it('keeps a PV that was pressed', () => {
    expect(names(workQueue(list, pv, pv.path))).toEqual(['pv.mp4', 'mp3/01.mp3', 'mp3/02.mp3'])
  })
  it('keeps the same format twice, other lengths and unknown lengths', () => {
    const l = [t('a/01.mp3', 60000), t('b/01.mp3', 60000), t('c/01.flac', 62000), t('d/01.wav')]
    expect(names(workQueue(l, l[0]))).toEqual(['a/01.mp3', 'b/01.mp3', 'c/01.flac', 'd/01.wav'])
  })
})
