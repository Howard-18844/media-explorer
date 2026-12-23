// Swiping sideways with a finger to change tab. The page follows the finger; let go past the
// middle, or with a flick, it goes on to the next tab, otherwise it comes back.

const EDGE = 24 // px along the sides that are the phone's own (going back)
const FLICK = 0.4 // px per ms

export type Swipe = {
  can: () => boolean // false while something else has the screen
  // begin: the page under the finger and what comes in beside it (null: no tab there).
  begin: (dir: 1 | -1) => { page: HTMLElement; next: HTMLElement | null } | null
  end: (dir: 1 | -1, go: boolean) => void | Promise<void> // the movement is over
}

// lands decides whether a page let go of dx away (of w) goes on, at a speed in px per ms.
export function lands(dx: number, w: number, speed: number): boolean {
  if (Math.abs(speed) > FLICK) return Math.sign(speed) === Math.sign(dx)
  return Math.abs(dx) > w * 0.4
}

// taken: what the finger is on uses a sideways movement itself.
export function taken(el: Element | null, stop: Element): boolean {
  for (let p = el; p && p !== stop; p = p.parentElement) {
    if (p.matches('input, textarea, select, dialog, [contenteditable], [data-noswipe]')) return true
    if (p.scrollWidth > p.clientWidth + 1 && /auto|scroll/.test(getComputedStyle(p).overflowX)) return true
  }
  return false
}

export function swipe(node: HTMLElement, host: Swipe) {
  let from: { id: number; x: number; y: number } | null = null
  let on: { dir: 1 | -1; page: HTMLElement; next: HTMLElement | null; w: number } | null = null
  let last: { x: number; t: number }[] = []
  let busy = false
  const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches

  function place(dx: number, ms = 0) {
    if (!on) return
    for (const [el, at] of [[on.page, 0], [on.next, on.dir * on.w]] as const) {
      if (!el) continue
      el.style.transition = ms ? `transform ${ms}ms cubic-bezier(0.22, 1, 0.36, 1)` : 'none'
      el.style.transform = `translate3d(${dx + at}px, 0, 0)`
    }
  }
  function start(e: TouchEvent) {
    if (e.touches.length !== 1) { if (on) void finish(false); from = null; return }
    const t = e.touches[0]
    from = null
    if (busy || !host.can() || t.clientX < EDGE || t.clientX > innerWidth - EDGE || taken(e.target as Element, node)) return
    from = { id: t.identifier, x: t.clientX, y: t.clientY }
  }
  function move(e: TouchEvent) {
    const t = from && [...e.touches].find((x) => x.identifier === from!.id)
    if (!t || !from) return
    const dx = t.clientX - from.x, dy = t.clientY - from.y
    if (!on) {
      if (Math.abs(dx) < 8 && Math.abs(dy) < 8) return
      // The first real movement says which way it goes; up and down is the page's own scrolling.
      if (Math.abs(dx) < Math.abs(dy) * 1.3 || !e.cancelable) { from = null; return }
      const dir = dx < 0 ? 1 : -1
      const b = host.begin(dir)
      if (!b) { from = null; return }
      on = { dir, ...b, w: node.clientWidth }
      from.x = t.clientX
      last = []
      // What was waiting for a long press waits no longer.
      e.target?.dispatchEvent(new PointerEvent('pointercancel', { bubbles: true, pointerType: 'touch' }))
      e.preventDefault()
      return
    }
    e.preventDefault()
    const by = on.dir === 1 ? Math.min(0, dx) : Math.max(0, dx)
    place(on.next ? by : by / 4) // past the last tab it only gives a little
    last = [...last.filter((p) => e.timeStamp - p.t < 90), { x: t.clientX, t: e.timeStamp }]
  }
  function stop(e: TouchEvent) {
    if (!from || [...e.touches].some((x) => x.identifier === from!.id)) return
    const x0 = from.x
    from = null
    if (!on) return
    const a = last[0], b = last[last.length - 1]
    const speed = a && b.t > a.t && e.timeStamp - b.t < 90 ? (b.x - a.x) / (b.t - a.t) : 0
    void finish(e.type === 'touchend' && !!on.next && !!b && lands(b.x - x0, on.w, speed) && Math.sign(b.x - x0) === -on.dir)
  }
  async function finish(go: boolean) {
    if (!on || busy) return
    busy = true
    const { dir, page } = on
    const ms = calm() ? 0 : 220
    place(go ? -dir * on.w : 0, ms)
    if (ms) await new Promise((r) => setTimeout(r, ms))
    try { await host.end(dir, go) } finally {
      page.style.transform = page.style.transition = ''
      on = null
      busy = false
    }
  }
  node.addEventListener('touchstart', start, { passive: true })
  node.addEventListener('touchmove', move, { passive: false })
  node.addEventListener('touchend', stop)
  node.addEventListener('touchcancel', stop)
  return {
    destroy() {
      node.removeEventListener('touchstart', start)
      node.removeEventListener('touchmove', move)
      node.removeEventListener('touchend', stop)
      node.removeEventListener('touchcancel', stop)
    },
  }
}

// still is a picture of a page as it was left, to show beside the one under the finger: a copy
// that nothing can be done with.
export function still(page: HTMLElement): HTMLElement {
  const copy = page.cloneNode(true) as HTMLElement
  const spots: [number, number, number][] = []
  const all = [page, ...page.querySelectorAll<HTMLElement>('*')]
  all.forEach((el, i) => { if (el.scrollTop || el.scrollLeft) spots.push([i, el.scrollTop, el.scrollLeft]) })
  const twins = [copy, ...copy.querySelectorAll<HTMLElement>('*')]
  for (const el of twins) for (const a of ['id', 'data-cover', 'data-go', 'data-scroll', 'aria-labelledby', 'autoplay']) el.removeAttribute(a)
  copy.style.transform = copy.style.transition = ''
  const box = document.createElement('div')
  box.className = 'still'
  box.inert = true
  box.ariaHidden = 'true'
  box.append(copy)
  // Places are only taken once it is on the page.
  box.addEventListener('placed', () => { for (const [i, y, x] of spots) { twins[i].scrollTop = y; twins[i].scrollLeft = x } })
  for (const v of copy.querySelectorAll('video, audio')) v.remove()
  return box
}
