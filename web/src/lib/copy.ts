// copyText puts a text on the clipboard. Browsers keep the modern way to https; at home this is
// often a plain http address, where the old way still works.
export async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch { /* not allowed: the old way */ }
  const back = document.activeElement as HTMLElement | null
  const t = document.createElement('textarea')
  t.value = text
  t.readOnly = true
  t.style.cssText = 'position:fixed;top:0;left:0;opacity:0'
  document.body.append(t)
  t.select()
  let ok = false
  try { ok = document.execCommand('copy') } catch { /* nothing left to try */ }
  t.remove()
  back?.focus({ preventScroll: true })
  return ok
}
