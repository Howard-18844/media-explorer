// Subtitles and lyrics arrive as WebVTT (the server converts SRT, ASS, LRC, …). The player draws
// them itself from its own clock, which stays right on streams that start mid-file.

export type SubTrack = {
  id: string
  label: string
  lang?: string
  format: string
  url: string
  default?: boolean
  forced?: boolean
  from?: 'beside' | 'inside' | 'added' | 'found'
  path?: string // of a file found elsewhere
  offset?: number // ms later than written
  untimed?: boolean // lines without times: shown as text to scroll
  removable?: boolean
}

export type Cue = { start: number; end: number; text: string }

const TIME = /^(?:(\d+):)?(\d{1,2}):(\d{2})[.,](\d{1,3})$/

function seconds(s: string): number | null {
  const m = TIME.exec(s.trim())
  if (!m) return null
  return (Number(m[1] ?? 0) * 3600) + Number(m[2]) * 60 + Number(m[3]) + Number(m[4].padEnd(3, '0')) / 1000
}

const ENTITIES: Record<string, string> = { amp: '&', lt: '<', gt: '>', nbsp: ' ', quot: '"', apos: "'", lrm: '‎', rlm: '‏' }

// cueText strips WebVTT markup (<i>, <c.x>, <00:01.000>, <v Name>) to plain text.
export function cueText(raw: string): string {
  return raw
    .replace(/<[^>]*>/g, '')
    .replace(/&(#\d+|#x[0-9a-f]+|[a-z]+);/gi, (all, e: string) => {
      if (e[0] === '#') {
        const n = e[1] === 'x' || e[1] === 'X' ? parseInt(e.slice(2), 16) : parseInt(e.slice(1), 10)
        return Number.isFinite(n) && n > 0 && n < 0x110000 ? String.fromCodePoint(n) : all
      }
      return ENTITIES[e.toLowerCase()] ?? all
    })
    .trim()
}

// parseVTT reads the cues of a WebVTT file, sorted by start time. Empty cues are dropped.
export function parseVTT(src: string): Cue[] {
  const lines = src.replace(/^﻿/, '').split(/\r\n|\r|\n/)
  const out: Cue[] = []
  for (let i = 0; i < lines.length; i++) {
    const arrow = lines[i].indexOf('-->')
    if (arrow < 0) continue
    const start = seconds(lines[i].slice(0, arrow))
    const end = seconds(lines[i].slice(arrow + 3).trim().split(/\s+/)[0] ?? '')
    if (start === null || end === null) continue
    const body: string[] = []
    while (i + 1 < lines.length && lines[i + 1].trim() !== '') body.push(lines[++i])
    const text = body.map(cueText).filter((l) => l !== '').join('\n')
    if (text) out.push({ start, end: Math.max(end, start), text })
  }
  return out.sort((a, b) => a.start - b.start)
}

// For each cue, the latest end among it and all cues before it: looking back from t can stop at
// the first cue whose running end is already past, however long an earlier cue lasts.
const maxEnds = new WeakMap<Cue[], Float64Array>()
function runningEnds(cues: Cue[]): Float64Array {
  let m = maxEnds.get(cues)
  if (!m) {
    m = new Float64Array(cues.length)
    let e = -Infinity
    for (let i = 0; i < cues.length; i++) m[i] = e = Math.max(e, cues[i].end)
    maxEnds.set(cues, m)
  }
  return m
}

// activeCues: the cues showing at time t (several may overlap).
export function activeCues(cues: Cue[], t: number): Cue[] {
  // Binary search for the first cue starting after t; only cues before it can be showing.
  let lo = 0, hi = cues.length
  while (lo < hi) {
    const mid = (lo + hi) >> 1
    if (cues[mid].start <= t) lo = mid + 1
    else hi = mid
  }
  const ends = runningEnds(cues)
  const out: Cue[] = []
  for (let i = lo - 1; i >= 0 && ends[i] > t; i--) {
    if (cues[i].end > t) out.unshift(cues[i])
  }
  return out
}

// lyricIndex: the line of a lyrics file being sung at t (the last one started), or -1.
export function lyricIndex(cues: Cue[], t: number): number {
  let lo = 0, hi = cues.length
  while (lo < hi) {
    const mid = (lo + hi) >> 1
    if (cues[mid].start <= t) lo = mid + 1
    else hi = mid
  }
  return lo - 1
}

// pickTrack chooses what to show when a file starts. pref is the last choice: a language code,
// 'on' (a track without a language), 'off', or null when the user never chose. Lyrics show unless
// turned off; subtitles follow the last choice, else the file's default or forced track.
export function pickTrack(tracks: SubTrack[], pref: string | null, lyrics: boolean): SubTrack | null {
  if (!tracks.length || pref === 'off') return null
  if (lyrics) return tracks.find((t) => t.format === 'lrc') ?? tracks[0]
  if (pref && pref !== 'on') {
    const base = (l?: string) => (l ?? '').split(/[-_]/)[0]
    const exact = tracks.find((t) => t.lang === pref && !t.forced) ?? tracks.find((t) => t.lang === pref)
    if (exact) return exact
    const near = tracks.find((t) => base(t.lang) === base(pref) && !t.forced)
    if (near) return near
  }
  if (pref === 'on') return tracks.find((t) => !t.forced) ?? tracks[0]
  return tracks.find((t) => t.default) ?? tracks.find((t) => t.forced) ?? null
}

// prefFor is what to remember when the user picks a track (or turns them off).
export function prefFor(t: SubTrack | null): string {
  if (!t) return 'off'
  return t.lang || 'on'
}
