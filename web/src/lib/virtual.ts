export type Layout = {
  cols: number
  tile: number
  gap: number
  rowH: number
  rows: number
  totalH: number
  count: number
}

export function computeLayout(count: number, width: number, tile: number, gap = 8, labelH = 36): Layout {
  const cols = Math.max(1, Math.floor(width / (tile + gap)))
  const rowH = tile + labelH + gap
  const rows = Math.ceil(count / cols)
  return { cols, tile, gap, rowH, rows, totalH: rows * rowH, count }
}

// On a narrow grid (phones, small players) where fewer than three tiles of the chosen size
// fit, they shrink so three fit across and fill the row. Otherwise the chosen size stands.
export const NARROW = 600
export const NARROW_COLS = 3

export function fitTile(width: number, tile: number, gap = 8): number {
  if (width <= 0 || width >= NARROW || Math.floor(width / (tile + gap)) >= NARROW_COLS) return tile
  // computeLayout gives every column a trailing gap, so the fit does too.
  const cols = Math.max(NARROW_COLS, Math.floor(width / (tile + gap)))
  return Math.max(1, Math.floor(width / cols) - gap)
}

// On a wide grid the tiles grow a little from the chosen size, so every row ends flush.
export function fillTile(width: number, tile: number, gap: number): number {
  const cols = Math.max(1, Math.floor((width + gap) / (tile + gap)))
  return Math.floor((width + gap) / cols) - gap
}

/** Half-open [start, end) item index range, clamped to [0, count]. */
export function visibleRange(l: Layout, scrollTop: number, viewportH: number, overscanRows = 2): [number, number] {
  const first = Math.max(0, Math.floor(scrollTop / l.rowH) - overscanRows)
  const last = Math.min(l.rows, Math.ceil((scrollTop + viewportH) / l.rowH) + overscanRows)
  const start = Math.min(l.count, first * l.cols)
  const end = Math.max(start, Math.min(l.count, last * l.cols))
  return [start, end]
}

// Cells occupy [c*(tile+gap), +tile] horizontally and [r*rowH, +rowH-gap] vertically.
export function indexAt(l: Layout, x: number, y: number): number | null {
  if (x < 0 || y < 0) return null
  const stride = l.tile + l.gap
  const c = Math.floor(x / stride)
  const r = Math.floor(y / l.rowH)
  if (c >= l.cols || x - c * stride >= l.tile) return null
  if (y - r * l.rowH >= l.rowH - l.gap) return null
  const i = r * l.cols + c
  return i < l.count ? i : null
}

export function indicesInRect(l: Layout, r: { x: number; y: number; w: number; h: number }): number[] {
  const stride = l.tile + l.gap
  const x0 = r.x, x1 = r.x + r.w, y0 = r.y, y1 = r.y + r.h
  const c0 = Math.max(0, Math.floor(x0 / stride))
  const c1 = Math.min(l.cols - 1, Math.floor(x1 / stride))
  const r0 = Math.max(0, Math.floor(y0 / l.rowH))
  const r1 = Math.min(l.rows - 1, Math.floor(y1 / l.rowH))
  const out: number[] = []
  for (let row = r0; row <= r1; row++) {
    if (row * l.rowH + (l.rowH - l.gap) <= y0 || row * l.rowH >= y1) continue
    for (let c = c0; c <= c1; c++) {
      if (c * stride + l.tile <= x0 || c * stride >= x1) continue
      const i = row * l.cols + c
      if (i < l.count) out.push(i)
    }
  }
  return out
}
