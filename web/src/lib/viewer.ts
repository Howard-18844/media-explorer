import type { Entry } from './api'

const NATIVE = new Set(['jpg', 'jpeg', 'png', 'webp', 'gif', 'bmp', 'avif'])
export const MIN_ZOOM = 1
export const MAX_ZOOM = 8

const ext = (name: string) => name.slice(name.lastIndexOf('.') + 1).toLowerCase()

// Browser-native images are served raw; heic/heif/raw go through the 2048px preview endpoint.
export function imageSrc(e: Entry): string {
  return (NATIVE.has(ext(e.name)) ? '/api/file/' : '/api/preview/') + e.id
}

// Pure viewer state. `onChange` fires after any state change (so a component can mirror it).
// zoomAt(factor, cx, cy): multiplies zoom by `factor` (clamped 1..8); cx/cy are relative to the image centre.
export function createViewer(images: Entry[], startId: number, onChange: () => void = () => {}) {
  let index = Math.max(0, images.findIndex((e) => e.id === startId))
  let zoom = 1
  let panX = 0
  let panY = 0
  let running = false
  let timer: ReturnType<typeof setInterval> | undefined
  const n = images.length

  function stop() {
    if (timer !== undefined) clearInterval(timer)
    timer = undefined
    running = false
  }
  function go(step: number) {
    index = (index + step + n) % n
    zoom = 1; panX = 0; panY = 0
  }
  const manual = (step: number) => {
    stop()
    go(step)
    onChange()
    return images[index]
  }

  const slideshow = {
    intervalMs: 5000,
    get running() { return running },
    toggle() {
      if (running) stop()
      else if (n > 1) {
        running = true
        timer = setInterval(() => { go(1); onChange() }, slideshow.intervalMs)
      }
      onChange()
    },
  }

  return {
    get index() { return index },
    get current() { return images[index] },
    get zoom() { return zoom },
    get panX() { return panX },
    get panY() { return panY },
    next: () => manual(1),
    prev: () => manual(-1),
    zoomAt(factor: number, cx: number, cy: number) {
      const z = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, zoom * factor))
      if (z === zoom) return
      stop()
      if (z === 1) { panX = 0; panY = 0 }
      else {
        panX = cx - (cx - panX) * (z / zoom)
        panY = cy - (cy - panY) * (z / zoom)
      }
      zoom = z
      onChange()
    },
    pan(dx: number, dy: number) {
      if (zoom <= 1) return
      panX += dx; panY += dy
      onChange()
    },
    reset() { zoom = 1; panX = 0; panY = 0; onChange() },
    slideshow,
    destroy: stop,
  }
}
export type Viewer = ReturnType<typeof createViewer>
