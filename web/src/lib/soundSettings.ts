// The sound settings of a user: what they hold, and how they are read safely.
//
// Stored on the server as one JSON object per user (GET /api/sound -> {user, sound}; PUT /api/sound
// sends only the parts that changed, null removes one) with a copy in localStorage "me.sound".
// The Android app reads the same object. Every part may be missing; its default is given here.
//
//   skip       {back, forward}            whole seconds, 1..600. Default 10 and 10.
//   volumeCap  number                     0.1..1, the volume never goes above it; below 1 there is
//                                         no boost either. Default 1.
//   balanceDb  number                     -12..12. Above 0: the right side is that much louder, by
//                                         turning the LEFT one down. Default 0.
//   eq         {on, preset, custom}       preset: a key of EQ_PRESETS or "custom"; custom: ten gains
//                                         in dB (-12..12) for EQ_HZ.
//   subs       {size, color, back, pos}   size 0.6..2 (1 = normal); color "#rrggbb"; back 0..1 (how
//                                         dark the box is); pos 0..88 (% up from the bottom edge).
//   match      {on, adjustDb}             works are turned down to one loudness; adjustDb -12..12.
//   silence    {on, s}                    long silences of songs are skipped, those over s (2, 4, 8)
//                                         seconds. Default off, 4.
//   hearing    {on, active, profiles}     active: the id of the profile in use, or null. A profile:
//     {id, name, at,                      at: when it was made (ms)
//      left, right,                       quietest tone heard per frequency, {"1000": -62.5} in dB
//                                         below full scale; {} when only centred (quick mode)
//      centreDb,                          -10..10, like balanceDb: above 0 turns the left ear down
//      strength,                          0..100 %
//      limitDb,                           0..10, the most an ear is turned down (default 6)
//      quietDb, loudDb}                   comfort range in LUFS, or null when not measured
//   loops      {path: {a, b, on}}         A-B loop of a file, seconds; the last LOOPS_MAX are kept.
//
// The extra boost (louder than 100 %) is not part of this on purpose: nothing starts too loud.
// What the numbers do to the sound is worked out in soundMath.ts (chainFor).

import { SILENCE_LENGTHS } from './silence'

export const EQ_HZ = [31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000]
export const HEARING_HZ = [500, 1000, 2000, 4000, 8000]
export const EQ_MAX = 12
export const BALANCE_MAX = 12
export const LIMIT_DEFAULT = 6
export const LIMIT_MAX = 10
export const LOOPS_MAX = 100
export const PROFILES_MAX = 20

export const EQ_PRESETS = {
  flat: [0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
  voice: [-8, -6, -4, -1, 1, 3, 4, 3, 0, -2],
  whisper: [-10, -8, -6, -3, 0, 2, 4, 5, 4, 2],
  soft: [0, 0, 0, 1, 1, 0, -2, -5, -7, -8],
  close: [2, 3, 4, 3, 1, 0, 1, 2, 1, 0],
  bass: [6, 5, 4, 2, 0, 0, 0, 0, 0, 0],
  treble: [0, 0, 0, 0, 0, 1, 2, 4, 5, 5],
  music: [4, 3, 1, 0, -1, -1, 0, 2, 3, 4],
  night: [-10, -8, -5, -2, 0, 1, 1, -1, -3, -5],
} as const
export type EqPreset = keyof typeof EQ_PRESETS | 'custom'

export type Thresholds = Record<string, number>
export type Profile = {
  id: string
  name: string
  at: number
  left: Thresholds
  right: Thresholds
  centreDb: number
  strength: number
  limitDb: number
  quietDb: number | null
  loudDb: number | null
}
export type Loop = { a: number; b: number; on: boolean }
export type SoundSettings = {
  skip: { back: number; forward: number }
  volumeCap: number
  balanceDb: number
  eq: { on: boolean; preset: EqPreset; custom: number[] }
  subs: { size: number; color: string; back: number; pos: number }
  match: { on: boolean; adjustDb: number }
  silence: { on: boolean; s: number }
  hearing: { on: boolean; active: string | null; profiles: Profile[] }
  loops: Record<string, Loop>
}

export const defaults = (): SoundSettings => ({
  skip: { back: 10, forward: 10 },
  volumeCap: 1,
  balanceDb: 0,
  eq: { on: true, preset: 'flat', custom: [...EQ_PRESETS.flat] },
  subs: { size: 1, color: '#ffffff', back: 0.62, pos: 7 },
  match: { on: false, adjustDb: 0 },
  silence: { on: false, s: 4 },
  hearing: { on: true, active: null, profiles: [] },
  loops: {},
})

// num: v if it is a number, held between lo and hi; def otherwise.
export function num(v: unknown, lo: number, hi: number, def: number): number {
  return typeof v === 'number' && Number.isFinite(v) ? Math.max(lo, Math.min(hi, v)) : def
}
const obj = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {})
const bool = (v: unknown, def: boolean) => (typeof v === 'boolean' ? v : def)

function thresholds(v: unknown): Thresholds {
  const out: Thresholds = {}
  for (const hz of HEARING_HZ) {
    const x = obj(v)[hz]
    if (typeof x === 'number' && Number.isFinite(x)) out[hz] = Math.max(-120, Math.min(0, x))
  }
  return out
}

function profile(v: unknown): Profile | null {
  const p = obj(v)
  if (typeof p.id !== 'string' || !p.id) return null
  let quiet = typeof p.quietDb === 'number' ? num(p.quietDb, -70, -5, -50) : null
  let loud = typeof p.loudDb === 'number' ? num(p.loudDb, -70, -5, -20) : null
  if (quiet === null || loud === null || loud <= quiet) quiet = loud = null
  return {
    id: p.id.slice(0, 40), name: typeof p.name === 'string' ? p.name.slice(0, 60) : '', at: num(p.at, 0, 1e15, 0),
    left: thresholds(p.left), right: thresholds(p.right),
    centreDb: num(p.centreDb, -LIMIT_MAX, LIMIT_MAX, 0), strength: num(p.strength, 0, 100, 100), limitDb: num(p.limitDb, 0, LIMIT_MAX, LIMIT_DEFAULT),
    quietDb: quiet, loudDb: loud,
  }
}

// clean reads settings from anywhere: what is missing or wrong gets its default, and no number can
// be outside its range, whatever another device or version wrote.
export function clean(raw: unknown): SoundSettings {
  const r = obj(raw), d = defaults()
  const skip = obj(r.skip), eq = obj(r.eq), subs = obj(r.subs), match = obj(r.match), hearing = obj(r.hearing), silence = obj(r.silence)
  const custom = Array.isArray(eq.custom) ? eq.custom : []
  const seen = new Set<string>()
  const profiles = (Array.isArray(hearing.profiles) ? hearing.profiles : []).map(profile)
    .filter((p): p is Profile => !!p && !seen.has(p.id) && !!seen.add(p.id)).slice(0, PROFILES_MAX)
  const loops = Object.entries(obj(r.loops)).flatMap(([path, v]): [string, Loop][] => {
    const a = num(obj(v).a, 0, 1e7, -1), b = num(obj(v).b, 0, 1e7, -1)
    return a >= 0 && b > a ? [[path, { a, b, on: bool(obj(v).on, true) }]] : []
  })
  return {
    skip: { back: Math.round(num(skip.back, 1, 600, 10)), forward: Math.round(num(skip.forward, 1, 600, 10)) },
    volumeCap: num(r.volumeCap, 0.1, 1, 1),
    balanceDb: num(r.balanceDb, -BALANCE_MAX, BALANCE_MAX, 0),
    eq: {
      on: bool(eq.on, true),
      preset: eq.preset === 'custom' || (typeof eq.preset === 'string' && Object.hasOwn(EQ_PRESETS, eq.preset)) ? (eq.preset as EqPreset) : 'flat',
      custom: EQ_HZ.map((_, i) => num(custom[i], -EQ_MAX, EQ_MAX, 0)),
    },
    subs: {
      size: num(subs.size, 0.6, 2, d.subs.size), color: typeof subs.color === 'string' && /^#[0-9a-f]{6}$/i.test(subs.color) ? subs.color : d.subs.color,
      back: num(subs.back, 0, 1, d.subs.back), pos: num(subs.pos, 0, 88, d.subs.pos),
    },
    match: { on: bool(match.on, false), adjustDb: num(match.adjustDb, -12, 12, 0) },
    silence: { on: bool(silence.on, false), s: SILENCE_LENGTHS.find((n) => n === silence.s) ?? 4 },
    hearing: { on: bool(hearing.on, true), active: profiles.some((p) => p.id === hearing.active) ? (hearing.active as string) : null, profiles },
    loops: Object.fromEntries(loops.slice(-LOOPS_MAX)),
  }
}

// eqGains: the ten gains in use.
export function eqGains(eq: SoundSettings['eq']): number[] {
  if (!eq.on) return [...EQ_PRESETS.flat]
  return eq.preset === 'custom' ? [...eq.custom] : [...EQ_PRESETS[eq.preset]]
}

export const activeProfile = (s: SoundSettings): Profile | null => s.hearing.profiles.find((p) => p.id === s.hearing.active) ?? null

// merge brings together what two devices made of the same settings (was): each entry goes to who
// changed it, and to `mine` when both did.
function merge<T>(was: Record<string, T>, mine: Record<string, T>, theirs: Record<string, T>): Record<string, T> {
  const same = (a?: T, b?: T) => JSON.stringify(a) === JSON.stringify(b)
  const out: Record<string, T> = {}
  for (const k of new Set([...Object.keys(theirs), ...Object.keys(mine)])) {
    const v = same(was[k], mine[k]) ? theirs[k] : mine[k]
    if (v !== undefined) out[k] = v
  }
  return out
}
export const mergeLoops = (was: SoundSettings['loops'], mine: SoundSettings['loops'], theirs: SoundSettings['loops']) => merge(was, mine, theirs)
export function mergeHearing(was: SoundSettings['hearing'], mine: SoundSettings['hearing'], theirs: SoundSettings['hearing']): SoundSettings['hearing'] {
  const byId = (h: SoundSettings['hearing']) => Object.fromEntries(h.profiles.map((p) => [p.id, p]))
  return {
    on: mine.on === was.on ? theirs.on : mine.on,
    active: mine.active === was.active ? theirs.active : mine.active,
    profiles: Object.values(merge(byId(was), byId(mine), byId(theirs))),
  }
}

// withLoop: the loops with one file's changed (null: gone); the newest is last, the oldest fall out.
export function withLoop(loops: Record<string, Loop>, path: string, l: Loop | null): Record<string, Loop> {
  const rest = Object.entries(loops).filter(([p]) => p !== path)
  if (l) rest.push([path, l])
  return Object.fromEntries(rest.slice(-LOOPS_MAX))
}
