import type { Rule } from './search'
import { t as tx } from './i18n.svelte'
import type { SubTrack } from './subtitles'
import type { Pv } from './covers'
export type Entry = {
  id: number
  name: string
  path: string
  kind: 'dir' | 'image' | 'video' | 'audio' | 'subtitle' | 'other'
  size: number
  mtime: number
  width?: number
  height?: number
  durationMs?: number
  broken?: string
  thumb?: string // a picture, a video's frame, or a song's art
  cover?: string // a plain folder's cover picture
  coverVideo?: string // songs: the clip chosen for their folder, looping while they play
  coverStill?: boolean // songs: a picture was chosen for their folder
  mosaic?: number[]
  location?: string
  offline?: boolean
  added?: number
  count?: number // direct children of a folder
  tags?: string[]
  progress?: { positionMs: number; durationMs: number }
  watched?: boolean // a finished file, or a folder with every file finished
  watchedCount?: number // folders with at least one finished file below
  mediaCount?: number
  favorite?: boolean
  stars?: number // the user's rating, 1 to 5
  work?: Work // details looked up for this file or folder
  label?: string // the name to show when its own is only a code
  blocked?: boolean // it, or the work it is part of, has a tag the user never wants to see
  item?: { tile: string; hover?: { kind: 'video' | 'image'; url: string }; main: number[]; mainKind?: 'audio' | 'video' }
}
// month: when a work came out, '2025-08' (or just a year).
export type TermKind = 'tag' | 'actor' | 'maker' | 'series' | 'author' | 'scenario' | 'illust' | 'music' | 'month'
export type Term = { kind: TermKind; name: string; alt?: string }
export type Work = {
  source: 'dlsite' | 'r18'
  code: string
  title: string // in traditional Chinese, else simplified, else as sold
  altTitle?: string
  original?: string // the title as sold, when title is a Chinese edition's
  released?: string
  rating?: number
  votes?: number // how many gave the stars rating is the average of
  age?: 'all' | 'r15' | 'r18'
  site?: string // DLsite's shop floor that sells it
  playMs?: number // folders: how long everything in it plays
  terms?: Term[]
  brief?: boolean // from a long listing: only the terms a card shows
}
// WorkEdition: one language edition of a work, and where it is here (copies).
export type WorkEdition = { code: string; lang?: string; label?: string; current?: boolean; copies?: Entry[] }
// FoundWork: a search result to pick from; cover is a picture's address on this server.
export type FoundWork = { source: Work['source']; code: string; title: string; maker?: string; type?: string; cover?: string }
// A search result with how far its cover is from the folder's picture (-1: not compared).
export type GuessWork = FoundWork & { apart: number }
export type CoverSearch = { match?: GuessWork; guesses: GuessWork[]; asked: string[] }
export type ServiceUsage = { service: 'nvidia' | 'gemini' | 'vision'; ready: boolean; used: number; limit: number; per: 'day' | 'month'; resetsAt: number; restUntil?: number; error?: string }
export type ServiceSettings = {
  proxy: { host: string; port: number; user: string; hasPassword: boolean; fromEnv: boolean }
  nvidia: { hasKey: boolean; visionModel: string; textModel: string; daily: number }
  gemini: { hasKey: boolean; model: string; daily: number }
  vision: { hasKey: boolean; monthly: number; max: number }
  usage: ServiceUsage[]
}
// A save: a field left out stays; '' removes a key or the password.
export type ServiceChange = Partial<{
  proxyHost: string; proxyPort: number; proxyUser: string; proxyPassword: string
  nvidiaKey: string; nvidiaVisionModel: string; nvidiaTextModel: string; nvidiaDaily: number
  geminiKey: string; geminiModel: string; geminiDaily: number
  visionKey: string; visionMonthly: number
}>
export type TermCount = { name: string; alt?: string; count: number }
export type TermList = 'tags' | 'actors' | 'makers' | 'series' | 'authors' | 'scenarios' | 'illusts' | 'musics' | 'months'
export type TermLists = Record<TermList, TermCount[]>
export type MetadataStatus = { on: boolean; found: number; none: number; waiting: number; proxy: boolean; metaTube?: boolean; whenIdle?: boolean; error?: string }
export type UserSettings = {
  hoverSound: boolean
  hoverDelayMs: number
  hoverVolume: number
  tileSize: number
  view: 'grid' | 'details'
  audioLang?: string // of the sound track chosen last
  tagLang?: 'zh' | 'en' | 'ja'
}
export type Health = { ok: boolean; version: string; vaapi: boolean; watch: '' | 'limited' }
export type TreeNode = { name: string; path: string; hasChildren: boolean; drive?: boolean; online?: boolean }
export type LibraryType = 'movies' | 'tv' | 'music' | 'photos' | 'mixed'
export type LibraryFolder = { root: string; rel: string; path: string; state: 'ok' | 'offline' | 'missing' }
export type Library = { id: number; name: string; type: LibraryType; icon: string; folders: LibraryFolder[] }
export type LibraryInput = { name: string; type: LibraryType; icon: string; folders: string[] }
export type Volume = { root: string; name: string; rel: string; online: boolean; reason?: string; free?: number; total?: number }
export type LibraryView = 'items' | 'folders' | 'files'
export type SearchParams = {
  q: string
  kinds?: string[]
  tags?: string[]
  notTags?: string[]
  terms?: { kind: Exclude<TermKind, 'tag' | 'month'>; name: string }[]
  released?: string
  watched?: 'yes' | 'no'
  favorite?: boolean
  stars?: number
  in?: string
  limit?: number
}
// smart: it fills itself from its rule; the overview does not count it.
export type PlaylistInfo = { id: number; name: string; count: number; smart?: boolean; rule?: Rule }
export type SearchResult = { entries: Entry[]; truncated: boolean }
export type TagCount = { name: string; count: number }
export type ContinueItem = {
  entry: Entry
  positionMs: number
  durationMs: number
  updatedAt: number
  folder: string
  folderName: string
}
export type FolderData = { entry: Entry; title: string; backdrop?: string; backdropVideo?: string; coverVideo?: string; poster?: string; tracks: Entry[]; folders?: Entry[]; work?: Work; tree?: Entry[]; docs?: Entry[]; editions?: WorkEdition[]; pv?: Pv; series?: 'on' | 'off' }
import type { AudioTrack } from './audioTracks'

export type PlayInfo = {
  mode: 'direct' | 'remux' | 'transcode' | 'unsupported'
  url: string
  durationMs: number
  reason?: string
  video?: string // the picture's codec, when the file is known to have one
  pieces?: string // where the same stream comes in short pieces (see pieces.ts)
  videoCopy?: boolean // transcode: true when only the audio is converted
  qualities?: string[] // videos: 'original' plus lower heights the server can convert to
  audioTracks?: AudioTrack[] // given when there are two or more
  audio?: number // the one this answer plays, 0 (the first) left out
}

export class ApiError extends Error {
  status: number
  field?: string
  msg?: string
  volume?: string // the drive label of a 409 "offline"
  raw: string // what the server said, not translated
  needsCode?: boolean // signing in: two-step login asks for a code
  constructor(message: string, status: number, field?: string, msg?: string, volume?: string) {
    super(tx(message)) // the common server messages are in the dictionary; codes such as 'offline' are not
    this.raw = message
    this.status = status
    this.field = field
    this.msg = msg && tx(msg)
    this.volume = volume
  }
}

let csrf = ''
export const csrfToken = () => csrf // for a request that has to outlive the page
const unauthorizedSubs = new Set<() => void>()
export function onUnauthorized(fn: () => void): () => void {
  unauthorizedSubs.add(fn)
  return () => unauthorizedSubs.delete(fn)
}

export async function call<T>(method: string, url: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const headers: Record<string, string> = {}
  if (method !== 'GET') headers['X-CSRF-Token'] = csrf
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const res = await fetch(url, {
    method,
    headers,
    credentials: 'same-origin',
    signal,
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  let data: any = null
  try {
    data = await res.json()
  } catch {
    /* empty or non-JSON body */
  }
  if (!res.ok) {
    if (res.status === 401) unauthorizedSubs.forEach((f) => f())
    const err = new ApiError(data?.error ?? res.statusText ?? tx('request failed'), res.status, data?.field, data?.msg, data?.volume)
    err.needsCode = data?.needsCode === true
    throw err
  }
  return data as T
}

// send posts a form (a file): the browser writes its own Content-Type.
export async function send<T>(url: string, form: FormData): Promise<T> {
  const res = await fetch(url, { method: 'POST', headers: { 'X-CSRF-Token': csrf }, credentials: 'same-origin', body: form })
  const data: any = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(data?.error ?? res.statusText ?? tx('request failed'), res.status)
  return data as T
}

const q = encodeURIComponent

export async function needsSetup(): Promise<boolean> {
  return (await call<{ needsSetup: boolean }>('GET', '/api/setup')).needsSetup
}

export const api = {
  ls: (path: string, sort?: string, order?: string) =>
    call<{ path: string; entries: Entry[]; series?: 'on' | 'off' }>(
      'GET',
      `/api/ls?path=${q(path)}` + (sort ? `&sort=${q(sort)}` : '') + (order ? `&order=${q(order)}` : ''),
    ),
  tree: (path: string) => call<TreeNode[]>('GET', `/api/tree?path=${q(path)}`),
  roots: () => call<{ name: string; path?: string }[]>('GET', '/api/roots'),
  async me() {
    const m = await call<{ username: string; isAdmin: boolean; csrf: string }>('GET', '/api/me')
    csrf = m.csrf
    return m
  },
  active: () => call<void>('POST', '/api/active'),
  libraries: () => call<Library[]>('GET', '/api/libraries'),
  library: (id: number, view: LibraryView, sort?: string, order?: string) =>
    call<{ library: Library; folders: LibraryFolder[]; entries: Entry[] }>(
      'GET',
      `/api/libraries/${id}/items?view=${q(view)}` + (sort ? `&sort=${q(sort)}` : '') + (order ? `&order=${q(order)}` : ''),
    ),
  createLibrary: (l: LibraryInput) => call<Library>('POST', '/api/libraries', l),
  updateLibrary: (id: number, l: LibraryInput) => call<Library>('PUT', `/api/libraries/${id}`, l),
  deleteLibrary: (id: number) => call<void>('DELETE', `/api/libraries/${id}`),
  reorderLibraries: (ids: number[]) => call<void>('PUT', '/api/libraries/order', { ids }),
  volumes: () => call<Volume[]>('GET', '/api/volumes'),
  // signal: calls the search off, on the server too.
  search(p: SearchParams, signal?: AbortSignal) {
    const parts = ['q=' + q(p.q)]
    if (p.kinds?.length) parts.push('kind=' + p.kinds.join(','))
    for (const t of p.tags ?? []) parts.push('tag=' + q(t))
    for (const t of p.notTags ?? []) parts.push('notag=' + q(t))
    for (const t of p.terms ?? []) parts.push(t.kind + '=' + q(t.name))
    if (p.released) parts.push('released=' + p.released)
    if (p.watched) parts.push('watched=' + p.watched)
    if (p.favorite) parts.push('favorite=1')
    if (p.stars) parts.push('stars=' + p.stars)
    if (p.in) parts.push('in=' + q(p.in))
    if (p.limit) parts.push('limit=' + p.limit)
    return call<SearchResult>('GET', '/api/search?' + parts.join('&'), undefined, signal)
  },
  tags: () => call<TagCount[]>('GET', '/api/tags'),
  terms: () => call<TermLists>('GET', '/api/terms'),
  setWork: (path: string, code: string) => call<{ work: Work | null; label?: string }>('PUT', '/api/work', { path, code }),
  findWork: (text: string) => call<{ results: FoundWork[] }>('GET', '/api/work/find?q=' + q(text)),
  metadata: () => call<MetadataStatus>('GET', '/api/metadata'),
  workByCover: (path: string) => call<CoverSearch>('POST', '/api/work/by-cover', { path }),
  workGuesses: (path: string) => call<{ guesses: GuessWork[]; hasPicture: boolean }>('GET', '/api/work/guesses?path=' + q(path)),
  services: () => call<ServiceSettings>('GET', '/api/services'),
  checkService: (service: 'proxy' | ServiceUsage['service']) => call<{ ok: boolean; detail: string; at: number }>('POST', '/api/services/check', { service }),
  saveServices: (c: ServiceChange) => call<ServiceSettings>('PUT', '/api/services', c),
  translate: (names: string[]) => call<{ names: Record<string, string>; problem: string }>('POST', '/api/translate', { names }),
  setTags: (path: string, tags: string[]) => call<void>('PUT', '/api/tags', { path, tags }),
  // at: when the place was reached (ms), for one sent late.
  saveProgress: (path: string, positionMs: number, durationMs: number, at?: number) =>
    call<void>('PUT', '/api/progress', { path, positionMs: Math.round(positionMs), durationMs: Math.round(durationMs), at }),
  setWatched: (paths: string[], watched: boolean) => call<void>('PUT', '/api/watched', { paths, watched }),
  setFavorite: (paths: string[], favorite: boolean) => call<void>('PUT', '/api/favorite', { paths, favorite }),
  favorites: () => call<{ entries: Entry[] }>('GET', '/api/favorites'),
  setRating: (path: string, stars: number) => call<void>('PUT', '/api/rating', { path, stars }),
  history: () => call<{ entries: Entry[] }>('GET', '/api/history'),
  clearHistory: () => call<void>('DELETE', '/api/history'),
  playlists: () => call<PlaylistInfo[]>('GET', '/api/playlists'),
  playlist: (id: number) => call<PlaylistInfo & { entries: Entry[] }>('GET', `/api/playlists/${id}`),
  createPlaylist: (name: string, rule?: Rule) => call<PlaylistInfo>('POST', '/api/playlists', { name, rule }),
  // move puts a file right behind `after` ('' is the front).
  setPlaylist: (id: number, p: { name?: string; rule?: Rule; remove?: string[]; move?: string; after?: string }) => call<void>('PUT', `/api/playlists/${id}`, p),
  deletePlaylist: (id: number) => call<void>('DELETE', `/api/playlists/${id}`),
  addToPlaylist: (id: number, paths: string[]) => call<void>('POST', `/api/playlists/${id}/items`, { paths }),
  continueWatching: (limit = 20) => call<ContinueItem[]>('GET', `/api/continue?limit=${limit}`),
  folder: (path: string) => call<FolderData>('GET', `/api/folder?path=${q(path)}`),
  // keyframe: the time a remux asked to start at t really starts at (stream copy starts on a keyframe).
  keyframe: (id: number, t: number) => call<{ t: number }>('GET', `/api/keyframe/${id}?t=${t}`),
  // warm: the file is likely to be played next, from ms; wakes its drive and reads the start.
  warm: (id: number, ms: number) => call<void>('POST', `/api/warm/${id}?ms=${Math.round(ms)}`),
  // play: how to stream a file. q: the preferred quality ('1080', '720'; ignored when not offered);
  // force: the browser failed on the direct/remux stream, convert instead.
  play: (id: number, hevc: boolean, opts: { q?: string; force?: boolean; audio?: number } = {}) =>
    call<PlayInfo>('GET', `/api/play/${id}?hevc=${hevc ? 1 : 0}` + (opts.q && opts.q !== 'original' ? `&q=${opts.q}` : '') + (opts.force ? '&force=1' : '') + (opts.audio === undefined ? '' : `&audio=${opts.audio}`)),
  // subtitles: a video's subtitle tracks (files next to it, streams inside it) or a song's lyrics.
  subtitles: (id: number) => call<SubTrack[]>('GET', `/api/subtitles/${id}`),
  // subtitleText: one track as WebVTT text.
  async subtitleText(url: string, signal?: AbortSignal): Promise<string> {
    const r = await fetch(url, { credentials: 'same-origin', signal })
    if (!r.ok) {
      let msg = tx('Could not load the subtitles.')
      try { msg = ((await r.json()) as { error?: string }).error || msg } catch { /* not JSON */ }
      throw new Error(msg)
    }
    return r.text()
  },
  // ticket: a link that opens this one file for a while, for a player that can't sign in.
  ticket: (id: number) => call<{ url: string }>('POST', `/api/ticket/${id}`),
  health: () => call<Health>('GET', '/api/health'),
  settings: () => call<UserSettings>('GET', '/api/settings'),
  saveSettings: (p: Partial<UserSettings>) => call<UserSettings>('PUT', '/api/settings', p),
  async setup(u: string, p: string) {
    csrf = (await call<{ csrf: string }>('POST', '/api/setup', { username: u, password: p })).csrf
  },
  // code: two-step login, once the server has asked for it.
  async login(u: string, p: string, code?: string) {
    csrf = (await call<{ csrf: string }>('POST', '/api/login', { username: u, password: p, code })).csrf
  },
  async logout() {
    await call('POST', '/api/logout', {})
    csrf = ''
  },
  events(on: (type: string, data: any) => void): () => void {
    const es = new EventSource('/api/events')
    for (const t of ['thumb', 'dir', 'volume', 'library', 'covers']) {
      es.addEventListener(t, (e) => {
        try {
          on(t, JSON.parse((e as MessageEvent).data))
        } catch {
          /* ignore malformed event */
        }
      })
    }
    return () => es.close()
  },
}
