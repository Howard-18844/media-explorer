// How much a work's card says in the grid; kept on this device, like the other choices about lists.
const KEY = 'me.compactCards'

class Cards {
  compact = $state(false)
  more = $state(false) // the rest of a work's credits is open
  constructor() {
    try { this.compact = localStorage.getItem(KEY) === '1' } catch { /* private mode */ }
  }
  setCompact(v: boolean) {
    this.compact = v
    try { localStorage.setItem(KEY, v ? '1' : '0') } catch { /* private mode */ }
  }
}
export const cards = new Cards()
