// The log of actions: what the server wrote down (/api/log), and the words for it.
import { msg, t } from './i18n.svelte'
import { call } from './api'
import type { IconName } from '../components/Icon.svelte'

export type LogEntry = { id: string; at: number; user?: string; ip?: string; do: string; on?: string[]; count?: number; with?: Record<string, string | number | boolean>; failed?: string }
export type LogPage = { on: boolean; entries: LogEntry[]; more: boolean; users: string[] | null }

export type Group = 'play' | 'files' | 'marks' | 'details' | 'settings' | 'account' | 'server'
export const GROUPS: { v: Group; label: string; icon: IconName }[] = [
  { v: 'play', label: msg('Plays'), icon: 'play' }, { v: 'files', label: msg('Files'), icon: 'folder' }, { v: 'marks', label: msg('Lists and marks'), icon: 'heart' },
  { v: 'details', label: msg('Works and subtitles'), icon: 'edit' }, { v: 'settings', label: msg('Settings'), icon: 'wand' },
  { v: 'account', label: msg('Accounts'), icon: 'home' }, { v: 'server', label: msg('Server'), icon: 'drive' },
]

type Action = [Group, IconName, string]
// By what was asked of the server. logbook.test.ts checks that none is missing.
export const ACTIONS: Record<string, Action> = {
  play: ['play', 'play', msg('Played')],
  'DELETE /api/history': ['play', 'trash', msg('Cleared the history')],
  'POST /api/pick': ['play', 'wand', msg('Asked “What should I play?”')],
  'POST /api/pick/feedback': ['play', 'wand', msg('Gave a verdict on a pick')],
  'POST /api/surprise': ['play', 'wand', msg('Asked for a surprise')],

  'POST /api/files/delete': ['files', 'trash', msg('Moved to Delete')],
  'POST /api/files/purge': ['files', 'trash', msg('Deleted for good')],
  'POST /api/files/restore': ['files', 'undo', msg('Put back')],
  'POST /api/files/undo': ['files', 'undo', msg('Undid a change')],
  'POST /api/files/rename': ['files', 'edit', msg('Renamed')],
  'POST /api/files/up': ['files', 'up', msg('Moved up a folder')],
  'POST /api/upload': ['files', 'upload', msg('Started an upload')],
  'POST /api/upload/{id}/finish': ['files', 'upload', msg('Finished an upload')],
  'DELETE /api/upload/{id}': ['files', 'close', msg('Stopped an upload')],
  'GET /api/zip': ['files', 'download', msg('Downloaded as ZIP')],
  'POST /api/zip': ['files', 'download', msg('Downloaded as ZIP')],
  'POST /api/dupes/start': ['files', 'copies', msg('Started the search for duplicates')],
  'POST /api/dupes/stop': ['files', 'copies', msg('Stopped the search for duplicates')],
  'POST /api/dupes/delete': ['files', 'copies', msg('Deleted duplicates')],

  'PUT /api/favorite': ['marks', 'heart', msg('Changed a favourite')],
  'PUT /api/rating': ['marks', 'star', msg('Rated')],
  'PUT /api/watched': ['marks', 'check', msg('Marked as watched or not')],
  'PUT /api/tags': ['marks', 'edit', msg('Changed tags')],
  'PUT /api/blocked': ['marks', 'unseen', msg('Changed a blocked tag')],
  'PUT /api/follows': ['marks', 'heart', msg('Changed who is followed')],
  'POST /api/playlists': ['marks', 'plus', msg('Made a playlist')],
  'PUT /api/playlists/{id}': ['marks', 'edit', msg('Changed a playlist')],
  'DELETE /api/playlists/{id}': ['marks', 'trash', msg('Removed a playlist')],
  'POST /api/playlists/{id}/items': ['marks', 'plus', msg('Added to a playlist')],
  'POST /api/bookmarks': ['marks', 'plus', msg('Set a bookmark')],
  'PUT /api/bookmarks/{id}': ['marks', 'edit', msg('Changed a bookmark')],
  'DELETE /api/bookmarks/{id}': ['marks', 'trash', msg('Removed a bookmark')],
  'PUT /api/searches': ['marks', 'search', msg('Saved a search')],
  'DELETE /api/searches/{id}': ['marks', 'trash', msg('Removed a saved search')],
  'POST /api/series': ['marks', 'plus', msg('Made a series')],
  'PUT /api/series/{id}': ['marks', 'edit', msg('Changed a series')],
  'DELETE /api/series/{id}': ['marks', 'trash', msg('Removed a series')],
  'PUT /api/series/pref': ['marks', 'edit', msg('Changed whether a folder shows as a series')],
  'POST /api/series/possible/no': ['marks', 'close', msg('Said that something is not a series')],
  'DELETE /api/series/possible/no': ['marks', 'undo', msg('Showed all possible series again')],
  'PUT /api/home/filter': ['marks', 'home', msg('Chose the folders of Home')],

  'PUT /api/work': ['details', 'edit', msg('Corrected the details of a work')],
  'PUT /api/covers': ['details', 'photos', msg('Changed a cover')],
  'PUT /api/covers/position': ['details', 'photos', msg('Moved a cover')],
  'PUT /api/covers/pv': ['details', 'movies', msg('Chose a PV')],
  'POST /api/covers/upload': ['details', 'upload', msg('Uploaded a cover')],
  'POST /api/subs/add': ['details', 'plus', msg('Added a subtitle')],
  'DELETE /api/subs/added/{id}': ['details', 'trash', msg('Removed a subtitle')],
  'PUT /api/subs/link': ['details', 'edit', msg('Chose a subtitle')],
  'PUT /api/subs/offset': ['details', 'clock', msg('Moved subtitles in time')],
  'POST /api/subs/translation': ['details', 'edit', msg('Asked for a translation')],
  'POST /api/subs/hear': ['details', 'mic', msg('Asked for subtitles from the sound')],
  'POST /api/subs/jav': ['details', 'search', msg('Looked for JAV subtitles')],
  'subs found': ['details', 'check', msg('Found subtitles')],
  'DELETE /api/subs/hear': ['details', 'mic', msg('Stopped subtitles from the sound')],

  'POST /api/libraries': ['settings', 'plus', msg('Made a library')],
  'PUT /api/libraries/{id}': ['settings', 'edit', msg('Changed a library')],
  'DELETE /api/libraries/{id}': ['settings', 'trash', msg('Removed a library')],
  'PUT /api/libraries/order': ['settings', 'list', msg('Ordered the libraries')],
  'PUT /api/ahead': ['settings', 'photos', msg('Changed making pictures ahead of time')],
  'PUT /api/helpers': ['settings', 'copies', msg('Changed the helper copies')],
  'DELETE /api/helpers': ['settings', 'trash', msg('Cleared the helper copies')],
  'PUT /api/schedule': ['settings', 'clock', msg('Changed the background work')],
  'PUT /api/services': ['settings', 'edit', msg('Changed the proxy or keys')],
  'PUT /api/sound': ['settings', 'music', msg('Changed the sound')],
  'PUT /api/subs/jav': ['settings', 'search', msg('Changed looking for JAV subtitles')],
  'PUT /api/hear': ['settings', 'mic', msg('Changed the speech settings')],
  'POST /api/hear/model': ['settings', 'download', msg('Downloaded a speech model')],
  'POST /api/hear/colab': ['settings', 'mic', msg('Started signing in to Google Colab')],
  'PUT /api/hear/colab': ['settings', 'mic', msg('Signed in to Google Colab')],
  'DELETE /api/hear/colab': ['settings', 'mic', msg('Signed out of Google Colab')],
  'POST /api/hear/colab/test': ['settings', 'mic', msg('Tried Google Colab')],
  'DELETE /api/hear/model': ['settings', 'trash', msg('Removed a speech model')],

  'POST /api/login': ['account', 'check', msg('Signed in')],
  'POST /api/logout': ['account', 'out', msg('Signed out')],
  'POST /api/setup': ['account', 'home', msg('Set the app up')],
  'PUT /api/me/password': ['account', 'edit', msg('Changed the own password')],
  'POST /api/me/otp/start': ['account', 'edit', msg('Began to set up two-step login')],
  'POST /api/me/otp/confirm': ['account', 'check', msg('Turned two-step login on')],
  'POST /api/me/otp/off': ['account', 'close', msg('Turned two-step login off')],
  'POST /api/me/otp/codes': ['account', 'edit', msg('Made new spare codes')],
  'POST /api/users': ['account', 'plus', msg('Made an account')],
  'DELETE /api/users/{id}': ['account', 'trash', msg('Removed an account')],
  'PUT /api/users/{id}/password': ['account', 'edit', msg('Changed the password of an account')],
  'PUT /api/users/{id}/folders': ['account', 'folder', msg('Changed the folders of an account')],
  'DELETE /api/users/{id}/otp': ['account', 'close', msg('Turned two-step login off for an account')],

  start: ['server', 'play', msg('The server started')],
  stop: ['server', 'pause', msg('The server stopped')],
  server: ['server', 'warn', msg('The server reported a problem')],
}

export const actionOf = (e: LogEntry): Action => ACTIONS[e.do] ?? ['settings', 'edit', e.do]

// headline: what happened. For a switch, which way it went.
export function headline(e: LogEntry): string {
  const w = e.with ?? {}
  if (e.failed && e.do === 'POST /api/login') return t('Could not sign in')
  if (e.do === 'PUT /api/favorite' && typeof w.favorite === 'boolean') return w.favorite ? t('Made a favourite') : t('No longer a favourite')
  if (e.do === 'PUT /api/watched' && typeof w.watched === 'boolean') return w.watched ? t('Marked as watched') : t('Marked as not watched')
  if (e.do === 'PUT /api/blocked' && typeof w.blocked === 'boolean') return w.blocked ? t('Blocked a tag') : t('Unblocked a tag')
  if (e.do === 'PUT /api/follows' && typeof w.on === 'boolean') return w.on ? t('Followed') : t('No longer follows')
  if (e.do === 'PUT /api/rating' && typeof w.stars === 'number') return w.stars ? t('Rated {n} of 5', { n: w.stars }) : t('Took the rating away')
  if (e.do === 'PUT /api/ahead' && typeof w.on === 'boolean') return w.on ? t('Turned on pictures ahead of time') : t('Turned off pictures ahead of time')
  return t(actionOf(e)[2])
}

// aside: what else is known, besides the files: a new name, tags, a version.
export function aside(e: LogEntry): string {
  const w = e.with ?? {}
  const access = [w.isAdmin === true ? t('Admin') : '', w.limited === false && e.do.startsWith('PUT') ? t('All folders') : '', w.limited === true ? t('Only: {folders}', { folders: String(w.folders ?? '–') }) : '']
  return ['name', 'tag', 'tags', 'username', 'note', 'model', 'version'].map((k) => w[k]).concat(typeof w.to === 'string' ? '→ ' + w.to : '', access).filter((v) => typeof v === 'string' && v).join(' · ')
}

// problem: why it did not work, and of how much.
export function problem(e: LogEntry): string {
  const w = e.with ?? {}
  const why = t(e.failed ?? '')
  if (e.do === 'server' || e.do === 'POST /api/login') return why
  if (typeof w.failed !== 'number') return t('Did not work: {why}', { why })
  return t('{n} of {all} did not work: {why}', { n: w.failed, all: w.failed + Number(w.done ?? 0), why })
}

// isPath: what the entry is about are files and folders, not names of lists or people.
export const isPath = (e: LogEntry) => e.do === 'play' || e.do === 'subs found' || (!/\/(playlists|series|libraries|users|searches)\/\{id\}/.test(e.do) && !!e.on?.[0]?.includes('/'))

export const baseOf = (path: string) => path.slice(path.lastIndexOf('/') + 1)
export const folderOfPath = (path: string) => (path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '')

// actionsSaying: the actions whose words, as shown now, have q in them.
export function actionsSaying(q: string): string[] {
  const s = q.trim().toLowerCase()
  const says = (e: Partial<LogEntry>) => headline({ id: '', at: 0, do: '', ...e }).toLowerCase().includes(s)
  const set = (on: boolean) => ({ favorite: on, watched: on, blocked: on, on, stars: on ? 5 : 0 })
  return Object.keys(ACTIONS).filter((k) => says({ do: k }) || says({ do: k, with: set(true) }) || says({ do: k, with: set(false) }) || says({ do: k, failed: 'x' }))
}

export type LogFilter = { group: Group | ''; user: string; q: string; failed: boolean }
export function getLog(f: LogFilter, before = ''): Promise<LogPage> {
  const p = new URLSearchParams()
  if (f.group) p.set('do', Object.keys(ACTIONS).filter((k) => ACTIONS[k][0] === f.group).join(','))
  if (f.user) p.set('user', f.user)
  if (f.q.trim()) {
    p.set('q', f.q.trim())
    const said = actionsSaying(f.q)
    if (said.length) p.set('or', said.join(','))
  }
  if (f.failed) p.set('failed', '1')
  if (before) p.set('before', before)
  return call<LogPage>('GET', '/api/log?' + p)
}

// byDay: the entries under the day they fall on, in the order given.
export function byDay(list: LogEntry[]): { day: number; entries: LogEntry[] }[] {
  const out: { day: number; entries: LogEntry[] }[] = []
  for (const e of list) {
    const day = new Date(e.at).setHours(0, 0, 0, 0)
    if (out.at(-1)?.day !== day) out.push({ day, entries: [] })
    out.at(-1)!.entries.push(e)
  }
  return out
}
