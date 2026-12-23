// Which piece of a converted video to load next. The server cuts it at places of its own, so a
// piece is known by where it begins; the one after it is asked for by that. Times in seconds.

export type Range = [start: number, end: number]
export type Piece = {
  start: number
  end?: number // known once the next one has been seen
  done: boolean // all of it was loaded
  last?: boolean // the file ends with it
  tries: number
}
export type Want = { at: number; after?: number } | 'enough' | 'end'

export const GAP = 0.5 // a hole this small between two parts is jumped over
const NEAR = 6 // seconds: about a piece and a half

export function rangesOf(b: TimeRanges): Range[] {
  return Array.from({ length: b.length }, (_, i): Range => [b.start(i), b.end(i)])
}

// around: the loaded part that t lies in, or begins right after it.
export function around(ranges: Range[], t: number): Range | undefined {
  return ranges.find(([a, b]) => t >= a - 0.05 && t < b) ?? ranges.find(([a]) => a > t && a - t < GAP)
}

// loaded: the pieces that are still there; the browser throws old ones away by itself.
export function loaded(pieces: Piece[], ranges: Range[]): Piece[] {
  return pieces.filter((p) => ranges.some(([a, b]) => p.start + 0.3 >= a && p.start < b))
}

export function plan(pieces: Piece[], ranges: Range[], t: number, ahead: number): Want {
  const r = around(ranges, t)
  if (!r) return beyond(pieces, ranges, t)
  let tail: Piece | undefined
  for (const p of pieces) if (p.start < r[1] - 0.02 && p.start > r[0] - GAP && (!tail || p.start > tail.start)) tail = p
  if (tail?.done && tail.last) return 'end'
  if (r[1] - t >= ahead) return 'enough'
  if (!tail) return { at: r[1] }
  if (!tail.done || (tail.end !== undefined && r[1] < tail.end - GAP && tail.tries < 2)) return { at: tail.start }
  return { at: r[1], after: tail.start }
}

// beyond: t is in nothing loaded. When a whole piece ends just before it, as where the sound
// stops before the picture does, asking for t would only bring that piece again: go on after it.
function beyond(pieces: Piece[], ranges: Range[], t: number): Want {
  let last: Piece | undefined
  for (const p of pieces) if (p.start <= t && (!last || p.start > last.start)) last = p
  const end = last && ranges.find(([a, b]) => last!.start + 0.3 >= a && last!.start < b)?.[1]
  if (!last?.done || end === undefined || end > t || t - end >= NEAR) return { at: t }
  return last.last ? 'end' : { at: end, after: last.start }
}

// toDrop: what to throw away: what lies far behind t and, when the browser is full, the parts
// ahead of the one that plays, left over from jumping back.
export function toDrop(ranges: Range[], t: number, behind: number, full = false): Range[] {
  const out: Range[] = []
  if (ranges.length && ranges[0][0] < t - behind - 1) out.push([0, t - behind])
  if (full) {
    const here = around(ranges, t)
    for (const [a, b] of ranges) if (a > (here ? here[1] : t) + GAP) out.push([a, b])
  }
  return out
}

// hole: where to go when playing is stuck at t before a small hole, or null.
export function hole(ranges: Range[], t: number): number | null {
  if (ranges.some(([a, b]) => t >= a && t < b - 0.15)) return null
  const next = ranges.find(([a]) => a > t && a - t < GAP)
  return next ? next[0] + 0.01 : null
}
