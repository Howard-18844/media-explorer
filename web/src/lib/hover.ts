// One active hover at a time: enter() arms a delay timer, start fires when it elapses.
export function createHover(opts: {
  delayMs: number
  start: (id: number) => void
  stop: (id: number) => void
  now?: () => number
  setTimer?: typeof setTimeout
  clearTimer?: typeof clearTimeout
}) {
  let delay = opts.delayMs
  const setT = opts.setTimer ?? ((fn: () => void, ms?: number) => setTimeout(fn, ms))
  const clearT = opts.clearTimer ?? ((h: any) => clearTimeout(h))
  let pending: { id: number; h: any } | null = null
  let active: number | null = null

  function cancel() {
    if (pending) { clearT(pending.h); pending = null }
  }
  function halt() {
    if (active !== null) {
      const id = active
      active = null
      opts.stop(id)
    }
  }
  return {
    enter(id: number) {
      if (active === id) return
      if (pending?.id === id) return
      cancel()
      halt()
      const h = setT(() => {
        pending = null
        active = id
        opts.start(id)
      }, delay)
      pending = { id, h }
    },
    leave(id: number) {
      if (pending?.id === id) cancel()
      if (active === id) halt()
    },
    setDelay(ms: number) { delay = ms },
  }
}
