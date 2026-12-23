import { describe, expect, it } from 'vitest'
import type { Entry } from './api'
import { guessName, nextEpisode, queueFrom, type Episode } from './series'

const file = (path: string, watched = false, offline = false) => ({ path, kind: 'audio', watched, offline }) as Entry
const ep = (files: Entry[], watched = false, progress = 0) => ({ files, watched, progress }) as Episode

describe('guessName', () => {
  it('drops what numbers the folders', () => {
    expect(guessName(['Night talk vol.1', 'Night talk vol.2'])).toBe('Night talk')
    expect(guessName(['雨の日 第1話', '雨の日 第2話'])).toBe('雨の日')
    expect(guessName(['Show #3', 'Show #4'])).toBe('Show')
  })
  it('takes the first name when nothing is shared', () => {
    expect(guessName(['Morning', 'Night'])).toBe('Morning')
  })
})

describe('episodes', () => {
  it('resumes the one begun, else the first not watched', () => {
    const a = ep([file('a')], true), b = ep([file('b')]), c = ep([file('c')], false, 0.4)
    expect(nextEpisode([a, b, c])).toBe(2)
    expect(nextEpisode([a, b])).toBe(1)
    expect(nextEpisode([a])).toBe(0)
    expect(nextEpisode([ep([])])).toBe(-1)
  })
  it('queues the following ones and skips what can not play', () => {
    const eps = [ep([file('a')]), ep([file('b1', true), file('b2')]), ep([file('c', false, true)]), ep([file('d')])]
    const { queue, start } = queueFrom(eps, 1)
    expect(queue.map((f) => f.path)).toEqual(['b1', 'b2', 'd'])
    expect(start).toBe(1)
    expect(queueFrom(eps, 2).queue).toEqual([])
  })
})
