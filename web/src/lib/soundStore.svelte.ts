// The user's sound settings: used at once from this device's copy, kept on the server so they
// follow the user, and sent again later when the server could not be reached.
import { call } from './api'
import type { Silences } from './silence'
import { clean, mergeHearing, mergeLoops, type SoundSettings } from './soundSettings'

const KEY = 'me.sound'
const SEND_MS = 600
type Reply = { user: string; sound: Partial<SoundSettings> }
type Kept = { user: string; sound: Partial<SoundSettings>; unsent: (keyof SoundSettings)[]; server?: Partial<SoundSettings> }

export const loudness = (path: string) => call<{ path: string; lufs: number | null; measured: number; total: number }>('GET', '/api/loudness?path=' + encodeURIComponent(path))

export const silences = (path: string) => call<Silences>('GET', '/api/silences?path=' + encodeURIComponent(path))

export class SoundStore {
  s = $state.raw<SoundSettings>(clean(null))
  private user = ''
  private server = clean(null) // as last heard from the server
  private unsent = new Map<keyof SoundSettings, number>() // with the change it was last part of
  private changes = 0
  private timer: ReturnType<typeof setTimeout> | undefined
  private askedAt = 0
  private subs = new Set<() => void>()

  constructor() {
    try {
      const k = JSON.parse(localStorage.getItem(KEY) ?? 'null') as Kept | null
      if (k) {
        this.s = clean(k.sound)
        this.user = String(k.user ?? '')
        this.server = clean(k.server ?? k.sound)
        for (const u of k.unsent ?? []) if (u in this.s) this.unsent.set(u, 0)
      }
    } catch { /* nothing readable, or storage unavailable */ }
  }
  // onChange: f runs after every change, also one that came from the server.
  onChange(f: () => void): () => void {
    this.subs.add(f)
    return () => this.subs.delete(f)
  }
  set<K extends keyof SoundSettings>(key: K, value: SoundSettings[K]) {
    this.s = clean({ ...this.s, [key]: value })
    this.unsent.set(key, ++this.changes)
    this.changed()
    clearTimeout(this.timer)
    this.timer = setTimeout(() => void this.send(), SEND_MS)
  }
  // moved: files have new paths; the server has already taken its loops along.
  moved(at: (path: string) => string) {
    const keys = (s: SoundSettings) => ({ ...s, loops: Object.fromEntries(Object.entries(s.loops).map(([p, l]) => [at(p), l])) })
    if (!Object.keys(this.s.loops).some((p) => at(p) !== p)) return
    this.s = keys(this.s)
    this.server = keys(this.server)
    this.changed()
  }
  private changed() {
    this.keep()
    this.subs.forEach((f) => f())
  }
  private keep() {
    try { localStorage.setItem(KEY, JSON.stringify({ user: this.user, sound: this.s, unsent: [...this.unsent.keys()], server: this.server } satisfies Kept)) } catch { /* storage unavailable */ }
  }

  // start: call once the user is signed in. Asks again when the page comes back into view, for
  // what was changed on another device meanwhile.
  start(): () => void {
    void this.load()
    const vis = () => { if (!document.hidden && Date.now() - this.askedAt > 30_000) void this.load() }
    document.addEventListener('visibilitychange', vis)
    return () => {
      document.removeEventListener('visibilitychange', vis)
      clearTimeout(this.timer)
    }
  }
  async load() {
    if ((await this.fetch()) && this.unsent.size) void this.send()
  }
  // fetch takes in what other devices changed, keeping what is not sent yet.
  private async fetch(): Promise<boolean> {
    this.askedAt = Date.now()
    let r: Reply
    try {
      r = await call<Reply>('GET', '/api/sound')
    } catch {
      return false // the copy will do
    }
    if (r.user !== this.user) {
      // Someone else used this browser before: what they had left to send is not this user's.
      if (this.user) this.unsent.clear()
      this.user = r.user
    }
    const theirs = clean(r.sound)
    const mine: Partial<SoundSettings> = Object.fromEntries([...this.unsent.keys()].map((k) => [k, this.s[k]]))
    // These two hold many things: another device may have changed another one of them.
    if (mine.hearing) mine.hearing = mergeHearing(this.server.hearing, mine.hearing, theirs.hearing)
    if (mine.loops) mine.loops = mergeLoops(this.server.loops, mine.loops, theirs.loops)
    this.server = theirs
    this.s = clean({ ...theirs, ...mine })
    this.changed()
    return true
  }
  async send() {
    clearTimeout(this.timer)
    if ((this.unsent.has('hearing') || this.unsent.has('loops')) && !(await this.fetch())) return
    const keys = [...this.unsent.keys()]
    // Refused together, they are tried one by one, so that one bad part does not take the others along.
    if (keys.length && (await this.put(keys)) === 'refused' && keys.length > 1) for (const k of keys) await this.put([k])
  }
  private async put(keys: (keyof SoundSettings)[]): Promise<'ok' | 'later' | 'refused'> {
    const sent = keys.map((k) => [k, this.unsent.get(k)] as const)
    let res: 'ok' | 'refused' = 'ok'
    try {
      this.server = clean((await call<Reply>('PUT', '/api/sound', Object.fromEntries(keys.map((k) => [k, this.s[k]])))).sound)
    } catch (e) {
      const status = (e as { status?: number }).status
      if (status === undefined || status >= 500 || status === 401 || status === 403) return 'later'
      if (keys.length > 1) return 'refused'
      res = 'refused' // for good: sending the same again changes nothing
    }
    for (const [k, n] of sent) if (this.unsent.get(k) === n) this.unsent.delete(k)
    this.keep()
    return res
  }
}
export const soundStore = new SoundStore()
