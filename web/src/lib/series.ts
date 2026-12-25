// Series: folders shown as episodes. The server says what they are; here are the calls, the
// guess at a name, and which episode and file playing starts with.
import { t } from './i18n.svelte'
import { call, type Entry } from './api'
import { playable } from './playlist'

export type Episode = {
  entry: Entry
  number: number
  title: string
  durationMs: number
  watched: boolean
  progress: number // 0..1
  pv: string // plays small and silent; '' none
  preview: string // a video of the episode, shown from its middle; '' none
  files: Entry[]
}
export type SeriesView = { id?: number; title: string; auto: boolean; episodes: Episode[] }
// A possible series the server found. into: a series that is there and lacks these folders.
export type Possible = { key: string; name: string; why: 'term' | 'numbers' | 'titles'; into?: { id: number; name: string }; paths?: string[]; entries: Entry[] }
export type PossibleList = { total: number; refused: number; groups: Possible[] }
export type SeriesCard = { id: number; name: string; count: number; cover?: Entry; parent: string }

const q = encodeURIComponent
export const seriesApi = {
  get: (id: number) => call<SeriesView>('GET', `/api/series/${id}`),
  at: (path: string) => call<SeriesView>('GET', `/api/series?path=${q(path)}`),
  list: () => call<SeriesCard[]>('GET', '/api/series'),
  make: (name: string, paths: string[]) => call<SeriesCard>('POST', '/api/series', { name, paths }),
  save: (id: number, name: string, paths: string[]) => call<SeriesCard>('PUT', `/api/series/${id}`, { name, paths }),
  remove: (id: number) => call<void>('DELETE', `/api/series/${id}`),
  possible: (from = 0) => call<PossibleList>('GET', `/api/series/possible?from=${from}`),
  possibleCount: () => call<PossibleList>('GET', '/api/series/possible?count=1'),
  refuse: (key: string) => call<void>('POST', '/api/series/possible/no', { key }),
  askAgain: () => call<void>('DELETE', '/api/series/possible/no'),
  show: (path: string, on: boolean) => call<void>('PUT', '/api/series/pref', { path, on }),
}

// guessName: the words the folders' names begin with, without the number that follows them;
// with nothing shared, the first name.
export function guessName(names: string[]): string {
  if (!names.length) return ''
  let common = names[0]
  for (const n of names.slice(1)) {
    let i = 0
    while (i < common.length && common[i] === n[i]) i++
    common = common.slice(0, i)
  }
  const cut = common.replace(/(?:第|vol(?:ume)?|ep(?:isode)?|part)?[\s._\-#＃(（\[【0-9０-９～〜:：]*$/i, '').trim()
  return (cut.length >= 2 ? cut : names[0]).slice(0, 100)
}

// nextEpisode: the one begun, else the first not watched, else the first again. -1: nothing plays.
export function nextEpisode(eps: Episode[]): number {
  const can = (e: Episode) => playable(e.files).length > 0
  let i = eps.findIndex((e) => can(e) && !e.watched && e.progress > 0)
  if (i < 0) i = eps.findIndex((e) => can(e) && !e.watched)
  return i < 0 ? eps.findIndex(can) : i
}

// queueFrom: this episode's files and those of all after it, and where in them to start.
export function queueFrom(eps: Episode[], i: number): { queue: Entry[]; start: number } {
  const first = playable(eps[i]?.files ?? [])
  if (!first.length) return { queue: [], start: 0 }
  let start = first.findIndex((f) => f.progress && !f.watched)
  if (start < 0) start = first.findIndex((f) => !f.watched)
  return { queue: [...first, ...eps.slice(i + 1).flatMap((e) => playable(e.files))], start: Math.max(0, start) }
}

// leftOut words what lies in a series' folder `at` but in no episode: bonus folders and loose
// files. '' when there is nothing.
export function leftOut(here: Entry[], eps: Episode[], at: string): string {
  const used = eps.flatMap((e) => [e.entry.path, ...e.files.map((f) => f.path)])
  const taken = new Set(used)
  let files = 0
  let folders = 0
  for (const e of here) {
    if (e.path.slice(0, e.path.lastIndexOf('/')) !== at || taken.has(e.path)) continue
    if (e.kind !== 'dir') files++
    else if (!used.some((p) => p.startsWith(e.path + '/'))) folders++
  }
  const parts: string[] = []
  if (files) parts.push(t(files === 1 ? '{n} more file' : '{n} more files', { n: files }))
  if (folders) parts.push(files ? t(folders === 1 ? '{n} folder' : '{n} folders', { n: folders }) : t(folders === 1 ? '{n} more folder' : '{n} more folders', { n: folders }))
  return parts.length ? parts.join(t(' and ')) + t(' here') : ''
}
