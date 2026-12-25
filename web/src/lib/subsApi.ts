// Server calls of the subtitle panel: files added and found, their timing, translating.
import { call, send } from './api'

export type Lang = 'zh-hant' | 'zh-hans' | 'en'
export type Show = 'original' | 'translation' | 'both'
export type Match = { path: string; name: string; score: number; why: string[] | null }
export type Online = { id: number; title: string; artist: string; album: string; duration: number; synced: boolean; fits: boolean }
export type Translation = { state: 'none' | 'waiting' | 'done' | 'failed'; done: number; total: number; problem?: string }

const q = encodeURIComponent

export const subsApi = {
  add(path: string, file: File, beside: boolean) {
    const form = new FormData()
    form.append('file', file)
    return send<{ id?: string; saved?: string }>(`/api/subs/add?path=${q(path)}${beside ? '&beside=1' : ''}`, form)
  },
  remove: (id: string) => call<null>('DELETE', `/api/subs/added/${q(id.slice(1))}`),
  matches: (path: string) => call<Match[]>('GET', `/api/subs/matches?path=${q(path)}`),
  // Nothing leaves the server without q; with it only q is sent to lrclib.net.
  suggestOnline: (path: string) => call<{ query: string }>('GET', `/api/subs/online?path=${q(path)}`),
  searchOnline: (path: string, words: string, signal: AbortSignal) => call<{ results: Online[] }>('GET', `/api/subs/online?path=${q(path)}&q=${q(words)}`, undefined, signal).then((r) => r.results),
  keepOnline: (path: string, id: number) => call<{ id: string }>('POST', '/api/subs/online', { path, id }),
  link: (path: string, from: string, use: boolean) => call<null>('PUT', '/api/subs/link', { path, from, use }),
  offset: (path: string, track: string, ms: number) => call<null>('PUT', '/api/subs/offset', { path, track, ms }),
  translation: (path: string, track: string, lang: Lang) =>
    call<Translation>('GET', `/api/subs/translation?path=${q(path)}&track=${q(track)}&lang=${lang}`),
  translate: (path: string, track: string, lang: Lang) => call<{ files: number }>('POST', '/api/subs/translation', { path, track, lang }),
  isAdmin: () => call<{ isAdmin: boolean }>('GET', '/api/me').then((m) => m.isAdmin, () => false),
}

// workOf is the folder that stands for the whole work of a file: the nearest one named after
// a work's code, else the one it is in. "" when it lies in a root itself.
export function workOf(path: string): string {
  const parts = path.split('/').slice(0, -1)
  for (let i = parts.length - 1; i > 0; i--) if (/[RBV][JE]\d{6,8}/i.test(parts[i])) return parts.slice(0, i + 1).join('/')
  return parts.length > 1 ? parts.join('/') : ''
}

// cueURL is where a track's text is, with a translation put in or another encoding.
export function cueURL(url: string, show: Show, lang: Lang, charset = ''): string {
  const p = new URLSearchParams()
  if (show !== 'original') { p.set('lang', lang); p.set('show', show) }
  if (charset) p.set('charset', charset)
  const s = p.toString()
  return s ? url + (url.includes('?') ? '&' : '?') + s : url
}
