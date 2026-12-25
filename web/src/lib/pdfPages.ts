// The arithmetic of the PDF pages: where each lies, which are drawn, and how large a canvas may be.

export const GAP = 8
export const MAX_ZOOM = 4
const MAX_PIXELS = 4_000_000 // 16 MB a canvas
const MAX_SIDE = 4096
const MAX_LIVE = 8

export type Layout = { width: number; tops: number[]; heights: number[]; total: number }

export const clampZoom = (z: number) => Math.min(MAX_ZOOM, Math.max(1, z))

// layout stacks pages of the same width; ratios are height over width.
export function layout(ratios: number[], width: number): Layout {
  const tops: number[] = [], heights: number[] = []
  let y = GAP
  for (const r of ratios) {
    const h = Math.round(width * r)
    tops.push(y)
    heights.push(h)
    y += h + GAP
  }
  return { width, tops, heights, total: y }
}

// pageAt is the page at height y, the gap above a page counting as that page.
export function pageAt(l: Layout, y: number): number {
  let lo = 0, hi = l.tops.length - 1
  while (lo < hi) {
    const mid = (lo + hi) >> 1
    if (l.tops[mid] + l.heights[mid] <= y) lo = mid + 1
    else hi = mid
  }
  return lo
}

// A place in the document that stays the same place when the pages change size.
export type Anchor = { page: number; part: number }
export function anchorAt(l: Layout, y: number): Anchor {
  const page = pageAt(l, y)
  return { page, part: l.heights[page] ? (y - l.tops[page]) / l.heights[page] : 0 }
}
export const yOf = (l: Layout, a: Anchor) => (l.tops[a.page] ?? 0) + a.part * (l.heights[a.page] ?? 0)

const seen = (l: Layout, i: number, top: number, view: number) => Math.min(top + view, l.tops[i] + l.heights[i]) - Math.max(top, l.tops[i])

// current is the page that fills most of the screen, the first of equals.
export function current(l: Layout, top: number, view: number): number {
  let best = pageAt(l, top)
  for (let i = best + 1; i < l.tops.length && l.tops[i] < top + view; i++) if (seen(l, i, top, view) > seen(l, best, top, view)) best = i
  return best
}

// wanted lists the pages to draw, the most needed first: those on screen, then the nearest within
// one screen above and below, as far as the limit allows.
export function wanted(l: Layout, top: number, view: number): number[] {
  if (!l.tops.length || view <= 0) return []
  const on: number[] = [], near: number[] = []
  const last = pageAt(l, top + view * 2)
  for (let i = pageAt(l, Math.max(0, top - view)); i <= last; i++) {
    if (seen(l, i, top, view) > 0) on.push(i)
    else if (seen(l, i, top - view, view * 3) > 0) near.push(i)
  }
  near.sort((a, b) => seen(l, b, top, view) - seen(l, a, top, view))
  return on.concat(near.slice(0, Math.max(0, MAX_LIVE - on.length)))
}

// canvasScale is how many canvas pixels a CSS pixel of the page gets: as many as the screen has,
// unless the canvas would become too large for a phone.
export function canvasScale(w: number, h: number, dpr: number): number {
  return Math.min(dpr || 1, Math.sqrt(MAX_PIXELS / (w * h)), MAX_SIDE / Math.max(w, h))
}
