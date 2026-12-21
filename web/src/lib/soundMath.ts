// What the sound settings do to the sound, as plain numbers: audioGraph.ts turns a Chain into Web
// Audio nodes, and any other player can do the same with its own filters. In this order:
//
//   stereo -> per ear: a peaking filter per HEARING_HZ (Q = BAND_Q, gains left/right)
//          -> per ear: gain leftDb / rightDb
//          -> both: a peaking filter per EQ_HZ (Q = BAND_Q, gains eq)
//          -> both: gain preDb + matchDb + trimDb -> boost (with a limiter) -> volume
//
// Neighbouring filters overlap, so their gains are not the chosen ones themselves: fitBands works
// out those that together give what was chosen.
// Apart from the boost, which is asked for by hand each time, nothing gets louder than the original
// at any frequency: ears are only turned down, and preDb takes back what the equaliser adds.
import { activeProfile, eqGains, EQ_HZ, HEARING_HZ, type Profile, type SoundSettings } from './soundSettings'

export const BAND_Q = 0.9 // wide enough that the curve between two bands stays smooth
export type Chain = {
  left: number[] // dB per HEARING_HZ
  right: number[]
  leftDb: number
  rightDb: number
  eq: number[] // dB per EQ_HZ
  preDb: number // 0 or below
  matchDb: number // 0 or below: this work turned down to the wanted loudness
  trimDb: number // 0 or below: only while comparing with and without the correction
}

export const toGain = (db: number) => 10 ** (db / 20)
const zero = (v: number) => (Math.abs(v) < 0.005 ? 0 : v)

// peakingDb: what one peaking filter does at f (the formula of the Web Audio specification).
export function peakingDb(f: number, hz: number, q: number, gainDb: number, rate: number): number {
  if (!gainDb) return 0
  const a = 10 ** (gainDb / 40), w0 = (2 * Math.PI * hz) / rate, al = Math.sin(w0) / (2 * q), c = Math.cos(w0)
  const w = (2 * Math.PI * f) / rate
  const mag = (b0: number, b1: number, b2: number) => {
    const re = b0 + b1 * Math.cos(w) + b2 * Math.cos(2 * w), im = b1 * Math.sin(w) + b2 * Math.sin(2 * w)
    return re * re + im * im
  }
  return 10 * Math.log10(mag(1 + al * a, -2 * c, 1 - al * a) / mag(1 + al / a, -2 * c, 1 - al / a))
}
// A filter too close to the top of what the sample rate can carry is left out.
export const usable = (hz: number, rate: number) => hz < rate * 0.45
export const bandsDb = (f: number, hz: readonly number[], gains: readonly number[], rate: number) =>
  hz.reduce((sum, h, i) => sum + (usable(h, rate) ? peakingDb(f, h, BAND_Q, gains[i], rate) : 0), 0)

// Close enough together that no filter's top falls between two of them.
export const GRID = Array.from({ length: 121 }, (_, i) => 20 * 1000 ** (i / 120)) // 20 Hz .. 20 kHz

// fitBands: filter gains whose sum is what is wanted at each filter's own frequency. Neighbours
// wanted at opposite extremes come as close as FIT_MAX allows.
const FIT_MAX = 24
const fitted = new Map<string, number[]>() // a slider asks for the same again and again
export function fitBands(hz: readonly number[], want: readonly number[], rate: number): number[] {
  const key = `${rate}|${hz.length}|${want}`
  const known = fitted.get(key)
  if (known) return known
  const g = [...want]
  if (want.some((w) => w !== 0))
    for (let n = 0; n < 40; n++) hz.forEach((h, i) => (g[i] = Math.max(-FIT_MAX, Math.min(FIT_MAX, g[i] + 0.7 * (want[i] - bandsDb(h, hz, g, rate))))))
  const out = g.map(zero)
  if (fitted.size > 50) fitted.clear()
  fitted.set(key, out)
  return out
}

// earCuts: how far each ear is turned down per HEARING_HZ, in dB (0..limitDb).
// The balance comes from centring alone. The tones only shape it: how much worse one ear hears a
// frequency than it does on average, and half of that, because a difference at the threshold is
// felt less at listening level. What it comes to is taken off the ear that hears it better.
export function earCuts(p: Profile): { left: number[]; right: number[] } {
  const diff = HEARING_HZ.map((hz) => (hz in p.left && hz in p.right ? p.right[hz] - p.left[hz] : null))
  const known = diff.filter((d): d is number => d !== null)
  const mean = known.length > 1 ? known.reduce((a, b) => a + b, 0) / known.length : 0
  const toRight = diff.map((d) => p.centreDb + (d === null || known.length < 2 ? 0 : 0.5 * (d - mean)))
  const cut = (v: number) => (Math.min(p.limitDb, Math.max(0, v)) * p.strength) / 100
  return { left: toRight.map(cut), right: toRight.map((v) => cut(-v)) }
}

// matchFor: how far to turn a work down (never up) so works come out equally loud. With a comfort
// range they aim a little above its middle and stay inside it.
export const PLAIN_TARGET = -20 // LUFS, without a comfort range
export function matchTarget(s: SoundSettings): number {
  const p = s.hearing.on ? activeProfile(s) : null
  if (p?.quietDb == null || p.loudDb == null) return PLAIN_TARGET + s.match.adjustDb
  const t = p.quietDb + 0.6 * (p.loudDb - p.quietDb) + s.match.adjustDb
  return Math.max(p.quietDb, Math.min(p.loudDb, t))
}
export function matchFor(s: SoundSettings, lufs: number | null): number {
  if (!s.match.on || lufs === null) return 0
  return zero(Math.max(-40, Math.min(0, matchTarget(s) - lufs)))
}

function plain(s: SoundSettings, correct: boolean, rate: number): Chain {
  const none = HEARING_HZ.map(() => 0)
  const p = correct ? activeProfile(s) : null
  let left = none, right = none
  let leftDb = -Math.max(0, s.balanceDb), rightDb = Math.min(0, s.balanceDb)
  if (p) {
    const cuts = earCuts(p)
    // What an ear is turned down at every frequency is a plain gain; the filters do the rest.
    const all = (c: number[]) => Math.min(...c)
    const rest = (c: number[]) => fitBands(HEARING_HZ, c.map((v) => all(c) - v), rate)
    left = rest(cuts.left)
    right = rest(cuts.right)
    leftDb -= all(cuts.left)
    rightDb -= all(cuts.right)
  }
  const eq = fitBands(EQ_HZ, eqGains(s.eq), rate)
  const c: Chain = { left, right, leftDb: zero(leftDb), rightDb: zero(rightDb), eq, preDb: 0, matchDb: 0, trimDb: 0 }
  // Judged without the balance: turning one side down is no reason to turn both up.
  const top = Math.max(...GRID.filter((f) => f < rate / 2).map((f) => bandsDb(f, EQ_HZ, eq, rate) + Math.max(bandsDb(f, HEARING_HZ, left, rate), bandsDb(f, HEARING_HZ, right, rate))))
  c.preDb = zero(-Math.max(0, top))
  return c
}

// earDb: what a chain does to one ear at a frequency.
export function earDb(c: Chain, ear: 'left' | 'right', f: number, rate: number): number {
  return bandsDb(f, HEARING_HZ, c[ear], rate) + (ear === 'left' ? c.leftDb : c.rightDb) + bandsDb(f, EQ_HZ, c.eq, rate) + c.preDb + c.matchDb + c.trimDb
}

// loudnessDb: about how much quieter a chain makes ordinary sound (pink, both ears, mostly 200 Hz to 6 kHz).
export function loudnessDb(c: Chain, rate: number): number {
  const at = GRID.filter((f) => f >= 200 && f <= 6000)
  const power = at.reduce((sum, f) => sum + (10 ** (earDb(c, 'left', f, rate) / 10) + 10 ** (earDb(c, 'right', f, rate) / 10)) / 2, 0)
  return 10 * Math.log10(power / at.length)
}

// chainFor: everything the settings do. compare holds the correction on ('with') or off ('without')
// and turns the louder of the two down to the other, so that they can be compared fairly.
export type Compare = 'with' | 'without' | null
export function chainFor(s: SoundSettings, o: { lufs?: number | null; rate?: number; compare?: Compare } = {}): Chain {
  const rate = o.rate ?? 48000
  const c = plain(s, o.compare ? o.compare === 'with' : s.hearing.on, rate)
  c.matchDb = matchFor(s, o.lufs ?? null)
  if (o.compare) {
    const other = plain(s, o.compare !== 'with', rate)
    other.matchDb = c.matchDb
    c.trimDb = zero(Math.min(0, loudnessDb(other, rate) - loudnessDb(c, rate)))
  }
  return c
}

// neutral: the chain changes nothing.
export const neutral = (c: Chain) => [...c.left, ...c.right, ...c.eq, c.leftDb, c.rightDb, c.preDb, c.matchDb, c.trimDb].every((v) => v === 0)
