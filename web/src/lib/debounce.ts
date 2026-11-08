// debounce: calls fn with the latest arguments once `ms` passes without a new call.
// cancel() drops a pending call; flush() runs it now.
export function debounce<A extends unknown[]>(fn: (...a: A) => void, ms: number) {
  let t: ReturnType<typeof setTimeout> | undefined
  let last: A | null = null
  const run = () => {
    t = undefined
    const a = last
    last = null
    if (a) fn(...a)
  }
  const d = (...a: A) => {
    last = a
    clearTimeout(t)
    t = setTimeout(run, ms)
  }
  d.cancel = () => {
    clearTimeout(t)
    t = undefined
    last = null
  }
  d.flush = () => {
    clearTimeout(t)
    run()
  }
  return d
}
