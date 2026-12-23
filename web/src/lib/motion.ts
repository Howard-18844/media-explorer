// The one movement of the app: a cover travels from where it was to where it is next, so it is
// clear which work was opened and where it went. Everything else only fades or answers a press (CSS).

export type Box = { left: number; top: number; width: number; height: number; radius: number }
// Where a picture lies in a box it is cut to (object-position), 0 to 1 from the left and the top.
export type Lie = { x: number; y: number }
const MIDDLE: Lie = { x: 0.5, y: 0.5 }

// lieOf reads it from an element's computed style.
export function lieOf(el: Element): Lie {
  const p = /^([\d.]+)% ([\d.]+)%/.exec(getComputedStyle(el).objectPosition ?? '')
  return p ? { x: Number(p[1]) / 100, y: Number(p[2]) / 100 } : MIDDLE
}

// shot is how an image of w x h, drawn around its own centre, must be moved and clipped to look
// exactly like the same image filling the box (object-fit: cover), lying in it as `at` says.
export function shot(w: number, h: number, b: Box, at: Lie = MIDDLE): { transform: string; clipPath: string } {
  const k = Math.max(b.width / w, b.height / h)
  const x = b.left + (b.width - w * k) * at.x + (w * k - w) / 2, y = b.top + (b.height - h * k) * at.y + (h * k - h) / 2
  const cut = (full: number, seen: number, part: number) => (Math.max(0, full - seen / k) * part).toFixed(2)
  return {
    transform: `translate(${x.toFixed(2)}px, ${y.toFixed(2)}px) scale(${k.toFixed(4)})`,
    clipPath: `inset(${cut(h, b.height, at.y)}px ${cut(w, b.width, 1 - at.x)}px ${cut(h, b.height, 1 - at.y)}px ${cut(w, b.width, at.x)}px round ${(b.radius / k).toFixed(2)}px)`,
  }
}

const calm = () => typeof matchMedia !== 'function' || matchMedia('(prefers-reduced-motion: reduce)').matches

export type Cover = { box: Box; src: string; ratio: number; at?: Lie }

// look measures a cover on screen: null when it is not there, not loaded, or out of sight.
export function look(el: Element | null | undefined): Cover | null {
  const img = el?.querySelector('img')
  if (!el || !img || !img.naturalWidth || img.classList.contains('veil')) return null // a hidden cover does not travel
  const r = el.getBoundingClientRect()
  if (r.width < 8 || r.bottom < 0 || r.top > innerHeight || r.right < 0 || r.left > innerWidth) return null
  return { box: { left: r.left, top: r.top, width: r.width, height: r.height, radius: parseFloat(getComputedStyle(el).borderTopLeftRadius) || 0 }, src: img.currentSrc || img.src, ratio: img.naturalWidth / img.naturalHeight, at: lieOf(img) }
}

// coverOf finds the cover of a folder on the current page.
export function coverOf(path: string): HTMLElement | undefined {
  return [...document.querySelectorAll<HTMLElement>('main [data-cover]')].find((e) => e.dataset.cover === path && !e.closest('.stage'))
}

let done: (() => void) | undefined // ends the flight under way

// fly moves a copy of the cover from its last place onto `to`, which waits hidden meanwhile.
// above: over the open player; otherwise under it.
export function fly(from: Cover | null, to: HTMLElement | null | undefined, above = false) {
  done?.()
  const host = document.querySelector('.app')
  if (!from || !to || !host || calm() || typeof to.animate !== 'function') return
  // A cover that takes its picture's own shape gets it now, not when the picture arrives: what
  // stands beside it would jump.
  if (to.dataset.shape === 'own') to.style.aspectRatio = String(from.ratio)
  const r = to.getBoundingClientRect()
  const width = r.width
  if (r.height < 8 || width < 8 || r.bottom < 0 || r.top > innerHeight) return
  const end: Box = { left: r.left, top: r.top, width, height: r.height, radius: parseFloat(getComputedStyle(to).borderTopLeftRadius) || 0 }
  // Drawn at the larger of its two sizes, so it is never blown up.
  const h = Math.max(end.height, end.width / from.ratio, from.box.height, from.box.width / from.ratio), w = h * from.ratio
  const img = new Image()
  img.src = from.src
  img.alt = ''
  img.className = 'flying'
  img.style.cssText = `width:${w}px;height:${h}px;z-index:${above ? 33 : 29}`
  host.append(img)
  to.style.visibility = 'hidden'
  const own = to.querySelector('img')
  const a = img.animate([shot(w, h, from.box, from.at), shot(w, h, end, own ? lieOf(own) : from.at)], { duration: 420, easing: 'cubic-bezier(0.22, 1, 0.36, 1)', fill: 'both' })
  // Its own picture may have another shape (a film's poster after a frame of the film).
  const free = () => { to.style.aspectRatio = '' }
  const stop = () => {
    if (done === stop) done = undefined
    if (to.querySelector('img')?.naturalWidth) free()
    else to.addEventListener('load', free, { capture: true, once: true })
    to.style.visibility = ''
    img.remove()
  }
  done = stop
  a.onfinish = a.oncancel = stop
}

// turnPage: the new page comes from the side it lies on: deeper from the right, back from the left.
// It only fades in (x = 0) where a cover shows the way.
export function turnPage(el: Element | null | undefined, x: number) {
  if (!el || calm() || typeof el.animate !== 'function') return
  el.animate([{ opacity: 0, transform: `translateX(${x}px)` }, { opacity: 1, transform: 'none' }], { duration: 240, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' })
}
