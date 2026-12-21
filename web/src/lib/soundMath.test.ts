import { describe, expect, it } from 'vitest'
import { clean, defaults, EQ_HZ, EQ_PRESETS, HEARING_HZ, LOOPS_MAX, withLoop, type Profile, type SoundSettings } from './soundSettings'
import { bandsDb, chainFor, earCuts, earDb, fitBands, GRID, loudnessDb, matchFor, matchTarget, neutral, peakingDb } from './soundMath'

const prof = (p: Partial<Profile> = {}): Profile => ({ id: 'a', name: 'Buds', at: 0, left: {}, right: {}, centreDb: 0, strength: 100, limitDb: 6, quietDb: null, loudDb: null, ...p })
const withProfile = (p: Partial<Profile>, s: Partial<SoundSettings> = {}): SoundSettings => ({ ...defaults(), ...s, hearing: { on: true, active: 'a', profiles: [prof(p)] } })
const each = (v: number[]) => Object.fromEntries(HEARING_HZ.map((hz, i) => [hz, v[i]]))
const top = (c: ReturnType<typeof chainFor>, rate = 48000) => Math.max(...GRID.filter((f) => f < rate / 2).flatMap((f) => [earDb(c, 'left', f, rate), earDb(c, 'right', f, rate)]))

describe('reading settings', () => {
  it('gives defaults for nothing and for nonsense', () => {
    expect(clean(undefined)).toEqual(defaults())
    expect(clean('x')).toEqual(defaults())
    expect(clean({ skip: 4, eq: [], hearing: { profiles: [null, { name: 'no id' }], active: 'z' }, loops: { a: 1, b: { a: 5, b: 2 } } })).toEqual(defaults())
  })
  it('holds every number in its range', () => {
    const s = clean({ skip: { back: 0, forward: 9999 }, volumeCap: 7, balanceDb: -99, eq: { preset: 'toString', custom: [99, 'x', NaN] }, subs: { size: 9, color: 'red', back: -1, pos: 200 }, match: { on: 'yes', adjustDb: 40 },
      hearing: { active: 'a', profiles: [{ id: 'a', centreDb: 50, limitDb: 50, strength: 900, left: { 1000: 20, 7: 1 }, quietDb: -20, loudDb: -40 }, { id: 'a' }] } })
    expect(s.skip).toEqual({ back: 1, forward: 600 })
    expect([s.volumeCap, s.balanceDb]).toEqual([1, -12])
    expect(s.eq.preset).toBe('flat')
    expect(s.eq.custom.slice(0, 3)).toEqual([12, 0, 0])
    expect(s.subs).toEqual({ size: 2, color: '#ffffff', back: 0, pos: 88 })
    expect(s.match).toEqual({ on: false, adjustDb: 12 })
    expect(s.hearing.profiles).toEqual([prof({ name: '', centreDb: 10, limitDb: 10, left: { 1000: 0 } })])
  })
  it('reads back what it wrote', () => {
    const s = withProfile({ quietDb: -50, loudDb: -25, left: each([-50, -60, -60, -55, -40]) }, { loops: { 'm/a.mp3': { a: 1, b: 2, on: false } } })
    expect(clean(JSON.parse(JSON.stringify(s)))).toEqual(s)
  })
  it('keeps the newest loops', () => {
    let l = {}
    for (let i = 0; i <= LOOPS_MAX; i++) l = withLoop(l, 'f' + i, { a: 0, b: 1, on: true })
    expect(Object.keys(l)).toHaveLength(LOOPS_MAX)
    expect(l).not.toHaveProperty('f0')
    expect(withLoop({ x: { a: 0, b: 1, on: true } }, 'x', null)).toEqual({})
  })
  it('has ten gains in every preset', () => {
    for (const g of Object.values(EQ_PRESETS)) expect(g).toHaveLength(EQ_HZ.length)
  })
})

describe('the chain', () => {
  it('is neutral by default, also at another sample rate', () => {
    expect(neutral(chainFor(defaults()))).toBe(true)
    expect(neutral(chainFor({ ...defaults(), eq: { on: false, preset: 'bass', custom: [] } }, { rate: 44100 }))).toBe(true)
  })
  it('balance only turns the other side down', () => {
    expect(chainFor({ ...defaults(), balanceDb: 4 })).toMatchObject({ leftDb: -4, rightDb: 0, preDb: 0 })
    expect(chainFor({ ...defaults(), balanceDb: -4 })).toMatchObject({ leftDb: 0, rightDb: -4, preDb: 0 })
  })
  it('a peaking filter does its gain at its frequency and nothing far away', () => {
    expect(peakingDb(1000, 1000, 1.41, 6, 48000)).toBeCloseTo(6, 6)
    expect(Math.abs(peakingDb(20, 1000, 1.41, 6, 48000))).toBeLessThan(0.05)
  })
  it('no preset, custom setting or profile makes any frequency louder than it was', () => {
    for (const rate of [44100, 48000, 96000])
      for (const preset of [...Object.keys(EQ_PRESETS), 'custom'] as SoundSettings['eq']['preset'][])
        for (const p of [{}, { centreDb: 10, limitDb: 10 }, { left: each([-60, -60, -60, -60, -60]), right: each([-60, -50, -40, -30, -20]), centreDb: -3 }]) {
          const s = withProfile(p, { eq: { on: true, preset, custom: [12, -12, 12, -12, 12, 12, 12, -12, 0, 12] }, balanceDb: 3 })
          expect(top(chainFor(s, { rate, lufs: -30 }), rate)).toBeLessThan(0.05)
        }
  })
  it('the equaliser does what was chosen at every band', () => {
    const c = chainFor({ ...defaults(), eq: { on: true, preset: 'whisper', custom: [] } })
    EQ_HZ.slice(0, 9).forEach((hz, i) => expect(earDb(c, 'left', hz, 48000) - c.preDb).toBeCloseTo(EQ_PRESETS.whisper[i], 1))
  })
  it('fits overlapping filters to what is wanted', () => {
    const want = [-1, -3, -6, -2, 0]
    const g = fitBands(HEARING_HZ, want, 48000)
    HEARING_HZ.forEach((hz, i) => expect(bandsDb(hz, HEARING_HZ, g, 48000)).toBeCloseTo(want[i], 1))
  })
})

describe('hearing correction', () => {
  it('centring turns the stronger ear down, up to the limit', () => {
    expect(chainFor(withProfile({ centreDb: 4 }))).toMatchObject({ leftDb: -4, rightDb: 0 })
    expect(chainFor(withProfile({ centreDb: -9 }))).toMatchObject({ leftDb: 0, rightDb: -6 })
    expect(chainFor(withProfile({ centreDb: -9, limitDb: 10 }))).toMatchObject({ rightDb: -9 })
    expect(chainFor(withProfile({ centreDb: -8, limitDb: 10, strength: 50 }))).toMatchObject({ rightDb: -4 })
    expect(neutral(chainFor(withProfile({ centreDb: 5, strength: 0 })))).toBe(true)
  })
  it('an even difference between the ears shapes nothing: it is no measure of balance', () => {
    expect(neutral(chainFor(withProfile({ left: each([-60, -60, -60, -60, -60]), right: each([-45, -45, -45, -45, -45]) })))).toBe(true)
  })
  it('takes the treble off the ear that hears it better', () => {
    // The right ear hears 8 kHz 20 dB worse: 16 more than its average of 4, and half of that is 8.
    const p = prof({ left: each([-60, -60, -60, -60, -60]), right: each([-60, -60, -60, -60, -40]) })
    expect(earCuts(p).left).toEqual([0, 0, 0, 0, 6])
    expect(earCuts(p).right.map((v) => Math.round(v))).toEqual([2, 2, 2, 2, 0])
    const c = chainFor(withProfile(p))
    expect(earDb(c, 'left', 8000, 48000) - earDb(c, 'right', 8000, 48000)).toBeCloseTo(-6, 0)
  })
  it('never turns an ear down by more than the limit', () => {
    for (const limitDb of [6, 10]) {
      const c = chainFor(withProfile({ limitDb, centreDb: -10, left: each([-20, -90, -20, -90, -20]), right: each([-90, -20, -90, -20, -90]) }))
      for (const hz of HEARING_HZ) for (const ear of ['left', 'right'] as const) expect(earDb(c, ear, hz, 48000) - c.preDb).toBeGreaterThan(-limitDb - 0.3)
    }
  })
  it('one known frequency is not enough to shape anything', () => {
    expect(neutral(chainFor(withProfile({ left: { 1000: -60 }, right: { 1000: -40 } })))).toBe(true)
  })
  it('compares at the same loudness by turning the louder one down', () => {
    const s = withProfile({ centreDb: 6 }, { eq: { on: true, preset: 'voice', custom: [] } })
    const a = chainFor(s, { compare: 'with' }), b = chainFor(s, { compare: 'without' })
    expect(loudnessDb(a, 48000)).toBeCloseTo(loudnessDb(b, 48000), 1)
    expect(Math.min(a.trimDb, b.trimDb)).toBeLessThan(-1)
    expect(Math.max(a.trimDb, b.trimDb)).toBe(0)
    expect(b.leftDb).toBe(0)
    expect(top(a)).toBeLessThan(0.05)
  })
})

describe('works matched in loudness', () => {
  const on = { match: { on: true, adjustDb: 0 } }
  it('turns loud works down, never quiet ones up, and leaves unmeasured ones alone', () => {
    const s = { ...defaults(), ...on }
    expect(matchFor(s, -12)).toBe(-8)
    expect(matchFor(s, -35)).toBe(0)
    expect(matchFor(s, null)).toBe(0)
    expect(matchFor(defaults(), -5)).toBe(0)
  })
  it('aims into the comfort range and can be adjusted within it', () => {
    const s = withProfile({ quietDb: -50, loudDb: -30 }, on)
    expect(matchTarget(s)).toBe(-38)
    expect(matchFor(s, -20)).toBe(-18)
    expect(matchTarget({ ...s, match: { on: true, adjustDb: 12 } })).toBe(-30)
    expect(matchTarget({ ...s, match: { on: true, adjustDb: -12 } })).toBe(-50)
  })
})
