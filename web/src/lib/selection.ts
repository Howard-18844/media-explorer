export type Sel = { selected: Set<number>; anchor: number | null; focus: number | null }
type Key = 'ArrowLeft' | 'ArrowRight' | 'ArrowUp' | 'ArrowDown' | 'Home' | 'End'

export const clear = (): Sel => ({ selected: new Set(), anchor: null, focus: null })

function range(a: number, b: number): number[] {
  const lo = Math.min(a, b), hi = Math.max(a, b)
  return Array.from({ length: hi - lo + 1 }, (_, k) => lo + k)
}

export function click(s: Sel, i: number, mods: { ctrl: boolean; shift: boolean }): Sel {
  if (mods.shift) {
    const a = s.anchor ?? i
    const base = mods.ctrl ? s.selected : new Set<number>()
    return { selected: new Set([...base, ...range(a, i)]), anchor: a, focus: i }
  }
  if (mods.ctrl) {
    const next = new Set(s.selected)
    if (next.has(i)) next.delete(i)
    else next.add(i)
    return { selected: next, anchor: i, focus: i }
  }
  return { selected: new Set([i]), anchor: i, focus: i }
}

export function selectAll(s: Sel, count: number): Sel {
  if (count === 0) return s
  return { selected: new Set(range(0, count - 1)), anchor: s.anchor ?? 0, focus: s.focus ?? 0 }
}

export function moveFocus(s: Sel, key: Key, cols: number, count: number, shift: boolean): Sel {
  if (count === 0) return s
  const cur = s.focus
  let f: number
  if (cur === null) f = key === 'End' ? count - 1 : 0
  else if (key === 'ArrowLeft') f = cur - 1
  else if (key === 'ArrowRight') f = cur + 1
  else if (key === 'ArrowUp') f = cur - cols
  else if (key === 'ArrowDown') f = cur + cols
  else if (key === 'Home') f = 0
  else f = count - 1
  f = Math.max(0, Math.min(count - 1, f))
  if (shift) {
    const a = s.anchor ?? cur ?? f
    return { selected: new Set(range(a, f)), anchor: a, focus: f }
  }
  return { selected: new Set([f]), anchor: f, focus: f }
}

export function rubberBand(s: Sel, hits: number[], ctrl: boolean): Sel {
  const selected = new Set(ctrl ? [...s.selected, ...hits] : hits)
  const last = hits.length ? hits[hits.length - 1] : s.focus
  return { selected, anchor: s.anchor ?? (hits[0] ?? null), focus: last }
}

/** Re-map an index selection after the list order/content changed, matching by key. */
export function remap(s: Sel, oldKeys: string[], newKeys: string[]): Sel {
  const pos = new Map(newKeys.map((k, i) => [k, i]))
  const m = (i: number | null) => (i === null ? null : (pos.get(oldKeys[i]) ?? null))
  const selected = new Set<number>()
  for (const i of s.selected) {
    const n = m(i)
    if (n !== null) selected.add(n)
  }
  return { selected, anchor: m(s.anchor), focus: m(s.focus) }
}
