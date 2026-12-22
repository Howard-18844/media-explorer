// Touch gestures on the picture, the way MX Player does them: swipe sideways to seek, up and down
// for volume (right half) or brightness (left half), double-tap the sides to skip, tap for the
// controls, pinch to zoom, and hold for double speed.

export type Hud = { icon: 'seek' | 'volume' | 'brightness' | 'skip' | 'zoom' | 'speed'; text: string; level?: number; side?: 'left' | 'right' }
export type Zoom = { scale: number; x: number; y: number }

export type GestureHost = {
  size(): { w: number; h: number; left: number; top: number }
  time(): number
  duration(): number
  canSeek(): boolean
  volume(): number
  brightness(): number
  zoom(): Zoom
  locked(): boolean
  seek(t: number): void
  seekBy(d: number): void
  skip(): { back: number; forward: number } // seconds a double tap jumps
  setVolume(v: number): void
  setBrightness(v: number): void
  setZoom(z: Zoom): void
  tap(): void
  togglePlay(): void
  fast(on: boolean): void
  hud(h: Hud | null): void
  fmt(sec: number): string
}

const SLOP = 14 // px before a press becomes a swipe
const DOUBLE_MS = 280
const HOLD_MS = 500
export const MAX_ZOOM = 5
// A swipe across the whole picture moves this far; long films get more, so they stay in reach.
export const swipeSpan = (duration: number) => Math.max(90, Math.min(600, duration / 12))

const clamp = (v: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, v))

// clampZoom: never smaller than the picture, never dragged off its edge.
export function clampZoom(z: Zoom, w: number, h: number): Zoom {
  const scale = clamp(z.scale, 1, MAX_ZOOM)
  const mx = (w * (scale - 1)) / 2, my = (h * (scale - 1)) / 2
  return { scale, x: clamp(z.x, -mx, mx) + 0, y: clamp(z.y, -my, my) + 0 }
}

type P = { x: number; y: number }

export function createGestures(host: GestureHost) {
  const down = new Map<number, P>()
  let start: P = { x: 0, y: 0 }
  let mode: '' | 'seek' | 'volume' | 'brightness' | 'pan' | 'pinch' | 'hold' | 'dead' = ''
  let from = 0 // the value the swipe began at
  let finger = -1 // the one that began it
  let target = 0
  let zoom0: Zoom = { scale: 1, x: 0, y: 0 }
  let dist0 = 0
  let mid0: P = { x: 0, y: 0 }
  let lastTap: { at: number; x: number } | null = null
  let skipped = 0 // seconds skipped by the current run of taps
  let tapTimer: ReturnType<typeof setTimeout> | undefined
  let holdTimer: ReturnType<typeof setTimeout> | undefined
  let hudTimer: ReturnType<typeof setTimeout> | undefined

  function show(h: Hud, linger = false) {
    clearTimeout(hudTimer)
    host.hud(h)
    if (linger) hudTimer = setTimeout(() => host.hud(null), 700)
  }
  const hideSoon = () => {
    clearTimeout(hudTimer)
    hudTimer = setTimeout(() => host.hud(null), 500)
  }
  const two = () => [...down.values()].slice(0, 2)
  const gap = (a: P, b: P) => Math.hypot(a.x - b.x, a.y - b.y) || 1

  function tapped(x: number, now: number) {
    const { w, left } = host.size()
    const at = (x - left) / w
    const side = at < 1 / 3 ? 'left' : at > 2 / 3 ? 'right' : 'mid'
    if (lastTap && now - lastTap.at < DOUBLE_MS) {
      clearTimeout(tapTimer)
      lastTap = { at: now, x }
      if (side === 'mid' || !host.canSeek()) {
        lastTap = null
        host.togglePlay()
        return
      }
      // Further taps keep adding up, as long as they stay on the same side.
      const d = side === 'left' ? -host.skip().back : host.skip().forward
      skipped = Math.sign(skipped) === Math.sign(d) ? skipped + d : d
      host.seekBy(d)
      show({ icon: 'skip', side, text: (skipped > 0 ? '+' : '−') + Math.abs(skipped) + ' s' }, true)
      return
    }
    lastTap = { at: now, x }
    skipped = 0
    clearTimeout(tapTimer)
    tapTimer = setTimeout(() => {
      lastTap = null
      host.tap()
    }, DOUBLE_MS)
  }

  return {
    down(id: number, x: number, y: number) {
      down.set(id, { x, y })
      clearTimeout(holdTimer)
      if (host.locked()) { mode = 'dead'; start = { x, y }; return }
      if (down.size === 2 && (mode === '' || mode === 'pan')) {
        const [a, b] = two()
        mode = 'pinch'
        zoom0 = host.zoom()
        dist0 = gap(a, b)
        mid0 = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
        return
      }
      if (down.size > 1) return
      mode = ''
      finger = id
      start = { x, y }
      holdTimer = setTimeout(() => {
        if (mode !== '' || !host.canSeek()) return
        mode = 'hold'
        host.fast(true)
        show({ icon: 'speed', text: '2×' })
      }, HOLD_MS)
    },
    move(id: number, x: number, y: number) {
      if (!down.has(id)) return
      down.set(id, { x, y })
      const { w, h, left, top } = host.size()
      if (mode === 'dead' || mode === 'hold') return
      if (mode === 'pinch') {
        if (down.size < 2) return
        const [a, b] = two()
        const scale = clamp((zoom0.scale * gap(a, b)) / dist0, 1, MAX_ZOOM)
        const k = scale / zoom0.scale
        const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }
        // The point between the fingers stays between the fingers.
        const cx = left + w / 2, cy = top + h / 2
        host.setZoom(clampZoom({ scale, x: mid.x - cx - (mid0.x - cx - zoom0.x) * k, y: mid.y - cy - (mid0.y - cy - zoom0.y) * k }, w, h))
        show({ icon: 'zoom', text: Math.round(scale * 100) + ' %' })
        return
      }
      if (id !== finger) return
      const dx = x - start.x, dy = y - start.y
      if (mode === '') {
        if (Math.hypot(dx, dy) < SLOP) return
        clearTimeout(holdTimer)
        zoom0 = host.zoom()
        if (zoom0.scale > 1) mode = 'pan'
        else if (Math.abs(dx) > Math.abs(dy)) {
          if (!host.canSeek()) { mode = 'dead'; return }
          mode = 'seek'
          from = target = host.time()
        } else {
          // Swipes that start at the very top or bottom are the phone's own (notifications, home).
          if (start.y - top < h * 0.06 || top + h - start.y < h * 0.06) { mode = 'dead'; return }
          mode = start.x - left > w / 2 ? 'volume' : 'brightness'
          from = mode === 'volume' ? host.volume() : host.brightness()
        }
      }
      if (mode === 'pan') host.setZoom(clampZoom({ ...zoom0, x: zoom0.x + dx, y: zoom0.y + dy }, w, h))
      else if (mode === 'seek') {
        target = clamp(from + (dx / w) * swipeSpan(host.duration()), 0, Math.max(0, host.duration() - 1))
        const d = Math.round(target - from)
        show({ icon: 'seek', text: `${host.fmt(target)}  [${d < 0 ? '−' : '+'}${host.fmt(Math.abs(d))}]`, level: host.duration() ? target / host.duration() : 0 })
      } else if (mode === 'volume' || mode === 'brightness') {
        const v = clamp(from - dy / (h * 0.7), 0, 1)
        if (mode === 'volume') host.setVolume(v)
        else host.setBrightness(v)
        show({ icon: mode, text: Math.round(v * 100) + ' %', level: v })
      }
    },
    up(id: number, x: number, y: number, now: number) {
      if (!down.delete(id)) return
      clearTimeout(holdTimer)
      if (mode === 'pinch') {
        // The finger left behind must not start a swipe.
        mode = down.size ? 'dead' : ''
        hideSoon()
        return
      }
      if (down.size) return
      const m = mode
      mode = ''
      if (m === 'hold') { host.fast(false); hideSoon(); return }
      if (m === 'seek') { host.seek(target); hideSoon(); return }
      if (m === 'volume' || m === 'brightness') { hideSoon(); return }
      if (m === 'dead' && host.locked() && Math.hypot(x - start.x, y - start.y) < SLOP) { host.tap(); return }
      if (m === '') tapped(x, now)
    },
    cancel(id: number) {
      down.delete(id)
      clearTimeout(holdTimer)
      if (mode === 'hold') host.fast(false)
      if (!down.size) mode = ''
      hideSoon()
    },
    destroy() {
      clearTimeout(tapTimer)
      clearTimeout(holdTimer)
      clearTimeout(hudTimer)
      if (mode === 'hold') host.fast(false)
    },
  }
}
