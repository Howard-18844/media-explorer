// Whether one click of the mouse opens, instead of two. Kept in this browser; fingers and the
// keyboard work the same either way.
const KEY = 'me.singleClick'
function read(): boolean {
  try { return localStorage.getItem(KEY) === '1' } catch { return false }
}
class Clicks {
  single = $state(read())
  set(on: boolean) {
    this.single = on
    try { localStorage.setItem(KEY, on ? '1' : '0') } catch { /* storage unavailable */ }
  }
}
export const clicks = new Clicks()

// The second click of a habitual double click must not open what has just appeared under the pointer.
const AGAIN_MS = 450
let last = -Infinity
export function firstClick(e: Pick<MouseEvent, 'detail'>, now = performance.now()): boolean {
  const ok = e.detail <= 1 && now - last > AGAIN_MS
  last = now
  return ok
}
