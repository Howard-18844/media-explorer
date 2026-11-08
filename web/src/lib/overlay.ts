// Key isolation for modal overlays (image viewer, settings): window-level handlers call
// keysBlocked(e) and return early when a modal owns the keyboard.
let open = 0
export function setOverlay(on: boolean) { open = Math.max(0, open + (on ? 1 : -1)) }
export const overlayOpen = () => open > 0
export function keysBlocked(e: Event): boolean {
  if (open > 0) return true
  const t = e.target as Element | null
  return !!t && typeof t.closest === 'function' && !!t.closest('dialog,[role=dialog]')
}
