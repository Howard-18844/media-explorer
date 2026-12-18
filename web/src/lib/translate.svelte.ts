import { api } from './api'

// Names shown in traditional Chinese over the Japanese ones, when turned on. Nothing is renamed:
// tr() only changes what is shown. The server keeps each translation, so a name is sent to the
// translating service once, ever.

const KEY = 'me.translate'
const BATCH = 200

export function hasKana(s: string): boolean {
  return /[ぁ-ゖァ-ヺ]/.test(s)
}

class Translations {
  on = $state(false)
  names = $state<Record<string, string>>({})
  problem = $state('')
  busy = $state(0)
  constructor() {
    try { this.on = localStorage.getItem(KEY) === '1' } catch { /* private mode */ }
  }
  toggle() {
    this.on = !this.on
    this.problem = ''
    asked.clear() // names that failed before may be asked again
    try { localStorage.setItem(KEY, this.on ? '1' : '0') } catch { /* private mode */ }
  }
}

export const translations = new Translations()

const pending = new Set<string>()
const asked = new Set<string>()
let timer: ReturnType<typeof setTimeout> | undefined

// tr is a name as shown: its translation when that is on and known. A Japanese name not known
// yet is asked for, with the others on screen, shortly after.
export function tr(name: string | undefined): string {
  if (!name) return name ?? ''
  if (!translations.on) return name
  const t = translations.names[name]
  if (t !== undefined) return t
  if (hasKana(name) && !asked.has(name)) {
    pending.add(name)
    timer ??= setTimeout(flush, 120)
  }
  return name
}

async function flush() {
  timer = undefined
  const list = [...pending].slice(0, BATCH)
  for (const n of list) { pending.delete(n); asked.add(n) }
  if (pending.size) timer = setTimeout(flush, 120)
  if (!list.length || !translations.on) return
  translations.busy++
  try {
    const r = await api.translate(list)
    if (Object.keys(r.names).length) translations.names = { ...translations.names, ...r.names }
    translations.problem = r.problem
  } catch (e) {
    translations.problem = (e as Error).message
  } finally {
    translations.busy--
  }
}
