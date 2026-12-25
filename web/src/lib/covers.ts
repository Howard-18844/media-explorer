import { t as tx } from './i18n.svelte'
import { ApiError, api, call, type Entry } from './api'

// Choosing the cover of a folder, how it lies where it is cut, and the folder's PV.

export type CoverView = 'cover' | 'position' | 'pv'
export type Position = { x: number; y: number } // percent from the left and from the top
// Pv: a video in the folder (url: plays small and silent as it is), or DLsite's sample video.
export type Pv = { entry?: Entry; url?: string; sample?: string }
export type CoverFile = { entry: Entry; loops?: boolean }
export type DlPicture = { picture: string; url: string }
export type CoverState = {
  cover: string
  clip?: boolean
  source: 'chosen' | 'above' | 'folder' | 'dlsite' | ''
  file?: string // the chosen file
  missing?: boolean // it is not there now
  below?: boolean
  folders: number
  backdrop?: string
  position?: Position
  backdropPosition?: Position
  files: CoverFile[]
  dlsite: boolean
  pictures: DlPicture[] | null // null: DLsite was not asked yet
  sample?: boolean
  canSave: boolean
  pvChoice: 'auto' | 'file' | 'sample' | 'none'
  pvFile?: string
  pv?: Pv
}
export type CoverChange = { source?: 'file' | 'dlsite' | 'frame' | ''; file?: string; at?: number; picture?: string; save?: boolean; below?: boolean }

const q = encodeURIComponent
export const coverApi = {
  get: (path: string) => call<CoverState>('GET', '/api/covers?path=' + q(path)),
  set: (path: string, change: CoverChange) => call<CoverState>('PUT', '/api/covers', { path, ...change }),
  place: (path: string, what: 'cover' | 'backdrop', position: Position | null) => call<CoverState>('PUT', '/api/covers/position', { path, what, position }),
  pv: (path: string, choice: CoverState['pvChoice'], file = '') => call<CoverState>('PUT', '/api/covers/pv', { path, choice, file }),
  dlsite: (path: string) => call<{ pictures: DlPicture[]; sample: boolean }>('GET', '/api/covers/dlsite?path=' + q(path)),
}

// Pictures of a video: the one that makes a good cover, and the one at a time (ms).
export const frameApi = {
  best: (file: string, signal: AbortSignal) => call<{ at: number; durationMs: number }>('GET', '/api/covers/frame/best?file=' + q(file), undefined, signal),
  picture: async (file: string, at: number, signal: AbortSignal): Promise<Blob> => {
    const r = await fetch(`/api/covers/frame?file=${q(file)}&at=${at}`, { credentials: 'same-origin', signal })
    if (!r.ok) throw new ApiError((await r.json().catch(() => null))?.error ?? r.statusText, r.status)
    return r.blob()
  },
}

// upload sends a file as it is (nothing of it is held in memory) and says how far it has come, 0 to 1.
export async function upload(path: string, file: File, below: boolean, onProgress: (part: number) => void, signal: AbortSignal): Promise<CoverState> {
  const { csrf } = await api.me()
  return new Promise((resolve, reject) => {
    if (signal.aborted) return reject(new DOMException('stopped', 'AbortError'))
    const x = new XMLHttpRequest()
    x.open('POST', `/api/covers/upload?path=${q(path)}&name=${q(file.name)}${below ? '&below=1' : ''}`)
    x.setRequestHeader('X-CSRF-Token', csrf)
    x.responseType = 'json'
    x.upload.onprogress = (e) => { if (e.lengthComputable) onProgress(e.loaded / e.total) }
    x.onload = () => {
      const r = x.response as (CoverState & { error?: string; volume?: string }) | null
      if (x.status === 200 && r) resolve(r)
      else reject(new ApiError(r?.error ?? tx('The upload failed. Try again.'), x.status, undefined, undefined, r?.volume))
    }
    x.onerror = () => reject(new ApiError(tx('The connection was lost. Try again.'), 0))
    x.onabort = () => reject(new DOMException('stopped', 'AbortError'))
    signal.addEventListener('abort', () => x.abort())
    x.send(file)
  })
}

const MB = 1024 * 1024
// refusal: why a file can't be a cover, before anything is sent; '' when it may (the server looks inside).
export function refusal(f: { name: string; size: number }): string {
  const ext = f.name.slice(f.name.lastIndexOf('.') + 1).toLowerCase()
  const clip = CLIPS.has(ext)
  if (!clip && !STILLS.has(ext)) return tx('Use a JPG, PNG, WebP or GIF picture, or an MP4 or WebM video.')
  if (!f.size) return tx('That file is empty.')
  if (f.size > (clip ? 512 : 32) * MB) return clip ? tx('That video is larger than 512 MB.') : tx('That picture is larger than 32 MB.')
  return ''
}
const STILLS = new Set(['jpg', 'jpeg', 'png', 'webp', 'gif'])
const CLIPS = new Set(['mp4', 'm4v', 'mov', 'webm'])
// canLoop: by its name, a video that can play in the page as it is.
export const canLoop = (name: string) => CLIPS.has(name.slice(name.lastIndexOf('.') + 1).toLowerCase())

// positionOf: how the picture at an address lies, for object-position and background-position
// ('' when nobody moved it). The address carries it, so it is right wherever the picture is shown.
export function positionOf(url: string | undefined): string {
  const m = /[?&]pos=(\d+)-(\d+)/.exec(url ?? '')
  return m ? `${m[1]}% ${m[2]}%` : ''
}
export const withoutPosition = (url: string) => url.replace(/([?&])pos=\d+-\d+(&|$)/, (_, a, b) => (b ? a : ''))
// sized: the address of a cover at about that size.
export const sized = (url: string, v: 256 | 512) => url + (url.includes('?') ? '&' : '?') + 'v=' + v

const clamp = (n: number) => Math.max(0, Math.min(100, Math.round(n)))
// pointed: the position under a pointer over the whole picture.
export const pointed = (r: { left: number; top: number; width: number; height: number }, x: number, y: number): Position =>
  ({ x: clamp(((x - r.left) / r.width) * 100), y: clamp(((y - r.top) / r.height) * 100) })
// stepped: the position after a key; null for keys that don't move it.
export function stepped(p: Position, key: string, big: boolean): Position | null {
  const d = big ? 10 : 2
  const by = { ArrowLeft: [-d, 0], ArrowRight: [d, 0], ArrowUp: [0, -d], ArrowDown: [0, d] }[key]
  return by ? { x: clamp(p.x + by[0]), y: clamp(p.y + by[1]) } : null
}
// window: the part of a picture (ratio: width / height) that a box of another shape shows, in
// percent of the picture.
export function shownPart(ratio: number, box: number, p: Position) {
  const w = Math.min(1, box / ratio), h = Math.min(1, ratio / box)
  return { left: (1 - w) * p.x, top: (1 - h) * p.y, width: w * 100, height: h * 100 }
}

// firstTrack: where Play starts: not with the PV, unless there is nothing else.
export const firstTrack = (tracks: Entry[], pv?: Pv, hideWatched = false): Entry | undefined => {
  const list = tracks.filter((t) => t.path !== pv?.entry?.path)
  return (hideWatched && list.find((t) => !t.watched)) || list[0] || tracks[0]
}
