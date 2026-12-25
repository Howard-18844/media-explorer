// Plays converted video from short pieces (see /api/pieces). They are put into the element through
// Media Source, at the file's own times: a jump into what is loaded needs nothing, any other loads
// only what is there, and the last picture stays until the new one has come.
import { msg } from './i18n.svelte'
import { csrfToken } from './api'
import { hole, loaded, plan, rangesOf, around, toDrop, type Piece } from './piecePlan'

const AHEAD = 40 // seconds to load ahead
const AHEAD_BYTES = 60 << 20 // but no more than this
const BEHIND = 60 // seconds to keep for jumping back
const STARVED_MS = 8000 // no data for this long is worth a message

type Source = typeof MediaSource
// Newer iPhones have it under another name, and then only without AirPlay.
const mediaSource = (): Source | undefined =>
  typeof MediaSource !== 'undefined' ? MediaSource : (globalThis as { ManagedMediaSource?: Source }).ManagedMediaSource

// 'me.pieces' = 'off' in this browser goes back to the one-go streams, to compare the two.
const off = () => {
  try { return localStorage.getItem('me.pieces') === 'off' } catch { return false }
}
export const canPieces = () => !off() && !!mediaSource()
// canPlaylist: older iPhones put the pieces together by themselves.
export const canPlaylist = (el: HTMLMediaElement) => !off() && !!el.canPlayType('application/vnd.apple.mpegurl')
export const playlistUrl = (base: string) => withViewer(base.replace('?', '/index.m3u8?'))

// The server makes one stream for each viewer, so every open page is one.
const viewer = Math.random().toString(36).slice(2, 12)
const withViewer = (url: string, v = viewer) => `${url}&v=${v}`

function leave(v: string) {
  const token = csrfToken()
  void fetch(`/api/pieces/leave?v=${v}`, { method: 'POST', keepalive: true, headers: { 'X-CSRF-Token': token }, credentials: 'same-origin' }).catch(() => {})
}
export const leavePieces = () => leave(viewer)
// leavePrimed: nothing more will be played, so the head start is given up too.
let primed = false
export function leavePrimed() {
  if (primed) leave(viewer + 'n')
  primed = false
}

// prime has the server begin with a file that will play next.
export async function prime(base: string, start: number) {
  const ac = new AbortController()
  primed = true
  await fetch(withViewer(base, viewer + 'n') + `&at=${Math.round(start * 1000)}`, { credentials: 'same-origin', signal: ac.signal }).catch(() => {})
  ac.abort() // it is there now; it is fetched when it is played
}

export type PieceEvents = {
  fail: () => void // this way does not work here: use the old one
  changed: () => void // the file is another one now
  trouble: (msg: string) => void // nothing comes; it goes on trying. '': it came
  complete: () => void // the end of the file is loaded
}

type Load = { ac: AbortController; at: number; after?: number; piece?: Piece }

export class PieceStream {
  private ms: MediaSource
  private url: string
  private sb: SourceBuffer | null = null
  private pieces: Piece[] = []
  private load: Load | null = null
  private wake: (() => void) | null = null
  private closed = false
  private moved: boolean // the element has gone to where it is to start
  private version = ''
  private ahead = AHEAD
  private rate = 0 // bytes per second of video
  private soughtAt = 0
  private hasty = false
  private failures = 0
  private since = 0 // when it began to fail
  private broken = new Map<number, number>() // pieces that stopped half way, by their start
  private told = false
  private off: (() => void)[] = []

  constructor(private el: HTMLMediaElement, private base: string, private start: number, private duration: number, private on: PieceEvents) {
    const MS = mediaSource()!
    this.moved = start < 0.01
    if (typeof MediaSource === 'undefined') (el as HTMLMediaElement & { disableRemotePlayback: boolean }).disableRemotePlayback = true
    this.ms = new MS()
    this.url = URL.createObjectURL(this.ms)
    const listen = (t: EventTarget, name: string, f: () => void) => {
      t.addEventListener(name, f)
      this.off.push(() => t.removeEventListener(name, f))
    }
    listen(this.ms, 'sourceopen', () => {
      URL.revokeObjectURL(this.url)
      if (this.sb || this.closed) return
      this.ms.duration = this.duration
      void this.run()
    })
    listen(el, 'seeking', () => this.sought())
    listen(el, 'timeupdate', () => this.nudge())
    listen(el, 'waiting', () => this.stuck())
    // Closing the page: the server would notice by itself, only later.
    listen(window, 'pagehide', () => {
      leave(viewer)
      leavePrimed()
    })
    el.src = this.url
  }

  close() {
    if (this.closed) return
    this.closed = true
    this.off.forEach((f) => f())
    this.load?.ac.abort()
    this.nudge()
    URL.revokeObjectURL(this.url)
    leave(viewer)
  }

  // has: t can be shown at once.
  has(t: number) {
    return !!around(this.ranges, t)
  }

  private get at() {
    return this.moved ? this.el.currentTime : this.start
  }
  private get ranges() {
    try { return this.sb ? rangesOf(this.sb.buffered) : [] } catch { return [] } // taken from the element
  }
  private nudge() {
    this.wake?.()
    this.wake = null
  }
  private rest(ms?: number) {
    return new Promise<void>((r) => {
      const t = ms === undefined ? undefined : setTimeout(r, ms)
      this.wake = () => { clearTimeout(t); r() }
    })
  }

  // sought: the element jumped. What is being loaded goes on if it is what is needed now.
  private sought() {
    const now = performance.now()
    this.hasty = this.moved && now - this.soughtAt < 250
    this.soughtAt = now
    this.moved = true
    const t = this.el.currentTime, l = this.load
    if (l) {
      const from = l.piece?.start ?? l.at
      const coming = t >= from - 0.05 && t < from + 3
      const w = plan(this.pieces, this.ranges, t, this.ahead)
      const same = typeof w === 'object' && (l.after !== undefined ? w.after === l.after : false)
      if (!coming && !same && w !== 'enough') l.ac.abort()
      else if (w === 'enough' && !around(this.ranges, l.at)) l.ac.abort()
    }
    this.failures = 0
    this.stuck()
    this.nudge()
  }

  // stuck: runs meet with a hole of a few hundredths now and then.
  private stuck() {
    if (this.el.readyState >= 3 || !this.moved) return
    const to = hole(this.ranges, this.el.currentTime)
    if (to !== null) this.el.currentTime = to
  }

  private async run() {
    while (!this.closed) {
      this.pieces = loaded(this.pieces, this.ranges)
      const w = plan(this.pieces, this.ranges, this.at, this.ahead)
      if (w === 'end') {
        this.finish()
        await this.rest()
      } else if (w === 'enough') await this.rest()
      else if (this.hasty) {
        this.hasty = false
        await this.rest(150) // several jumps in a row: only the last one is worth a conversion
      } else {
        const l: Load = { ac: new AbortController(), ...w }
        this.load = l
        try {
          await this.fetch(l)
          this.failures = 0
          if (this.told) this.on.trouble('')
          this.told = false
        } catch (e) {
          if (!this.closed && !l.ac.signal.aborted) {
            // One that breaks off at the same place again and again will not get better.
            const at = l.piece?.start
            if (at !== undefined) this.broken.set(at, (this.broken.get(at) ?? 0) + 1)
            if (at !== undefined && this.broken.get(at)! >= 3) {
              this.close()
              this.on.fail()
            } else await this.failed(e)
          }
        }
        this.load = null
      }
    }
  }

  private finish() {
    if (this.ms.readyState !== 'open' || this.sb?.updating) return
    try { this.ms.endOfStream() } catch { /* closing */ }
    this.on.complete()
  }

  private async fetch(l: Load) {
    const u = withViewer(this.base) + (this.version && `&k=${this.version}`) +
      `&at=${Math.max(0, Math.round(l.at * 1000))}` + (l.after === undefined ? '' : `&after=${Math.round(l.after * 1000)}`)
    const res = await fetch(u, { credentials: 'same-origin', signal: l.ac.signal })
    if (!res.ok) {
      const msg = await res.json().then((d) => String(d?.error ?? ''), () => '')
      throw new Refused(res.status, msg)
    }
    this.version = res.headers.get('X-Version') ?? this.version
    const before = this.pieces.find((p) => p.start === l.after)
    if (res.status === 204) {
      if (before) before.last = true
      else if (this.sb) { // asked for a moment past the end
        if (this.ms.readyState === 'open') this.finish()
        await this.rest()
      } else throw new Refused(422, '')
      return
    }
    const type = res.headers.get('Content-Type') ?? ''
    const start = Number(res.headers.get('X-Piece-Start')) / 1000
    if (!this.sb) {
      if (!mediaSource()!.isTypeSupported(type)) throw new Refused(422, '')
      this.sb = this.ms.addSourceBuffer(type)
      this.sb.timestampOffset = -Number(res.headers.get('X-Offset') ?? 0)
      this.type = type
    } else if (type !== this.type) {
      this.sb.changeType(type)
      this.type = type
    }
    if (before) before.end = start
    const p: Piece = { start, done: false, tries: 1 + (this.pieces.find((x) => x.start === start)?.tries ?? 0) }
    this.pieces = [...this.pieces.filter((x) => x.start !== start), p]
    l.piece = p
    let size = 0
    let whole = false
    const body = res.body!.getReader()
    try {
      for (;;) {
        const { done, value } = await body.read()
        if (done) break
        size += value.length
        await this.append(value, l.ac.signal)
        this.since = 0
        this.stuck()
      }
      whole = true
    } finally {
      // The rest of a broken piece is forgotten at once: later, as after the end was reached,
      // it can no longer be, and what comes next would be read as part of it.
      if (!whole && !this.closed && this.ms.readyState === 'open') this.sb.abort()
    }
    p.done = true
    await this.tidy(size, start)
  }
  private type = ''

  private async append(b: Uint8Array<ArrayBuffer>, signal: AbortSignal) {
    for (let i = 0; ; i++) {
      if (this.closed || signal.aborted) throw new DOMException('', 'AbortError')
      try {
        this.sb!.appendBuffer(b)
        break
      } catch (e) {
        if ((e as DOMException).name !== 'QuotaExceededError') throw e
        // The browser holds less than thought: keep less, and wait until some of it was played.
        this.ahead = Math.max(8, this.ahead * 0.7)
        if (!(await this.drop(i ? 3 : 15, true))) await this.rest(1000)
      }
    }
    await this.settled()
  }
  private settled() {
    const sb = this.sb!
    if (!sb.updating) return Promise.resolve()
    return new Promise<void>((r) => sb.addEventListener('updateend', () => r(), { once: true }))
  }
  // drop makes room, see toDrop; false: there was nothing to throw away.
  private async drop(behind: number, full = false): Promise<boolean> {
    if (this.ms.readyState === 'closed') return false
    const gone = toDrop(this.ranges, this.at, behind, full)
    for (const [a, b] of gone) {
      this.sb!.remove(a, b)
      await this.settled()
    }
    if (gone.length) this.pieces = loaded(this.pieces, this.ranges)
    return gone.length > 0
  }
  private async tidy(size: number, start: number) {
    const r = this.ranges.find(([a, b]) => start >= a - 0.3 && start < b)
    const long = r ? r[1] - start : 0
    if (long > 0.5) {
      this.rate = Math.max(this.rate * 0.8, size / long)
      this.ahead = Math.min(this.ahead, Math.max(10, AHEAD_BYTES / this.rate))
    }
    await this.drop(BEHIND)
  }

  private async failed(e: unknown) {
    this.failures++
    this.since ||= Date.now()
    if (e instanceof Refused) {
      if (e.status === 409 && e.message === 'changed') {
        this.close()
        return this.on.changed()
      }
      // 503: the server could not look into the file just now, which passes like being busy (429).
      if (e.status === 422 || e.status === 404 || e.status === 400 || (e.status >= 500 && e.status !== 503 && this.failures > 2)) {
        this.close()
        return this.on.fail()
      }
    } else if (this.el.error || (e as DOMException)?.name === 'InvalidStateError') {
      return this.rest() // the element says what is wrong
    } else if (e instanceof DOMException && e.name !== 'NetworkError') {
      this.close()
      return this.on.fail()
    }
    if (!this.told && Date.now() - this.since > (e instanceof Refused && e.status !== 429 && e.status !== 503 ? 0 : STARVED_MS) && !around(this.ranges, this.at)) {
      this.told = true
      this.on.trouble(e instanceof Refused ? (e.status === 409 ? msg('This drive is not plugged in.') : e.message || msg('The server refused.'))
        : msg('The connection was lost. Playing goes on by itself once the server can be reached.'))
    }
    await this.rest(Math.min(4000, 400 * 2 ** (this.failures - 1)))
  }
}

class Refused extends Error {
  constructor(readonly status: number, msg: string) { super(msg) }
}
