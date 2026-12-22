import { describe, expect, it } from 'vitest'
import { HearingTest, LOUDEST_DB, QUIETEST_DB, Staircase, type Round } from './hearing'
import { HEARING_HZ } from './soundSettings'

const find = (ear: number) => {
  const s = new Staircase()
  let n = 0
  while (s.result === undefined && n++ < 60) s.answer(s.db >= ear)
  return { result: s.result, n }
}
// The same numbers every time.
const seeded = (x = 7) => () => (x = (x * 16807) % 2147483647) / 2147483647

describe('finding a threshold', () => {
  it('ends at the quietest step that is heard', () => {
    for (const ear of [-88, -72, -63, -50, -41, -26]) {
      const { result, n } = find(ear)
      expect(result).toBeGreaterThanOrEqual(ear)
      expect(result! - ear).toBeLessThan(5)
      expect(n).toBeLessThan(25)
    }
  })
  it('stops at both ends of the scale', () => {
    expect(find(-200).result).toBe(QUIETEST_DB)
    expect(find(0).result).toBe(null)
  })
  it('is never louder than allowed', () => {
    const s = new Staircase()
    for (let i = 0; i < 30; i++) { s.answer(false); expect(s.db).toBeLessThanOrEqual(LOUDEST_DB) }
  })
})

describe('the whole test', () => {
  function run(hears: (r: Round) => boolean, seed = 7) {
    const t = new HearingTest(seeded(seed))
    const rounds: Round[] = []
    for (let r = t.round(); r && rounds.length < 500; r = t.round()) { rounds.push(r); t.answer(hears(r)) }
    return { t, rounds }
  }
  it('finds both ears apart, with silent rounds and uneven gaps between', () => {
    const { t, rounds } = run((r) => !r.silent && r.db >= (r.ear === 'left' ? -70 : r.hz === 8000 ? -40 : -65))
    expect(t.done).toBe(true)
    expect(t.left).toEqual(Object.fromEntries(HEARING_HZ.map((hz) => [hz, -70])))
    expect(t.right[8000]).toBe(-40)
    expect(t.right[1000]).toBe(-65)
    expect(t.sure).toBe(true)
    expect(rounds[0]).toMatchObject({ hz: 1000, silent: false })
    const silent = rounds.filter((r) => r.silent).length
    expect(silent).toBeGreaterThan(rounds.length * 0.08)
    expect(silent).toBeLessThan(rounds.length * 0.35)
    expect(new Set(rounds.map((r) => r.gapMs)).size).toBeGreaterThan(rounds.length / 2)
    expect(rounds.some((r, i) => r.silent && rounds[i + 1]?.silent)).toBe(false)
  })
  it('notices somebody who presses at nothing', () => {
    expect(run(() => true).t.sure).toBe(false)
  })
  it('leaves out what an ear cannot hear', () => {
    const { t } = run((r) => !r.silent && !(r.ear === 'right' && r.hz === 8000) && r.db >= -60)
    expect(t.right).not.toHaveProperty('8000')
    expect(t.unheard).toEqual([{ ear: 'right', hz: 8000 }])
  })
  it('repeats a round until it is answered', () => {
    const t = new HearingTest(seeded())
    expect(t.round()).toBe(t.round())
  })
})
