import type { SubTrack } from './subtitles'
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
  thumb?: string
  mosaic?: number[]
  location?: string
  offline?: boolean
  added?: number
  count?: number // direct children of a folder
  tags?: string[]
  progress?: { positionMs: number; durationMs: number }
  item?: { tile: string; hover?: { kind: 'video' | 'image'; url: string }; main: number[]; mainKind?: 'audio' | 'video' }
}
export type UserSettings = {
  hoverSound: boolean
  hoverDelayMs: number
  hoverVolume: number
  tileSize: number
  view: 'grid' | 'details'
}
export type Health = { ok: boolean; version: string; vaapi: boolean; watch: '' | 'limited' }
export type TreeNode = { name: string; path: string; hasChildren: boolean; drive?: boolean; online?: boolean }
export type LibraryType = 'movies' | 'tv' | 'music' | 'photos' | 'mixed'
export type LibraryFolder = { root: string; rel: string; path: string; state: 'ok' | 'offline' | 'missing' }
export type Library = { id: number; name: string; type: LibraryType; icon: string; folders: LibraryFolder[] }
export type LibraryInput = { name: string; type: LibraryType; icon: string; folders: string[] }
export type Volume = { root: string; name: string; rel: string; online: boolean; reason?: string; free?: number; total?: number }
export type LibraryView = 'items' | 'folders' | 'files'
export type SearchParams = { q: string; kind?: string; tag?: string; in?: string; limit?: number }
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
export type FolderData = { entry: Entry; title: string; backdrop?: string; backdropVideo?: string; coverVideo?: string; poster?: string; tracks: Entry[] }
export type PlayInfo = {
  mode: 'direct' | 'remux' | 'transcode' | 'unsupported'
  url: string
  durationMs: number
  reason?: string
  videoCopy?: boolean // transcode: true when only the audio is converted
  qualities?: string[] // videos: 'original' plus lower heights the server can convert to
}

export class ApiError extends Error {
  status: number
  field?: string
  msg?: string
  volume?: string // the drive label of a 409 "offline"
  constructor(message: string, status: number, field?: string, msg?: string, volume?: string) {
    super(message)
    this.status = status
    this.field = field
    this.msg = msg
    this.volume = volume
  }
}

let csrf = ''
const unauthorizedSubs = new Set<() => void>()
export function onUnauthorized(fn: () => void): () => void {
  unauthorizedSubs.add(fn)
  return () => unauthorizedSubs.delete(fn)
}

async function call<T>(method: string, url: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  if (method !== 'GET') headers['X-CSRF-Token'] = csrf
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const res = await fetch(url, {
    method,
    headers,
    credentials: 'same-origin',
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
    throw new ApiError(data?.error ?? res.statusText ?? 'request failed', res.status, data?.field, data?.msg, data?.volume)
  }
  return data as T
}

const q = encodeURIComponent

export async function needsSetup(): Promise<boolean> {
  return (await call<{ needsSetup: boolean }>('GET', '/api/setup')).needsSetup
}

export const api = {
  ls: (path: string, sort?: string, order?: string) =>
    call<{ path: string; entries: Entry[] }>(
      'GET',
      `/api/ls?path=${q(path)}` + (sort ? `&sort=${q(sort)}` : '') + (order ? `&order=${q(order)}` : ''),
    ),
  tree: (path: string) => call<TreeNode[]>('GET', `/api/tree?path=${q(path)}`),
  roots: () => call<{ name: string }[]>('GET', '/api/roots'),
  async me() {
    const m = await call<{ username: string; isAdmin: boolean; csrf: string }>('GET', '/api/me')
    csrf = m.csrf
    return m
  },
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
  search(p: SearchParams) {
    const parts = ['q=' + q(p.q)]
    if (p.kind) parts.push('kind=' + q(p.kind))
    if (p.tag) parts.push('tag=' + q(p.tag))
    if (p.in) parts.push('in=' + q(p.in))
    if (p.limit) parts.push('limit=' + p.limit)
    return call<SearchResult>('GET', '/api/search?' + parts.join('&'))
  },
  tags: () => call<TagCount[]>('GET', '/api/tags'),
  setTags: (path: string, tags: string[]) => call<void>('PUT', '/api/tags', { path, tags }),
  saveProgress: (path: string, positionMs: number, durationMs: number) =>
    call<void>('PUT', '/api/progress', { path, positionMs: Math.round(positionMs), durationMs: Math.round(durationMs) }),
  continueWatching: (limit = 20) => call<ContinueItem[]>('GET', `/api/continue?limit=${limit}`),
  folder: (path: string) => call<FolderData>('GET', `/api/folder?path=${q(path)}`),
  // keyframe: the time a remux asked to start at t really starts at (stream copy starts on a keyframe).
  keyframe: (id: number, t: number) => call<{ t: number }>('GET', `/api/keyframe/${id}?t=${t}`),
  // play: how to stream a file. q: the preferred quality ('1080', '720'; ignored when not offered);
  // force: the browser failed on the direct/remux stream, convert instead.
  play: (id: number, hevc: boolean, opts: { q?: string; force?: boolean } = {}) =>
    call<PlayInfo>('GET', `/api/play/${id}?hevc=${hevc ? 1 : 0}` + (opts.q && opts.q !== 'original' ? `&q=${opts.q}` : '') + (opts.force ? '&force=1' : '')),
  // subtitles: a video's subtitle tracks (files next to it, streams inside it) or a song's lyrics.
  subtitles: (id: number) => call<SubTrack[]>('GET', `/api/subtitles/${id}`),
  // subtitleText: one track as WebVTT text.
  async subtitleText(url: string, signal?: AbortSignal): Promise<string> {
    const r = await fetch(url, { credentials: 'same-origin', signal })
    if (!r.ok) {
      let msg = 'Could not load the subtitles.'
      try { msg = ((await r.json()) as { error?: string }).error || msg } catch { /* not JSON */ }
      throw new Error(msg)
    }
    return r.text()
  },
  health: () => call<Health>('GET', '/api/health'),
  settings: () => call<UserSettings>('GET', '/api/settings'),
  saveSettings: (p: Partial<UserSettings>) => call<UserSettings>('PUT', '/api/settings', p),
  async setup(u: string, p: string) {
    csrf = (await call<{ csrf: string }>('POST', '/api/setup', { username: u, password: p })).csrf
  },
  async login(u: string, p: string) {
    csrf = (await call<{ csrf: string }>('POST', '/api/login', { username: u, password: p })).csrf
  },
  async logout() {
    await call('POST', '/api/logout', {})
    csrf = ''
  },
  events(on: (type: string, data: any) => void): () => void {
    const es = new EventSource('/api/events')
    for (const t of ['thumb', 'dir', 'volume', 'library']) {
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
