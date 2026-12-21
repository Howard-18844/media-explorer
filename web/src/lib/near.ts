// near: calls once an element is in view or close to it, so a long list loads the pictures of what
// is looked at and not of everything. One observer for each scrolling box.
const AHEAD = '400px 0px'
const watchers = new WeakMap<Element, IntersectionObserver>()
const waiting = new WeakMap<Element, () => void>()

function scrollerOf(el: Element): Element {
  for (let p = el.parentElement; p; p = p.parentElement) {
    if (/auto|scroll/.test(getComputedStyle(p).overflowY)) return p
  }
  return document.documentElement
}

export function near(el: Element, seen: () => void) {
  if (typeof IntersectionObserver === 'undefined') { seen(); return {} }
  const box = scrollerOf(el)
  let w = watchers.get(box)
  if (!w) {
    w = new IntersectionObserver((list, self) => {
      for (const i of list) {
        if (!i.isIntersecting) continue
        self.unobserve(i.target)
        waiting.get(i.target)?.()
      }
    }, { root: box === document.documentElement ? null : box, rootMargin: AHEAD })
    watchers.set(box, w)
  }
  waiting.set(el, seen)
  w.observe(el)
  return { destroy: () => w.unobserve(el) }
}
