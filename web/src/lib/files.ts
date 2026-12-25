// Renaming, moving and deleting files, and finding copies: the calls, and what a change means for
// paths a page still knows.
import { t } from './i18n.svelte'
import { msg } from './i18n.svelte'
import { ApiError, call, type Entry, type FolderData } from './api'

export type Change = { from?: string; to?: string; dir?: boolean } // no to: it went to Delete; no from: it came back
export type Failure = { path: string; name: string; error: string }
export type ChangeResult = { batch?: number; done: Change[]; failed: Failure[]; note?: string; ask?: Smaller[] }
// A work that is to go though the copy that stays holds less.
export type Smaller = { path: string; name: string; files: number; bytes: number; keep: string; keepFiles: number; keepBytes: number }
type Task = { task: number; count: number; total: number; result?: ChangeResult }
export type Purging = { path: string; stamp: string; files: number; bytes: number; error?: string }
export type UpPlan = { path: string; to: string; name: string; newName?: string; count: number; renamed?: { path: string; name: string }[]; error?: string }
export type NamePreview = { path: string; name: string; dir?: boolean; newName?: string; missing?: string[]; cut?: boolean; error?: string }
export type Deleted = {
  id?: number; path: string; name: string; drive: string; from?: string; dir?: boolean; kind: Entry['kind']; size: number; files: number; at?: number; offline?: boolean; stamp?: string; partial?: boolean
}
export type Recent = { batch: number; kind: 'rename' | 'move' | 'delete' | 'restore'; count: number; from: string; to: string; at: number }
export type DupeStatus = {
  state: '' | 'running' | 'done' | 'stopped' | 'failed'; stage: '' | 'quick' | 'full'; minSize: number; now: boolean; waiting: boolean
  filesDone: number; filesAll: number; bytesDone: number; bytesAll: number; skipped: number; startedAt: number; endedAt: number
}
export type Copy = Entry & { drive: string; total: number; files: number }
export type DupeGroup = { key: string; title?: string; wasted: number; copies: Copy[] }

const q = encodeURIComponent
// Work that takes long goes on in the server; working hears how far it is.
export const tasks = { working: (_count: number, _total: number) => {}, wait: 400 }
async function change(path: string, body: unknown): Promise<ChangeResult> {
  let r = await call<ChangeResult | Task>('POST', path, body)
  for (let lost = 0; 'task' in r; ) {
    if (r.result) return r.result
    tasks.working(r.count, r.total)
    await new Promise((f) => setTimeout(f, tasks.wait))
    try { r = await call<Task>('GET', '/api/files/task?id=' + r.task); lost = 0 } catch (e) {
      if (e instanceof ApiError || ++lost > 20) throw new Error('lost') // how it ended is not known
    }
  }
  return r
}
export const filesApi = {
  below: (path: string) => call<{ entries: Entry[]; truncated?: boolean }>('GET', '/api/files/below?path=' + q(path)),
  about: (path: string) => call<{ first?: string; beside: string[] }>('GET', '/api/files/about?path=' + q(path)),
  rename: (items: { path: string; name: string }[], beside = false) => change('/api/files/rename', { items, beside }),
  names: (paths: string[], template: string, signal?: AbortSignal) => call<{ items: NamePreview[] }>('POST', '/api/files/names', { paths, template }, signal),
  planUp: (paths: string[], contents: boolean) => call<{ items: UpPlan[] }>('POST', '/api/files/up/plan', { paths, contents }),
  up: (paths: string[], contents: boolean) => change('/api/files/up', { paths, contents }),
  delete: (paths: string[]) => change('/api/files/delete', { paths }),
  undo: (batch: number) => change('/api/files/undo', { batch }),
  changes: () => call<{ changes: Recent[] }>('GET', '/api/files/changes'),
  deleted: () => call<{ items: Deleted[] }>('GET', '/api/files/deleted'),
  restore: (ids: number[]) => change('/api/files/restore', { ids }),
  // purgePlan counts all that would go for good; only what it answers can be sent to purge.
  purgePlan: (list: Deleted[]) => call<{ items: Purging[] }>('POST', '/api/files/purge/plan', { items: list.map(({ path, stamp }) => ({ path, stamp })) }),
  purge: (list: Purging[]) => change('/api/files/purge', { items: list.map(({ path, stamp }) => ({ path, stamp })), forGood: true }),
  dupes: () => call<DupeStatus>('GET', '/api/dupes'),
  dupesStart: (minSize: number, now: boolean) => call<DupeStatus>('POST', '/api/dupes/start', { minSize, now }),
  dupesStop: () => call<DupeStatus>('POST', '/api/dupes/stop'),
  dupeGroups: (works: boolean, offset = 0) =>
    call<{ groups: DupeGroup[]; total: number; wasted: number }>('GET', `/api/dupes/groups?offset=${offset}` + (works ? '&works=1' : '')),
  dupesDelete: (paths: string[], works: boolean, accept: Smaller[] = []) => change('/api/dupes/delete', { paths, works, accept }),
}

export const nameOf = (path: string) => path.slice(path.lastIndexOf('/') + 1)
export const dirOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf('/')))

// onDrive: the path of a copy without the drive, which is named beside it.
export function onDrive(c: Pick<Copy, 'path' | 'drive'>): string {
  const rest = c.path.slice(c.path.indexOf('/') + 1)
  return rest.startsWith(c.drive + '/') && !c.path.startsWith(c.drive + '/') ? rest.slice(c.drive.length + 1) : rest
}

// movedPath: where path is after the changes; null when it went to Delete.
export function movedPath(path: string, done: Change[]): string | null {
  for (const c of done) {
    if (!c.from || (path !== c.from && !path.startsWith(c.from + '/'))) continue
    if (c.to === undefined) return null
    path = c.to + path.slice(c.from.length)
  }
  return path
}

// movedEntries: a list after the changes. here is the folder it shows (null: files of many
// folders), which something moved elsewhere leaves.
export function movedEntries(list: Entry[], done: Change[], here: string | null): Entry[] {
  if (!done.length) return list
  let same = true
  const out: Entry[] = []
  for (const e of list) {
    const path = movedPath(e.path, done)
    if (path === e.path) { out.push(e); continue }
    same = false
    if (path === null || (here !== null && dirOf(path) !== here)) continue
    const name = nameOf(path)
    out.push(name === e.name ? { ...e, path } : { ...e, path, name, label: undefined })
  }
  return same ? list : out
}

// movedFolder: the page of a folder after the changes; the folder itself is followed by going there.
export function movedFolder(d: FolderData, done: Change[]): FolderData {
  const l = (x: Entry[] | undefined) => x && movedEntries(x, done, null)
  const tree = l(d.tree), tracks = l(d.tracks)!, folders = l(d.folders)
  return tree === d.tree && tracks === d.tracks && folders === d.folders ? d : { ...d, tree, tracks, folders }
}

// canGuess: whether a list may show the changes before the server has made them. Not when a new
// name is taken there: two rows would stand for one file, and the next key press could hit the wrong one.
export function canGuess(list: Entry[], done: Change[]): boolean {
  const to = new Set(done.map((c) => c.to))
  return !list.some((e) => to.has(e.path))
}

const TOLD = { rename: msg('Renamed'), move: msg('Moved'), delete: msg('Deleted'), restore: msg('Put back') }
export type Doing = keyof typeof TOLD

// told: what happened, in one line.
export function told(kind: Doing, n: number, name: string): string {
  const what = n !== 1 ? t('{n} items', { n }) : name ? `“${name}”` : t('1 item') // no name: it is not to be said
  return kind === 'delete' ? t('{what} moved to Delete', { what }) : `${t(TOLD[kind])} ${what}`
}

// failures: why some were left as they are, in one line.
export function failures(failed: Failure[]): string {
  if (!failed.length) return ''
  if (failed.length === 1) return (failed[0].name ? `“${failed[0].name}”: ` : '') + t(failed[0].error)
  const same = !failed[0].name || failed.every((f) => f.error === failed[0].error)
  return t('{n} were left as they are. {error}', { n: failed.length, error: same ? t(failed[0].error) : `“${failed[0].name}”: ${t(failed[0].error)}` })
}

// nameParts: a file's name without its ending, which stays when it is typed over.
export function nameParts(name: string, isDir: boolean): { stem: string; ext: string } {
  const at = isDir ? -1 : name.lastIndexOf('.')
  return at > 0 && name.length - at <= 12 && !name.slice(at).includes(' ') ? { stem: name.slice(0, at), ext: name.slice(at) } : { stem: name, ext: '' }
}
