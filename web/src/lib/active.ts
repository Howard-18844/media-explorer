// Tells the server that someone is using the app, so background work stays out of the way. Only
// what a person does counts: an open page that nobody looks at lets the server get on with it.
export const ACTIVE_EVERY_MS = 20_000 // well within the minute the server waits for

const SIGNS = ['pointerdown', 'pointermove', 'keydown', 'wheel', 'touchstart'] as const

export function watchActivity(send: () => Promise<unknown>, target: EventTarget = window, now: () => number = Date.now): () => void {
  let last = -Infinity
  const used = () => {
    const t = now()
    if (t - last < ACTIVE_EVERY_MS) return
    last = t
    send().catch(() => {})
  }
  used() // the page was just opened
  for (const s of SIGNS) target.addEventListener(s, used, { passive: true, capture: true })
  return () => { for (const s of SIGNS) target.removeEventListener(s, used, { capture: true }) }
}
