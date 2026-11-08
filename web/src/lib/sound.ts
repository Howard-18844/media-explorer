export function createSound(opts: { hasBeenActive: () => boolean }) {
  let hinted = false
  return {
    shouldUnmute: (s: { hoverSound: boolean }) => s.hoverSound && opts.hasBeenActive(),
    needsHint: (s: { hoverSound: boolean }) => s.hoverSound && !opts.hasBeenActive() && !hinted,
    markHintShown() { hinted = true },
  }
}

let flag = false
if (typeof window !== 'undefined') {
  const set = () => { flag = true }
  window.addEventListener('pointerdown', set, { capture: true, once: true })
  window.addEventListener('keydown', set, { capture: true, once: true })
}
export const pageActive = () =>
  (typeof navigator !== 'undefined' && navigator.userActivation?.hasBeenActive) || flag

// App-wide instance.
export const sound = createSound({ hasBeenActive: pageActive })
