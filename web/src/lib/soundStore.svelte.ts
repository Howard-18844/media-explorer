// The user's sound settings: used at once from this device's copy, kept on the server so they
// follow the user, and sent again later when the server could not be reached.
import { call } from './api'
import { clean, type SoundSettings } from './soundSettings'

const KEY = 'me.sound'
const SEND_MS = 600
type Reply = { user: string; sound: Partial<SoundSettings> }
type Kept = { user: string; sound: Partial<SoundSettings>; unsent: (keyof SoundSettings)[] }

export const loudness = (path: string) => call<{ path: string; lufs: number | null; measured: number; total: number }>('GET', '/api/loudness?path=' + encodeURIComponent(path))

export class SoundStore {
  s = $state.raw<SoundSettings>(clean(null))
  private user = ''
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
  private changed() {
    this.keep()
    this.subs.forEach((f) => f())
  }
  private keep() {
    try { localStorage.setItem(KEY, JSON.stringify({ user: this.user, sound: this.s, unsent: [...this.unsent.keys()] } satisfies Kept)) } catch { /* storage unavailable */ }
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
    this.askedAt = Date.now()
    let r: Reply
    try {
      r = await call<Reply>('GET', '/api/sound')
    } catch {
      return // the copy will do
    }
    if (r.user !== this.user) {
      // Someone else used this browser before: what they had left to send is not this user's.
      if (this.user) this.unsent.clear()
      this.user = r.user
    }
    const mine = Object.fromEntries([...this.unsent.keys()].map((k) => [k, this.s[k]]))
    this.s = clean({ ...r.sound, ...mine })
    this.changed()
    if (this.unsent.size) void this.send()
  }
  async send() {
    clearTimeout(this.timer)
    const sent = new Map(this.unsent)
    if (!sent.size) return
    try {
      await call<Reply>('PUT', '/api/sound', Object.fromEntries([...sent.keys()].map((k) => [k, this.s[k]])))
    } catch (e) {
      const status = (e as { status?: number }).status
      // Refused for good (400, 413): sending the same again changes nothing.
      if (status === undefined || status >= 500 || status === 401 || status === 403) return
    }
    for (const [k, n] of sent) if (this.unsent.get(k) === n) this.unsent.delete(k)
    this.keep()
  }
}
export const soundStore = new SoundStore()
