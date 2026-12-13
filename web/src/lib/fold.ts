// Simplified Chinese, traditional Chinese and Japanese forms of a character count as one when a
// list is narrowed down by typing, as they do in a search on the server (package fold).
let to = new Map<string, string>()

// setForms takes the server's list: a line per character, holding all its forms.
export function setForms(text: string) {
  to = new Map()
  for (const line of text.split('\n')) {
    if (!line.trim() || line.startsWith('#')) continue
    const [first, ...rest] = [...line.trim()]
    for (const c of rest) to.set(c, first)
  }
}

export function fold(s: string): string {
  let out = ''
  for (const c of s.toLowerCase()) out += to.get(c) ?? c
  return out
}

let loading: Promise<void> | undefined
export function loadForms(): Promise<void> {
  loading ??= fetch('/api/chars', { credentials: 'same-origin' })
    .then((r) => (r.ok ? r.text() : Promise.reject(new Error(r.statusText))))
    .then(setForms)
    .catch(() => { loading = undefined }) // without it only the same spelling matches
  return loading
}
