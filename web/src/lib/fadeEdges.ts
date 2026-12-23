// fadeEdges marks a sideways-scrolling row with the sides that still hold more, so its CSS can fade them.
export function fadeEdges(el: HTMLElement) {
  const mark = () => {
    el.classList.toggle('more-left', el.scrollLeft > 1)
    el.classList.toggle('more-right', el.scrollLeft + el.clientWidth < el.scrollWidth - 1)
  }
  const sizes = new ResizeObserver(mark)
  const added = new MutationObserver(mark) // tabs for admins arrive later
  sizes.observe(el)
  added.observe(el, { childList: true })
  el.addEventListener('scroll', mark, { passive: true })
  return { destroy() { sizes.disconnect(); added.disconnect(); el.removeEventListener('scroll', mark) } }
}
