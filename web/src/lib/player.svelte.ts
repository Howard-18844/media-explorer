// The one media player of the app. The <video> element lives in PlayerStage (kept mounted while
// something is queued, so audio keeps playing when the player view is closed); PlayerBar and the
// playlist drive it through this store.
import { msg, t as tx } from './i18n.svelte'
import { tick } from 'svelte'
import { api, type Entry, type PlayInfo } from './api'
import { nextIndex, prevIndex, shuffled, type Repeat } from './playlist'
import { countsAsWatched, resumeAt, shouldSave, type Progress } from './progress'
import { native, onNative } from './native'
import { canPieces, canPlaylist, leavePieces, leavePrimed, PieceStream, playlistUrl, prime } from './pieces'
import { phoneLang, phoneQueue, phoneSubs, type PhoneRequest } from './phone'
import { clampSeek, displayTime, withStart } from './remux'
import { activeCues, parseVTT, pickTrack, prefFor, type Cue, type SubTrack } from './subtitles'
import { cueURL, subsApi, type Lang, type Show } from './subsApi'
import { playerText } from './playerText.svelte'
import { HIDDEN, sfw } from './sfw.svelte'
import { chainFor, matchFor, neutral, type Compare } from './soundMath'
import { elVolume, SoundOut } from './soundOut'
import { withLoop, type Loop } from './soundSettings'
import { loudness, silences, soundStore } from './soundStore.svelte'
import { SilenceSkip } from './silence'
import { endedEarly, readQuality, saveQuality, noPicture, shouldRetry, snaps, streamDuration, streamed, type Quality } from './stream'

const SLEEP_FADE_MS = 15_000 // the sleep timer turns the sound down over its last seconds
const LOOP_MIN = 0.5 // seconds between A and B

let hevcCache: boolean | null = null
function canHevc(): boolean {
  if (hevcCache === null) {
    try {
      const v = document.createElement('video')
      hevcCache = !!v.canPlayType('video/mp4; codecs="hvc1.1.6.L93.B0"')
    } catch {
      hevcCache = false
    }
  }
  return hevcCache
}

export type QueueSource = { folder: string; title: string; poster?: string; backdrop?: string; coverVideo?: string }

class Player {
  queue = $state<Entry[]>([])
  index = $state(-1)
  source = $state<QueueSource>({ folder: '', title: '' })
  info = $state<PlayInfo | null>(null)
  loading = $state(false)
  error = $state('')
  time = $state(0) // seconds, real media time
  duration = $state(0) // seconds
  paused = $state(true)
  volume = $state(readNum('me.volume', 1))
  muted = $state(false)
  rate = $state(1)
  quality = $state<Quality>(readQuality()) // preferred quality for videos
  viewOpen = $state(false)
  mini = $state(false) // only a small player shows, nothing of the rest
  // Play in background: video keeps playing (as sound) when the view is closed, the phone is
  // locked or another app is opened; the lock screen and notification get play/pause/skip.
  background = $state(readFlag('me.bgPlay'))
  // Subtitles (videos) or lyrics (songs) for the current file. cues is the chosen track's text.
  subs = $state<SubTrack[]>([])
  subId = $state<string | null>(null)
  cues = $state.raw<Cue[]>([])
  subError = $state('')
  // What the text is turned into, remembered; another encoding holds for this file only.
  subShow = $state<Show>((readPref('me.subShow') as Show | null) ?? 'original')
  subLang = $state<Lang>((readPref('me.trLang') as Lang | null) ?? 'zh-hant')
  subCharset = $state('')
  get subTrack(): SubTrack | null {
    return this.subs.find((t) => t.id === this.subId) ?? null
  }
  // A song's choice is remembered apart from a video's (lyrics show unless turned off).
  get isLyrics() {
    return this.current?.kind === 'audio'
  }
  // The chosen track is a lyrics file: the stage lists its lines instead of captioning.
  get lyricsMode(): boolean {
    const t = this.subTrack
    return this.isLyrics && !!t && (t.format === 'lrc' || !!t.untimed)
  }
  // The subtitle lines showing now.
  get subLines(): string[] {
    return this.subId && !this.subTrack?.untimed ? activeCues(this.cues, this.time - this.subDelay).map((c) => c.text) : []
  }
  // Progress saved during this page session, by path (overrides what listings say).
  progress = $state<Record<string, Progress | null>>({})

  private el: HTMLVideoElement | null = null
  private pieces: PieceStream | null = null // converted video that comes in pieces, see pieces.ts
  private playlist = false // the browser fetches the pieces itself (older iPhones)
  // piped: the stream comes in one go, so the element knows only the time since it began.
  private get piped() {
    return streamed(this.info) && !this.pieces && !this.playlist
  }
  private dropPieces() {
    this.pieces?.close()
    this.pieces = null
    if (this.playlist) leavePieces()
    this.playlist = false
  }
  private offset = 0 // seconds where the current piped stream (remux/transcode) starts
  private forced = false // this load already asked the server to convert (force=1)
  // The sound track picked for a file; another file gets the remembered language from the server.
  private audioPick: { path: string; n: number } | null = null
  private seekSeq = 0
  // A pause we asked for; any other pause (the browser hiding the page) is undone in background mode.
  private ownPause = false
  // When the page was hidden, when a pause we didn't make came, and whether this hide already resumed once.
  private hiddenAt = 0
  private foreignPauseAt = 0
  private resumedThisHide = false
  private pauseEl() {
    this.ownPause = true
    this.el?.pause()
  }

  // keyframeAt: where a remux asked to start at t really starts; t itself if the server can't tell.
  private async keyframeAt(id: number | undefined, t: number): Promise<number> {
    if (!(t > 0) || id === undefined) return t
    try {
      const k = (await api.keyframe(id, Math.round(t * 1000) / 1000)).t
      return Number.isFinite(k) && k >= 0 && k <= t ? k : t
    } catch {
      return t
    }
  }
  private lastSaved = 0
  private loadedPath = ''
  // Set by the stage: keep the picture on screen while the element gets the same video from another spot (false: let it go).
  holdPicture: ((on: boolean) => void) | null = null
  private loadSeq = 0
  // ready: the element is playing the current track at the right spot. Until then its events
  // belong to the previous track or to position 0 before the resume seek, so nothing is saved.
  private ready = false
  private onMeta: (() => void) | null = null
  private detach: (() => void) | null = null

  get current(): Entry | null {
    return this.queue[this.index] ?? null
  }
  get active(): boolean {
    return this.queue.length > 0
  }
  get isVideo(): boolean {
    return this.current?.kind === 'video'
  }

  // progressFor: the freshest known progress of an entry.
  progressFor(e: Entry): Progress | null {
    if (e.path in this.progress) return this.progress[e.path]
    return e.progress ?? null
  }

  attach(el: HTMLVideoElement) {
    this.detach?.()
    this.el = el
    this.applyVolume()
    el.playbackRate = this.rate
    const on = <K extends keyof HTMLMediaElementEventMap>(t: K, f: () => void) => {
      el.addEventListener(t, f)
      return () => el.removeEventListener(t, f)
    }
    const offs = [
      on('timeupdate', () => {
        if (!this.ready) return
        this.time = this.piped ? displayTime(this.offset, el.currentTime) : el.currentTime
        this.loopTick()
        this.silenceTick()
        if (!el.paused && shouldSave(Date.now(), this.lastSaved)) {
          this.save()
          this.syncPosition()
        }
      }),
      on('durationchange', () => {
        if (this.info?.durationMs) return // pieces are only offered when it is known
        const d = streamDuration(this.info, this.offset, el.duration)
        if (d > 0) this.duration = d
      }),
      on('play', () => {
        this.ownPause = false
        this.paused = false
        this.out.played()
        if (!this.sleepLeft && this.fade < 1) { // played again after the timer put it to sleep
          this.fade = 1
          this.applyVolume()
        }
        this.poke()
        setPlaybackState('playing')
        this.syncPosition()
      }),
      on('pause', () => {
        this.paused = true
        this.out.paused()
        this.poke()
        this.save()
        setPlaybackState('paused')
        this.syncPosition()
        if (!this.ownPause) {
          this.foreignPauseAt = performance.now()
          this.resumeHidden()
        }
      }),
      on('ended', () => {
        // A piped stream that stops early broke: keep the spot, don't count it as finished.
        if (endedEarly(this.info, this.offset, el.currentTime, this.duration)) {
          this.error = msg('The video stopped before the end. Press play or seek to continue from here.')
          this.loading = false
          return
        }
        if (this.loopAgain()) return
        this.time = this.duration
        this.save()
        if (this.sleepTrack) return this.setSleep(0)
        if (this.repeat === 'one') {
          this.seek(0, true)
          el.play().catch(() => {})
          return
        }
        const n = this.nextOne
        if (n >= 0) this.jump(n)
      }),
      on('error', () => {
        if (!el.getAttribute('src')) return
        // The browser couldn't play what it was given: have the server convert it, once.
        const inPieces = !!this.pieces || this.playlist
        // A busy server never looks like a wrong format there.
        if (shouldRetry(this.info, this.forced, inPieces ? 3 : el.error?.code)) {
          void this.load(this.index, this.time * 1000, { force: true, keepPaused: el.paused && !this.loading })
          return
        }
        if (inPieces) return void this.reload(true)
        this.error = streamed(this.info)
          ? msg('The video stopped. Another video may be converting on the server; try again in a moment, or seek to a new spot.')
          : msg('This file could not be played.')
        this.loading = false
      }),
      on('loadedmetadata', () => {
        const lost = el.getAttribute('src') ? noPicture(this.info, el.videoWidth) : null
        if (lost === 'convert' && !this.forced) void this.load(this.index, this.time * 1000, { force: true, keepPaused: el.paused && !this.loading })
        else if (lost) {
          this.loading = false
          this.error = msg('This device can\'t show this video\'s picture, and converting is turned off on the server.')
          this.clearMeta()
          this.pauseEl()
          el.removeAttribute('src')
        }
      }),
      on('seeked', () => {
        this.syncPosition()
        if (el.paused && this.pieces) this.loading = false
        if (this.info && this.info.mode !== 'unsupported' && el.getAttribute('src')) this.ready = true
      }),
      on('playing', () => {
        this.poke() // after buffering, give the controls a moment before they fade
        if (el.getAttribute('src')) this.ready = true
        this.loading = false
        this.error = ''
        this.applySound()
      }),
      on('waiting', () => (this.loading = true)),
    ]
    // The browser pauses some media when the page is hidden, sometimes just before it says so.
    const vis = () => {
      if (!document.hidden) {
        this.hiddenAt = 0
        this.resumedThisHide = false
        if (this.fillWhenSeen) this.fillPhone()
        return
      }
      this.hiddenAt = performance.now()
      if (el.paused && !this.ownPause) this.resumeHidden()
    }
    document.addEventListener('visibilitychange', vis)
    offs.push(() => document.removeEventListener('visibilitychange', vis))
    // A press lets a browser start sound it held back.
    const press = () => {
      if (el.paused) return
      this.applySound()
      this.out.played()
    }
    document.addEventListener('pointerup', press)
    offs.push(() => document.removeEventListener('pointerup', press))
    this.setActions()
    this.detach = () => offs.forEach((f) => f())
  }

  setBackground(on: boolean) {
    this.background = on
    try { localStorage.setItem('me.bgPlay', on ? '1' : '0') } catch { /* storage unavailable */ }
  }
  // resumeHidden: in background mode, undo the pause the browser makes as the page is hidden.
  // Only a pause within a second of hiding counts, once per hide: later ones (headphones pulled,
  // a phone call, another app's audio) are left alone.
  private resumeHidden() {
    const el = this.el
    if (!this.background || !el || !document.hidden || el.ended || !el.getAttribute('src') || this.error) return
    if (this.resumedThisHide || !this.hiddenAt || Math.abs(this.foreignPauseAt - this.hiddenAt) > 1000) return
    this.resumedThisHide = true
    el.play().catch(() => {})
  }

  // Lock screen, notification and headset buttons (Media Session API).
  private setActions() {
    if (!('mediaSession' in navigator)) return
    const ms = navigator.mediaSession
    const set = (a: MediaSessionAction, f: MediaSessionActionHandler) => { try { ms.setActionHandler(a, f) } catch { /* unsupported */ } }
    set('play', () => { if (this.el?.paused) this.toggle() })
    set('pause', () => { if (this.el && !this.el.paused) this.toggle() })
    // Browsers send a length of their own (10 s) along; the user's choice counts.
    set('seekbackward', () => this.skipBack())
    set('seekforward', () => this.skipForward())
    set('seekto', (d) => { if (d.seekTime !== undefined) this.seek(d.seekTime) })
    set('previoustrack', () => this.prev())
    set('nexttrack', () => this.next())
    set('stop', () => this.stop())
  }
  private clearActions() {
    if (!('mediaSession' in navigator)) return
    for (const a of ['play', 'pause', 'seekbackward', 'seekforward', 'seekto', 'previoustrack', 'nexttrack', 'stop'] as MediaSessionAction[]) {
      try { navigator.mediaSession.setActionHandler(a, null) } catch { /* unsupported */ }
    }
  }
  private setMetadata(e: Entry) {
    if (!('mediaSession' in navigator) || typeof MediaMetadata === 'undefined') return
    const secret = this.secret(e)
    const art = secret ? '' : this.source.poster || (e.thumb ? e.thumb + '&v=512' : '')
    try {
      navigator.mediaSession.metadata = new MediaMetadata({
        title: secret ? 'Media Explorer' : e.label ?? e.name, artist: secret ? '' : this.source.title,
        artwork: art ? [{ src: new URL(art, location.href).href, sizes: '512x512' }] : [],
      })
    } catch { /* unsupported */ }
  }
  private syncPosition() {
    this.tellNative()
    if (!('mediaSession' in navigator) || !(this.duration > 0)) return
    try {
      navigator.mediaSession.setPositionState({
        duration: this.duration, playbackRate: this.rate, position: Math.max(0, Math.min(this.time, this.duration)),
      })
    } catch { /* unsupported */ }
  }
  release(el: HTMLVideoElement) {
    if (this.el !== el) return
    this.detach?.()
    this.detach = null
    this.dropPieces()
    this.out.leave(el)
    this.el = null
    this.clearActions()
  }

  // play: start a queue at index; startMs undefined = resume where the user stopped.
  async play(queue: Entry[], index: number, source: QueueSource, opts: { startMs?: number; openView?: boolean } = {}) {
    if (!queue[index]) return
    this.save()
    this.queue = queue
    this.order = this.shuffle ? shuffled(queue.length, index) : null
    this.source = source
    if (opts.openView !== false) this.viewOpen = true
    this.vertical = false
    await this.load(index, opts.startMs)
  }

  // playAt: a moment found by its words, with the track they are in showing.
  private wantSub: { path: string; id: string } | null = null
  async playAt(e: Entry, startMs: number, track: string, source: QueueSource) {
    // Not while the list is still on its way: it picks up the newest wish.
    const loaded = this.subsFor === e.id && this.current?.path === e.path && this.subs.length > 0
    this.wantSub = { path: e.path, id: track }
    const playing = this.play([e], 0, source, { startMs })
    const t = loaded ? this.subs.find((x) => x.id === track) : undefined // its tracks are here already
    if (loaded) this.wantSub = null
    if (t && t.id !== this.subId) void this.fetchCues(t, this.subSeq)
    await playing
  }
  private wanted(path: string): string | null {
    return this.wantSub?.path === path ? this.wantSub.id : null
  }

  async jump(index: number, startMs?: number) {
    if (!this.queue[index]) return
    if (index !== this.index) this.save()
    await this.load(index, startMs)
  }

  private async load(index: number, startMs?: number, opts: { force?: boolean; keepPaused?: boolean; here?: boolean; pipe?: boolean } = {}) {
    const seq = ++this.loadSeq
    this.forced = !!opts.force
    const e = this.queue[index]
    if (this.loadedPath !== e.path) {
      this.byHand = null
      this.loopFrom = null
      this.quiet.seeked(null)
    }
    this.loopLeft()
    if (startMs) this.quiet.seeked(startMs / 1000) // a chosen spot, as by a seek
    if (this.audioPick && this.audioPick.path !== e.path) this.audioPick = null
    this.holdPicture?.(this.loadedPath === e.path)
    this.loadedPath = e.path
    // Stop the previous track first, so its events can't be saved as this one's position.
    this.ready = false
    this.clearMeta()
    this.dropPieces()
    if (this.el) {
      this.pauseEl()
      this.el.removeAttribute('src')
      this.el.load()
    }
    this.paused = true // load() above drops the element's own pause event
    this.index = index
    this.info = null
    this.error = this.mxError = ''
    this.loading = true
    this.time = 0
    this.duration = (e.durationMs ?? 0) / 1000
    this.setMetadata(e)
    if (this.useMx && e.kind === 'video' && !opts.force && !opts.here) {
      this.loading = false
      this.holdPicture?.(false)
      if (this.subsFor !== e.id) this.clearSubs() // the last file's; openMx asks for this one's
      this.tellNative()
      void this.openMx(startMs)
      return
    }
    if (this.canPhone && e.kind === 'video' && this.quality === 'original' && !opts.force && !opts.here && !document.hidden) { // Android lets no screen open from the background
      this.loading = false
      this.holdPicture?.(false)
      if (this.subsFor !== e.id) this.clearSubs()
      void this.openPhone(seq, startMs)
      return
    }
    if (this.subsFor !== e.id) this.loadSubs(e)
    let start = (startMs ?? resumeAt(this.progressFor(e))) / 1000
    const loud = this.askLoudness(e)
    let info: PlayInfo
    try {
      // What a phone can't show is often also too big for it: 1080p is enough there.
      const ask = () => api.play(e.id, canHevc(), { q: opts.force && native && this.quality === 'original' ? '1080' : this.quality, force: opts.force, audio: this.audioPick?.n })
      info = await whenFree(ask, () => seq === this.loadSeq)
    } catch (err) {
      if (seq !== this.loadSeq) return
      this.loading = false
      this.error = (err as Error).message || msg('Could not start playback.')
      this.tellNative()
      return
    }
    if (seq !== this.loadSeq) return
    this.info = info
    this.time = start // the controls work from here on
    if (info.durationMs) this.duration = info.durationMs / 1000
    this.syncPosition()
    if (info.mode === 'unsupported') {
      this.loading = false
      this.error = info.reason || msg('This file can\'t be played in the browser.')
      this.tellNative()
      this.pauseEl()
      this.el?.removeAttribute('src')
      return
    }
    await tick() // the stage mounts the element once the queue is set
    const el = this.el
    if (!el || seq !== this.loadSeq) return
    // The sound is right from the first second, but nothing is held up for it for long.
    await Promise.race([loud, new Promise((r) => setTimeout(r, 300))])
    if (seq !== this.loadSeq) return
    this.applySound()
    if (this.wantsGraph) await this.join(el)
    if (seq !== this.loadSeq) return
    start = this.time // moved already, perhaps
    if (opts.keepPaused === undefined) this.fillPhone() // not when the same video is loaded again: the user may have left full screen
    this.lastSaved = Date.now()
    this.time = start
    const atStart = () => {
      this.syncPosition()
      if (start > 0) el.currentTime = start
      else this.ready = true
    }
    if (info.pieces && !opts.pipe && canPieces()) {
      this.offset = 0
      this.setMeta(el, seq, atStart)
      const live = (f: () => void) => () => { if (seq === this.loadSeq) f() }
      this.pieces = new PieceStream(el, info.pieces, start, this.duration, {
        fail: live(() => void this.reload(true)),
        changed: live(() => void this.reload(false)),
        trouble: (msg) => { if (seq === this.loadSeq) { this.error = msg; if (msg) this.loading = false } },
        complete: live(() => void this.primeNext(seq)),
      })
    } else if (info.pieces && !opts.pipe && canPlaylist(el)) {
      this.offset = 0
      this.playlist = true
      this.setMeta(el, seq, atStart)
      el.src = playlistUrl(info.pieces)
    } else if (streamed(info)) {
      const k = snaps(info) ? await this.keyframeAt(e.id, start) : start
      if (seq !== this.loadSeq) return
      this.offset = k
      this.time = k
      this.syncPosition()
      this.setMeta(el, seq, () => (this.ready = true))
      el.src = withStart(info.url, k)
    } else {
      this.offset = 0
      // The resume seek happens once metadata is in; 'seeked' then marks the element ready.
      this.setMeta(el, seq, atStart)
      el.src = info.url
    }
    el.playbackRate = this.rate
    if (opts.keepPaused || this.sleptAt === seq) this.loading = false
    else el.play().catch(() => (this.loading = false))
  }

  // reload: the same file again at the same spot; pipe: in one go, as pieces don't work here.
  private reload(pipe: boolean) {
    const el = this.el
    return this.load(this.index, this.time * 1000, { pipe, here: true, force: this.forced, keepPaused: !!el && el.paused && !this.loading })
  }

  // primeNext: all of this file has been fetched, so the server can begin with the next one.
  private primed = -1
  private async primeNext(seq: number) {
    const e = this.queue[this.nextOne]
    if (!e || this.primed === seq || this.repeat === 'one' || this.sleepTrack || (e.kind === 'video' && (this.canPhone || this.useMx))) return
    this.primed = seq
    try {
      const info = await api.play(e.id, canHevc(), { q: this.quality })
      if (seq !== this.loadSeq) return
      const from = resumeAt(this.progressFor(e))
      if (info.pieces && canPieces()) await prime(info.pieces, from / 1000)
      else if (info.mode === 'direct') await api.warm(e.id, from)
    } catch { /* it is only a head start */ }
  }

  // ---- subtitles ----
  private subsFor = -1
  private subSeq = 0
  private subAbort: AbortController | null = null
  private clearSubs() {
    this.subsFor = -1
    this.subSeq++
    this.subAbort?.abort()
    this.subs = []
    this.subId = null
    this.cues = []
    this.subError = ''
  }
  private async loadSubs(e: Entry) {
    this.subsFor = e.id
    const seq = ++this.subSeq
    this.subAbort?.abort()
    this.subs = []
    this.subId = null
    this.cues = []
    this.subError = ''
    let tracks: SubTrack[]
    try {
      tracks = await api.subtitles(e.id)
    } catch {
      if (seq === this.subSeq) this.subsFor = -1 // ask again next time this file loads
      return // no subtitles is not worth an error
    }
    if (seq !== this.subSeq) return
    this.subs = tracks
    const lyrics = e.kind === 'audio'
    const t = tracks.find((x) => x.id === this.wanted(e.path)) ?? pickTrack(tracks, readPref(lyrics ? 'me.lyrics' : 'me.subLang'), lyrics)
    this.wantSub = null // once: what is chosen afterwards counts
    if (t) this.fetchCues(t, seq)
  }
  // keep: the same track anew (a translation grew), so its lines stay until the new ones are here.
  private async fetchCues(t: SubTrack, seq: number, keep = false) {
    this.subAbort?.abort()
    const ac = new AbortController()
    this.subAbort = ac
    if (t.id !== this.subId) this.subCharset = ''
    this.subId = t.id
    if (!keep) this.cues = []
    this.subError = ''
    this.subDelay = t.offset ? t.offset / 1000 : (subDelays()[this.current?.path ?? ''] ?? 0)
    try {
      const text = await api.subtitleText(cueURL(t.url, this.subShow, this.subLang, this.subCharset), ac.signal)
      if (seq !== this.subSeq || this.subId !== t.id) return
      this.cues = parseVTT(text)
    } catch (err) {
      if (seq !== this.subSeq || this.subId !== t.id || ac.signal.aborted) return
      this.subError = (err as Error).message
    }
  }
  // setSub: the user picked a track (null: off). Remembered as a language for the next file.
  setSub(id: string | null) {
    const t = this.subs.find((x) => x.id === id) ?? null
    writePref(this.isLyrics ? 'me.lyrics' : 'me.subLang', this.isLyrics ? (t ? 'on' : 'off') : prefFor(t))
    if (!t) {
      this.subAbort?.abort()
      this.subId = null
      this.cues = []
      this.subError = ''
      return
    }
    if (t.id !== this.subId) this.fetchCues(t, this.subSeq)
  }

  refreshCues() {
    const t = this.subTrack
    if (t) void this.fetchCues(t, this.subSeq, true)
  }
  setSubShow(show: Show, lang: Lang = this.subLang) {
    this.subShow = show
    this.subLang = lang
    writePref('me.subShow', show)
    writePref('me.trLang', lang)
    this.refreshCues()
  }
  setSubCharset(c: string) {
    this.subCharset = c
    this.refreshCues()
  }
  // reloadSubs: the list again after a file was added, linked or removed. pick: the one to
  // show; added: show the one that was not there before. What the user chose for later files
  // is not touched.
  async reloadSubs(pick?: string, added = false) {
    const e = this.current
    if (!e) return
    const seq = this.subSeq
    const had = new Set(this.subs.map((t) => t.id))
    const tracks = await api.subtitles(e.id)
    if (seq !== this.subSeq) return
    this.subsFor = e.id
    this.subs = tracks
    const was = this.subId
    let want = tracks.find((t) => t.id === pick) ?? (added ? tracks.find((t) => !had.has(t.id)) : undefined) ?? tracks.find((t) => t.id === was)
    // The one showing is gone: another, as when the file starts.
    if (!want && was) want = pickTrack(tracks, readPref(this.isLyrics ? 'me.lyrics' : 'me.subLang'), this.isLyrics) ?? undefined
    if (want) void this.fetchCues(want, seq, want.id === was)
    else {
      this.subAbort?.abort()
      this.subId = null
      this.cues = []
      this.subError = ''
    }
  }

  // setQuality: remember the choice and, for a playing video, reload it at the same spot.
  setQuality(q: Quality) {
    if (q === this.quality) return
    this.quality = q
    saveQuality(q)
    if (this.isVideo && this.info && this.info.mode !== 'unsupported') {
      const el = this.el
      void this.load(this.index, this.time * 1000, { keepPaused: !!el && el.paused })
    }
  }

  // setAudio: play this sound track from the same spot, and its language from now on.
  setAudio(n: number) {
    const e = this.current
    const track = this.info?.audioTracks?.[n]
    if (!e || !track || n === (this.info?.audio ?? 0)) return
    this.audioPick = { path: e.path, n }
    if (track.lang) api.saveSettings({ audioLang: track.lang }).catch(() => {})
    const el = this.el
    void this.load(this.index, this.time * 1000, { here: true, force: this.forced, keepPaused: !!el && el.paused && !this.loading })
  }

  // setMeta runs f once on the next loadedmetadata of this load only.
  private setMeta(el: HTMLVideoElement, seq: number, f: () => void) {
    this.clearMeta()
    const h = () => {
      this.clearMeta()
      if (seq === this.loadSeq && this.el === el) f()
    }
    el.addEventListener('loadedmetadata', h)
    this.onMeta = () => el.removeEventListener('loadedmetadata', h)
  }
  private clearMeta() {
    this.onMeta?.()
    this.onMeta = null
  }

  toggle() {
    const el = this.el
    if (!el || !this.info || this.info.mode === 'unsupported') return
    // A piped stream that ended early would restart from its own start: reload at the kept spot.
    if (el.ended && (this.piped || (this.pieces && endedEarly(this.info, 0, el.currentTime, this.duration)))) {
      this.error = ''
      this.seek(this.time, true)
      return
    }
    if (el.paused) el.play().catch(() => {})
    else this.pauseEl()
  }

  // seek: jump to t seconds; play: start playing afterwards even if paused now.
  seek(t: number, play = false) {
    if (!this.move(t, play)) return
    this.quiet.seeked(this.time)
    this.loopLeft()
    this.save()
    this.syncPosition()
  }
  // move: a seek without saving the place, for going round in a loop.
  private move(t: number, play: boolean): boolean {
    const el = this.el
    if (!el || !this.info || this.info.mode === 'unsupported') return false
    t = clampSeek(t, this.duration)
    this.time = t
    if (this.piped) {
      const info = this.info
      const id = this.current?.id
      const seq = ++this.seekSeq
      this.loading = true
      void (snaps(info) ? this.keyframeAt(id, t) : Promise.resolve(t)).then((k) => {
        // A newer seek or another file wins.
        if (seq !== this.seekSeq || this.info !== info || this.el !== el) return
        // Decide now, not before the await: a pause pressed meanwhile (e.g. on the lock screen) wins.
        const resume = play || !el.paused
        this.offset = k
        this.time = k
        this.holdPicture?.(true)
        el.src = withStart(info.url, k)
        el.playbackRate = this.rate
        if (resume) el.play().catch(() => {})
      })
    } else {
      if (el.paused && this.pieces && !this.pieces.has(t)) this.loading = true
      el.currentTime = t
      if (play && el.paused) el.play().catch(() => {})
    }
    return true
  }
  seekBy(d: number) {
    this.seek(this.time + d)
  }
  // How far the skip buttons, keys, double taps and headset buttons jump (seconds).
  get skip() {
    return soundStore.s.skip
  }
  skipBack() {
    this.seekBy(-this.skip.back)
  }
  skipForward() {
    this.seekBy(this.skip.forward)
  }

  // ---- long silences ----
  private quiet = new SilenceSkip(silences)
  skippedSec = $state(0) // just passed over, shown for a moment
  private skippedTimer: ReturnType<typeof setTimeout> | undefined
  // Songs and voice works only: pictures and music would tear. Not while A-B goes round.
  private silenceTick() {
    const e = this.current, el = this.el, set = soundStore.s.silence
    if (!e || !el) return
    const may = set.on && e.kind === 'audio' && !this.loop?.on && !el.paused && !el.seeking && !this.loading
    const jump = this.quiet.tick(e.path, this.time, may ? set.s : 0, Date.now())
    if (!jump) return
    this.seek(jump.to)
    this.skippedSec = Math.round(jump.skipped)
    clearTimeout(this.skippedTimer)
    this.skippedTimer = setTimeout(() => (this.skippedSec = 0), 2500)
  }

  // ---- A-B loop ----
  // Kept per file with the sound settings, so it is there again the next time.
  loopFrom = $state<number | null>(null) // A is set, B not yet
  get loop(): Loop | null {
    return (this.current && soundStore.s.loops[this.current.path]) ?? null
  }
  private setLoop(l: Loop | null) {
    if (this.current) soundStore.set('loops', withLoop(soundStore.s.loops, this.current.path, l))
    this.loopLeft()
  }
  // setA: from here. A loop that ends later keeps its end.
  setA() {
    const l = this.loop
    if (l && this.time < l.b - LOOP_MIN) return this.setLoop({ ...l, a: this.time, on: true })
    this.setLoop(null)
    this.loopFrom = this.time
  }
  // canB: B has to come after A.
  get canB() {
    const a = this.loopFrom ?? this.loop?.a
    return a !== undefined && this.time > a + LOOP_MIN
  }
  setB() {
    const a = this.loopFrom ?? this.loop?.a
    if (a === undefined || !this.canB) return
    this.setLoop({ a, b: this.time, on: true })
    this.loopFrom = null
    this.move(a, false)
  }
  toggleLoop() {
    if (this.loop) this.setLoop({ ...this.loop, on: !this.loop.on })
  }
  clearLoop() {
    this.loopFrom = null
    this.setLoop(null)
  }
  // It only goes round when playing ran into B from inside; who jumps past B stays there.
  private inLoop = false
  private loopTimer: ReturnType<typeof setTimeout> | undefined
  private loopLeft() {
    this.inLoop = false
    clearTimeout(this.loopTimer)
  }
  private loopTick() {
    clearTimeout(this.loopTimer)
    const l = this.loop, el = this.el
    // "Stop after this file" needs the file to end.
    if (!l?.on || this.sleepTrack || !el || el.paused || this.loading) return
    if (this.time >= l.b) {
      if (this.inLoop) this.loopAgain()
      return
    }
    this.inLoop = this.time >= l.a - 0.3
    // The time is only told four times a second; the last stretch is measured here.
    const left = (l.b - this.time) / this.rate
    if (this.inLoop && left < 0.6) this.loopTimer = setTimeout(() => { if (this.inLoop && !el.paused) this.loopAgain() }, left * 1000)
  }
  private loopAgain(): boolean {
    const l = this.loop
    if (!l?.on || !this.inLoop || this.sleepTrack) return false
    this.loopLeft()
    const ended = !!this.el?.ended
    this.move(l.a, ended) // a pause pressed while it goes back wins
    if (ended) this.el?.play().catch(() => {})
    return true
  }

  next() {
    const n = this.nextOne
    if (n >= 0) this.jump(n, 0)
  }
  prev() {
    const p = prevIndex(this.index, this.queue.length, this.time, this.order)
    if (p.index < 0) return
    if (p.restart) this.seek(0)
    else this.jump(p.index, 0)
  }
  get hasNext() {
    return this.nextOne >= 0
  }
  private get nextOne() {
    return nextIndex(this.index, this.queue.length, this.order, this.repeat === 'all')
  }

  // ---- shuffle and repeat ----
  shuffle = $state(readFlag('me.shuffle'))
  repeat = $state<Repeat>(readRepeat())
  private order = $state.raw<number[] | null>(null) // the shuffled order of the queue, null: as listed
  setShuffle(on: boolean) {
    this.shuffle = on
    this.order = on && this.active ? shuffled(this.queue.length, this.index) : null
    writePref('me.shuffle', on ? '1' : '0')
  }
  setRepeat(r: Repeat) {
    this.repeat = r
    writePref('me.repeat', r)
  }

  // ---- sleep timer ----
  sleepLeft = $state(0) // ms until playback stops, 0: no timer
  sleepTrack = $state(false) // stop after the current file
  private sleepAt = 0
  private sleptAt = -1
  private sleepTimer: ReturnType<typeof setInterval> | undefined
  // setSleep: stop after so many minutes, or after this file; 0 turns it off.
  setSleep(what: number | 'track') {
    clearInterval(this.sleepTimer)
    this.fade = 1 // it may have begun
    this.applyVolume()
    this.sleepTrack = what === 'track'
    this.sleepLeft = typeof what === 'number' ? what * 60_000 : 0
    if (!this.sleepLeft) return
    this.sleepAt = Date.now() + this.sleepLeft
    this.sleepTimer = setInterval(() => {
      const left = Math.max(0, this.sleepAt - Date.now())
      if (left && left >= SLEEP_FADE_MS) {
        if (Math.ceil(left / 1000) !== Math.ceil(this.sleepLeft / 1000)) this.sleepLeft = left
        return
      }
      this.sleepLeft = left
      this.fade = left / SLEEP_FADE_MS
      this.applyVolume()
      if (left) return
      clearInterval(this.sleepTimer)
      this.pauseEl() // it stays turned down until it is played again: a pause may come a moment late
      this.sleptAt = this.loadSeq // a file still loading stays quiet too
    }, 100)
  }

  // ---- subtitle timing ----
  subDelay = $state(0) // seconds the subtitles or lyrics come later (negative: sooner); kept per file
  private offsetTimers = new Map<string, ReturnType<typeof setTimeout>>()
  setSubDelay(s: number) {
    this.subDelay = Math.max(-600, Math.min(600, Math.round(s * 10) / 10))
    const e = this.current
    if (!e) return
    const all = subDelays()
    // The server keeps it per track; what this browser kept before goes once it is moved.
    delete all[e.path]
    writePref('me.subDelays', JSON.stringify(all))
    const id = this.subId
    if (!id) return
    const ms = Math.round(this.subDelay * 1000)
    this.subs = this.subs.map((t) => (t.id === id ? { ...t, offset: ms } : t))
    const key = e.path + '|' + id
    clearTimeout(this.offsetTimers.get(key))
    this.offsetTimers.set(key, setTimeout(() => void subsApi.offset(e.path, id, ms).catch(() => {}), 600))
  }

  // ---- sound ----
  // The settings live in soundStore; here they meet the element. See soundMath.ts for what they do.
  boost = $state(1) // 1..3; not remembered, so nothing starts too loud
  compare = $state<Compare>(null) // the hearing correction held on or off, both equally loud
  workLoudness = $state<{ lufs: number | null; measured: number; total: number } | null>(null) // of what plays, while works are matched
  private workPath = ''
  private askedFor = '' // the file whose work was last asked for
  private fade = 1 // of the sleep timer
  private out = new SoundOut()

  get matchDb() {
    return matchFor(soundStore.s, this.workLoudness?.lufs ?? null)
  }
  get maxVolume() {
    return soundStore.s.volumeCap
  }
  setBoost(v: number) {
    this.boost = this.maxVolume < 1 ? 1 : Math.max(1, Math.min(3, v))
    this.applySound()
  }
  setCompare(c: Compare) {
    this.compare = c
    this.applySound()
  }
  private chain() {
    return chainFor(soundStore.s, { rate: this.out.rate, lufs: this.workLoudness?.lufs, compare: this.compare })
  }
  private get wantsGraph() {
    return this.boost > 1 || !neutral(this.chain()) || (!elVolume() && this.volume * this.fade < 1)
  }
  // applySound: untouched sound stays out of Web Audio until the first setting that needs it.
  private applySound() {
    const el = this.el
    if (this.maxVolume < 1) this.boost = 1
    this.applyVolume()
    if (el && el.getAttribute('src') && !el.paused && !this.out.has(el) && this.wantsGraph) void this.join(el)
  }
  // The numbers depend a little on the sample rate, which is known once the element has joined.
  private async join(el: HTMLVideoElement) {
    if (await this.out.join(el)) this.applyVolume()
  }
  private applyVolume() {
    const v = Math.min(this.volume, this.maxVolume) * this.fade
    if (this.el) {
      if (elVolume()) this.el.volume = v
      this.el.muted = this.muted
    }
    this.out.set(this.chain(), this.boost, elVolume() ? 1 : v)
  }
  // askLoudness: how loud the work of e is. Held for the whole work, so its tracks keep the
  // differences they were made with; unknown yet, it is left as it is.
  private async askLoudness(e: Entry) {
    if (!soundStore.s.match.on) {
      this.workLoudness = null
      this.workPath = this.askedFor = ''
      return
    }
    this.askedFor = e.path
    if (this.workPath && this.workLoudness?.lufs != null && (e.path === this.workPath || e.path.startsWith(this.workPath + '/'))) return
    this.workLoudness = null
    this.workPath = ''
    try {
      const w = await loudness(e.path)
      if (this.current?.path !== e.path) return
      this.workPath = w.path
      this.workLoudness = w
      this.applySound()
    } catch { /* it plays as it is */ }
  }
  // soundChanged: a setting was changed here or on another device.
  private soundChanged() {
    if (this.volume > this.maxVolume) {
      this.volume = this.maxVolume // muted stays muted
      writePref('me.volume', String(this.volume))
    }
    const e = this.current
    if (e && this.askedFor !== (soundStore.s.match.on ? e.path : '')) void this.askLoudness(e)
    this.applySound()
  }
  // startSound: call once the user is signed in.
  startSound(): () => void {
    const off = soundStore.onChange(() => this.soundChanged())
    const stop = soundStore.start()
    return () => { off(); stop() }
  }

  // ---- privacy ----
  // Covers are blurred (a class on the page) and the notification doesn't say what plays.
  privacy = $state(readFlag('me.privacy'))
  setPrivacy(on: boolean) {
    this.privacy = on
    writePref('me.privacy', on ? '1' : '0')
    this.retell()
  }
  // secret: the notification does not say what plays, for "Blur covers" or SFW mode.
  private secret(e: Entry | null) { return this.privacy || sfw.hides(e?.path) }
  // retell says anew what plays, after something changed about how.
  retell() {
    if (this.current) this.setMetadata(this.current)
    this.tellNative()
  }

  setVolume(v: number) {
    this.volume = Math.max(0, Math.min(this.maxVolume, v))
    this.muted = this.volume === 0
    this.applySound()
    try { localStorage.setItem('me.volume', String(this.volume)) } catch { /* storage unavailable */ }
  }
  toggleMute() {
    this.muted = !this.muted
    if (this.el) this.el.muted = this.muted
  }
  setRate(r: number) {
    this.rate = r
    if (this.el) this.el.playbackRate = r
    this.syncPosition()
  }

  // Fullscreen covers the whole app; the layout hides everything but the stage and the bar.
  // Phones without the Fullscreen API (iPhone Safari) get the same layout without it ("pseudo"
  // fullscreen), so our own controls stay; the native iOS player would replace them.
  fullscreen = $state(false)
  private pseudoFs = false
  // Bumped on exit, so a request that settles after the view was closed does nothing.
  private fsSeq = 0
  toggleFullscreen() {
    if (this.fullscreen) return this.exitFullscreen()
    this.openView()
    const seq = ++this.fsSeq
    const live = () => seq === this.fsSeq && this.viewOpen
    const root = document.documentElement as HTMLElement & { webkitRequestFullscreen?: () => void }
    if (root.requestFullscreen) {
      root.requestFullscreen({ navigationUI: 'hide' }).then(
        () => (live() ? this.lockLandscape() : this.exitFullscreen()),
        () => { if (live()) this.enterPseudo() })
    } else if (root.webkitRequestFullscreen) {
      // Old WebKit returns nothing and may refuse silently; fall back if nothing happened.
      root.webkitRequestFullscreen()
      setTimeout(() => { if (live() && !this.fullscreen) this.enterPseudo() }, 400)
    } else {
      this.enterPseudo()
    }
  }
  exitFullscreen() {
    native?.fullscreen(false, false)
    this.fsSeq++
    this.hoverHold = false
    this.poke()
    const d = document as Document & { webkitFullscreenElement?: Element; webkitExitFullscreen?: () => void }
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {})
    else if (d.webkitFullscreenElement) d.webkitExitFullscreen?.()
    this.pseudoFs = this.turned = false
    this.fullscreen = false
    try { (screen.orientation as ScreenOrientation & { unlock?: () => void })?.unlock?.() } catch { /* unsupported */ }
  }
  private enterPseudo() {
    this.pseudoFs = true
    this.fullscreen = true
    this.hoverHold = false
    this.poke()
    this.lockLandscape()
  }
  // In the Android app a video fills the screen sideways from the start, whatever its shape, and
  // only rotate() turns it upright.
  vertical = $state(false)
  private turned = false // a video filled the screen and turned it
  private fillWhenSeen = false
  rotate() {
    this.vertical = !this.vertical
    native?.fullscreen(true, !this.vertical)
  }
  private fillPhone() {
    this.fillWhenSeen = false
    if (!native || !this.viewOpen) return
    if (this.isVideo) {
      if (document.hidden) { this.fillWhenSeen = true; return }
      // Asked for already: asking twice would cancel the first.
      if (this.fullscreen || this.turned) return this.lockLandscape()
      this.toggleFullscreen()
      this.turned = true
    } else if (this.turned) this.exitFullscreen() // a song after it
  }
  // Android Chrome allows locking to landscape while fullscreen; turn a wide video sideways.
  private lockLandscape() {
    if (native) {
      if (!this.isVideo) return
      this.turned = true
      native.fullscreen(true, !this.vertical)
      return
    }
    const v = this.el
    if (!v || !matchMedia('(pointer: coarse)').matches || v.videoWidth <= v.videoHeight) return
    const o = screen.orientation as ScreenOrientation & { lock?: (o: string) => Promise<void> }
    o?.lock?.('landscape').catch(() => {})
  }
  syncFullscreen() {
    const d = document as Document & { webkitFullscreenElement?: Element }
    const real = !!(document.fullscreenElement || d.webkitFullscreenElement)
    if (real) this.pseudoFs = false
    const fs = real || this.pseudoFs
    if (fs !== this.fullscreen) this.hoverHold = false
    if (!fs && this.fullscreen) { // left with Back: undo the turn and the dimming
      native?.fullscreen(false, false)
      this.turned = false
    }
    this.fullscreen = fs
    this.poke()
  }

  // Fullscreen video works like Jellyfin/Emby: the controls float over the picture and fade out
  // after a few still seconds while playing; a move, tap or key brings them back.
  // They never hide while paused, buffering, showing an error, while a finger or button is held on
  // them, or while a menu is open. A resting mouse and the focus left on a pressed button don't hold them.
  controlsShown = $state(true)
  hoverHold = $state(false)
  menuOpen = $state(false) // a bar menu is open
  locked = $state(false) // touches do nothing but offer to unlock
  lockAsked = $state(0) // counts presses of Back while locked
  get controlsHidden() {
    if (this.fullscreen && this.locked) return true
    return this.fullscreen && !this.controlsShown && !this.paused && !this.loading && !this.error && !this.hoverHold && !this.menuOpen
  }
  private hideTimer: ReturnType<typeof setTimeout> | undefined
  poke() {
    this.controlsShown = true
    clearTimeout(this.hideTimer)
    if (this.fullscreen) this.hideTimer = setTimeout(() => (this.controlsShown = false), 3000)
  }
  hideControls() {
    clearTimeout(this.hideTimer)
    this.controlsShown = false
  }

  openView() {
    if (this.active) this.viewOpen = true
  }
  // closeView: back to browsing. Audio keeps playing; video pauses unless it plays in background.
  closeView() {
    this.exitFullscreen()
    this.viewOpen = false
    if (this.isVideo && !this.background) this.pauseEl()
    this.save()
  }
  stop() {
    this.exitFullscreen()
    this.setSleep(0)
    this.save()
    this.dropPieces()
    leavePrimed()
    this.primed = -1
    this.loadSeq++
    this.pauseEl()
    this.viewOpen = this.mini = false
    this.queue = []
    this.index = -1
    this.loadedPath = ''
    this.clearSubs()
    this.info = null
    this.error = this.mxError = ''
    this.loading = false
    this.time = 0
    this.duration = 0
    this.paused = true
    this.mxNote = ''
    this.tellNative()
    if ('mediaSession' in navigator) {
      navigator.mediaSession.metadata = null
      setPlaybackState('none')
      try { navigator.mediaSession.setPositionState() } catch { /* unsupported */ }
    }
  }

  // ---- MX Player (only in the Android app) ----
  canMx = !!native && safeHasMx()
  // useMx: videos open in MX Player Pro at once instead of here.
  useMx = $state(!!native && readFlag('me.useMx'))
  mxNote = $state('') // shown on the stage while MX Player has the file
  mxError = $state('') // why MX Player gave it back unplayed
  setUseMx(on: boolean) {
    this.useMx = on
    try { localStorage.setItem('me.useMx', on ? '1' : '0') } catch { /* storage unavailable */ }
  }
  // ---- the app's own video player (only in the Android app) ----
  canPhone = typeof native?.openVideo === 'function'
  private async openPhone(seq: number, startMs?: number) {
    const e = this.current
    if (!native?.openVideo || !e) return
    const place = (x: Entry) => resumeAt(this.progressFor(x))
    const pref = readPref('me.subLang')
    this.mxNote = msg('Playing in the phone’s player.')
    // Subtitles must not hold the video up: without an answer soon it starts with those inside it.
    await sfw.know(this.queue)
    const sound = api.settings().then((s) => s.audioLang, () => undefined)
    const tracks = await Promise.race([api.subtitles(e.id).catch(() => []), new Promise<SubTrack[]>((r) => setTimeout(() => r([]), 2500))])
    const audioLang = await Promise.race([sound, new Promise<undefined>((r) => setTimeout(r, 300))])
    if (seq !== this.loadSeq) return
    const { whole, ...q } = phoneQueue(this.queue, this.index, this.order, place)
    q.items[q.index].subs = phoneSubs(tracks, this.wanted(e.path), pref)
    const wantedLang = phoneLang(tracks, this.wanted(e.path), pref)
    this.wantSub = null
    const hidden = q.items.filter((i) => sfw.hides(i.path))
    for (const i of hidden) i.title = tx(HIDDEN)
    const req: PhoneRequest = {
      ...q, audioLang, positionMs: Math.round(startMs ?? place(e)), subLang: wantedLang, from: hidden.length ? '' : this.source.title, rate: this.rate, repeat: this.repeat === 'all' && !whole ? 'off' : this.repeat,
      background: this.background, privacy: this.privacy || hidden.length > 0, boost: Math.round(this.boost * 100), sleepMs: Math.round(this.sleepLeft), sleepTrack: this.sleepTrack, mx: this.canMx, lang: playerText.lang,
    }
    // The app keeps this for all its own screens.
    writePref('me.appLang', req.lang!)
    if (!native.openVideo(JSON.stringify(req))) {
      this.mxNote = ''
      void this.load(this.index, startMs, { here: true })
      return
    }
    this.setSleep(0) // that player keeps the time now
    void this.sendNextSubs(e.path)
  }
  // sendNextSubs: the subtitle files of the video after this one, before it is needed.
  private async sendNextSubs(path: string) {
    const list = phoneQueue(this.queue, this.index, this.order, () => 0).items
    const i = list.findIndex((x) => x.path === path)
    const next = i < 0 ? undefined : this.queue.find((x) => x.path === list[i + 1]?.path)
    if (!next) return
    const tracks = await api.subtitles(next.id).catch(() => [])
    const subs = phoneSubs(tracks, null, readPref('me.subLang'))
    if (subs.length) native?.videoSubs?.(next.path, JSON.stringify(subs))
  }
  private phoneTold(r: { path: string; positionMs: number; durationMs: number; finished: boolean; closed?: boolean; fallback?: boolean; noPicture?: boolean; vertical?: boolean; lang?: string; mx?: boolean; sleepMs?: number; sleepTrack?: boolean; audioTrack?: number }) {
    if (r.durationMs > 0 && (r.finished || r.positionMs > 0))
      void this.keepPlace(r.path, { positionMs: r.finished ? r.durationMs : r.positionMs, durationMs: r.durationMs })
    // The app has the same button. Only a change made there counts: it also sends back what it was
    // told, which may be older than the choice here.
    if ((r.lang === 'en' || r.lang === 'zh') && r.lang !== readPref('me.appLang')) {
      writePref('me.appLang', r.lang)
      void playerText.set(r.lang)
    }
    if (r.closed) void soundStore.load() // its Sound panel may have changed them
    const i = this.queue.findIndex((x) => x.path === r.path)
    if (i < 0) return // the page was loaded anew meanwhile: the place is all that matters
    if (!r.closed) {
      if (i !== this.index && !r.finished) {
        this.index = i
        void this.sendNextSubs(r.path)
      }
      return
    }
    this.mxNote = ''
    this.index = i
    if (r.audioTrack !== undefined) this.audioPick = { path: r.path, n: r.audioTrack }
    if (r.fallback) {
      if (r.sleepTrack) this.setSleep('track')
      else if (r.sleepMs) this.setSleep(r.sleepMs / 60_000)
      this.vertical = !!r.vertical
      // When the picture was the trouble, this page would not show it either: have it converted.
      void this.load(i, r.positionMs || undefined, { here: true, force: r.noPicture })
    } else if (r.mx) void this.openMx(r.positionMs)
    else if (r.finished && this.nextOne >= 0) void this.jump(this.nextOne)
    else this.stop()
  }
  // keepPlace: a place another player reported for a file.
  private async keepPlace(path: string, p: Progress) {
    this.progress = { ...this.progress, [path]: p }
    if (countsAsWatched(p.positionMs, p.durationMs)) {
      this.patchAll((x) => (x.path === path ? { ...x, watched: true } : x))
      this.onWatched?.(path)
    }
    await sendProgress(path, p)
  }

  // openMx: hand the current file to MX Player at the spot we are at.
  async openMx(startMs?: number) {
    const e = this.current
    if (!native || !e) return
    this.mxError = ''
    const pos = startMs ?? (this.ready ? this.time * 1000 : resumeAt(this.progressFor(e)))
    this.pauseEl()
    this.save()
    try {
      const tracks = this.subsFor === e.id ? this.subs : await api.subtitles(e.id).catch(() => [])
      // Files next to the video go along in their own format; MX reads the ones inside it itself.
      const files = tracks.filter((t) => /^f\d+$/.test(t.id))
      const [video, ...subs] = await Promise.all([api.ticket(e.id), ...files.map((t) => api.ticket(Number(t.id.slice(1))))])
      if (this.current?.path !== e.path) return
      const wanted = this.subId ?? pickTrack(tracks, readPref('me.subLang'), false)?.id
      this.mxNote = msg('Playing in MX Player. Your place is saved here when you leave it.')
      native.openMx(JSON.stringify({
        path: e.path, url: video.url, title: sfw.name(e.path, e.label ?? e.name), positionMs: Math.round(pos), durationMs: Math.round(this.duration * 1000), kind: e.kind,
        subs: files.map((t, i) => ({ url: subs[i].url, name: t.label, on: t.id === wanted })),
      }))
    } catch (err) {
      this.mxNote = ''
      this.mxError = (err as Error).message || msg('Could not open MX Player.')
    }
  }
  // playHere: after MX Player failed, play the file in the app's own player.
  playHere() {
    this.mxError = ''
    if (this.info && this.info.mode !== 'unsupported') { if (this.paused) this.toggle() } else void this.load(this.index, undefined, { here: true })
  }
  // mxReturned: MX Player was closed. Its place is this file's place now.
  private async mxReturned(r: { path: string; positionMs: number; durationMs: number; finished: boolean; error?: string }) {
    this.mxNote = this.mxError = ''
    if (r.error) {
      if (this.current?.path === r.path) this.mxError = r.error
      return
    }
    const known = this.current?.path === r.path ? this.duration * 1000 : 0
    const dur = r.durationMs || known
    if (!(dur > 0)) return
    const p = { positionMs: r.finished ? dur : r.positionMs, durationMs: dur }
    if (this.current?.path === r.path) {
      this.time = p.positionMs / 1000
      if (this.info && this.info.mode !== 'unsupported' && !r.finished) this.seek(this.time)
      else if (this.useMx) { // it was never open here
        if (this.fullscreen) this.exitFullscreen() // left over from the video before
        this.viewOpen = false
      }
      else if (!this.info) this.stop() // it came from the phone's player
    }
    await this.keepPlace(r.path, p)
  }
  // Notification buttons and MX results. Called once the user is signed in.
  startNative(): () => void {
    void flushProgress()
    const stopSound = this.startSound()
    const stopNative = onNative((e) => {
      if (e.type === 'mx') void this.mxReturned(e)
      else if (e.type === 'video') this.phoneTold(e)
      else if (e.action === 'play' ? this.paused : e.action === 'pause' && !this.paused) this.toggle()
      else if (e.action === 'next') this.next()
      else if (e.action === 'prev') this.prev()
      else if (e.action === 'stop') this.stop()
      else if (e.action === 'seek' && e.positionMs !== undefined) this.seek(e.positionMs / 1000)
    })
    return () => { stopSound(); stopNative() }
  }
  // tellNative: the app shows this in the notification and on the lock screen.
  private tellNative() {
    if (!native) return
    const e = this.current
    const secret = this.secret(e)
    const art = secret ? '' : this.source.poster || e?.thumb || ''
    // null ends the app's playback service, so it is only sent when nothing is open any more.
    native.nowPlaying(JSON.stringify(e ? {
      title: secret ? 'Media Explorer' : e.label ?? e.name, artist: secret ? '' : this.source.title, art: art && !/[?&]v=/.test(art) ? art + '&v=512' : art, playing: !this.paused,
      positionMs: Math.round(this.time * 1000), durationMs: Math.round(this.duration * 1000), rate: this.rate, video: this.isVideo,
    } : null))
  }

  // onWatched: a file was just played to its end (the server marks it from the saved position).
  onWatched: ((path: string) => void) | null = null
  // What the user decided by hand about the file now loaded; it wins over what playing would do.
  // 'on': no position is kept for it any more. 'off': its last stretch doesn't mark it again.
  private byHand: 'on' | 'off' | null = null
  // patchAll: keep the queue's copies in step with a change made elsewhere.
  patchAll(change: (e: Entry) => Entry) {
    this.queue = this.queue.map(change)
  }
  // pathsMoved: files were renamed or moved (null: deleted). What plays goes on, and everything kept
  // under the old paths follows.
  pathsMoved(now: (path: string) => string | null) {
    const at = (p: string) => now(p) ?? p
    if (this.queue.some((e) => at(e.path) !== e.path)) {
      this.queue = this.queue.map((e) => (at(e.path) === e.path ? e : { ...e, path: at(e.path), name: at(e.path).slice(at(e.path).lastIndexOf('/') + 1) }))
    }
    if (this.loadedPath) this.loadedPath = at(this.loadedPath)
    const keys = <T>(o: Record<string, T>) => Object.fromEntries(Object.entries(o).map(([p, v]) => [at(p), v]))
    this.progress = keys(this.progress)
    soundStore.moved(at)
    writePref('me.subDelays', JSON.stringify(keys(subDelays())))
    const late = pending()
    if (Object.keys(late).length) setPending(keys(late))
  }
  // markedByHand: the user marked these files or folders as watched or not. Returns an undo, for when
  // the server did not take it.
  markedByHand(paths: string[], on: boolean): () => void {
    const before = { progress: this.progress, byHand: this.byHand, path: this.loadedPath }
    const undo = () => {
      this.progress = { ...before.progress, ...Object.fromEntries(Object.entries(this.progress).filter(([, v]) => v !== null)) }
      if (this.loadedPath === before.path) this.byHand = before.byHand
    }
    const hit = (p: string) => paths.some((x) => p === x || p.startsWith(x + '/'))
    const cur = this.current
    if (cur && hit(cur.path)) this.byHand = on ? 'on' : 'off'
    if (!on) return undo
    // Marking as watched drops the saved positions.
    const next: Record<string, Progress | null> = {}
    for (const [k, v] of Object.entries(this.progress)) next[k] = hit(k) ? null : v
    for (const p of paths) next[p] = null
    this.progress = next
    return undo
  }

  // save: store the position of the current track (the server clears it when finished).
  save() {
    const e = this.current
    if (!e || !this.ready || !this.info || this.info.mode === 'unsupported' || !(this.duration > 0)) return
    this.lastSaved = Date.now()
    const p = { positionMs: this.time * 1000, durationMs: this.duration * 1000 }
    if (this.byHand === 'on' || (this.byHand === 'off' && countsAsWatched(p.positionMs, p.durationMs))) {
      api.active().catch(() => {}) // nothing to save, but still playing
      return
    }
    this.progress = { ...this.progress, [e.path]: p }
    if (!e.watched && countsAsWatched(p.positionMs, p.durationMs)) {
      this.patchAll((x) => (x.path === e.path ? { ...x, watched: true } : x))
      this.onWatched?.(e.path)
    }
    dropPending(e.path) // this is newer
    api.saveProgress(e.path, p.positionMs, p.durationMs).catch(() => {})
  }
}

function readNum(key: string, def: number): number {
  try {
    const v = Number(localStorage.getItem(key))
    if (localStorage.getItem(key) !== null && v >= 0 && v <= 1) return v
  } catch { /* storage unavailable */ }
  return def
}

function readRepeat(): Repeat {
  const v = readPref('me.repeat')
  return v === 'all' || v === 'one' ? v : 'off'
}
function subDelays(): Record<string, number> {
  try { return JSON.parse(readPref('me.subDelays') ?? '{}') as Record<string, number> } catch { return {} }
}
function readFlag(key: string): boolean {
  try { return localStorage.getItem(key) === '1' } catch { return false }
}
function setPlaybackState(s: MediaSessionPlaybackState) {
  if ('mediaSession' in navigator) navigator.mediaSession.playbackState = s
}

function safeHasMx(): boolean {
  try { return !!native?.hasMx() } catch { return false }
}

// Places MX Player reported are kept until the server has them: the phone may just have come back
// from a spot without network.
const PENDING = 'me.pendingProgress'
type Pending = Progress & { at: number }
function pending(): Record<string, Pending> {
  try { return JSON.parse(localStorage.getItem(PENDING) ?? '{}') as Record<string, Pending> } catch { return {} }
}
function setPending(p: Record<string, Pending>) {
  try { localStorage.setItem(PENDING, JSON.stringify(p)) } catch { /* storage unavailable */ }
}
function dropPending(path: string) {
  const p = pending()
  if (!(path in p)) return
  delete p[path]
  setPending(p)
}
async function sendProgress(path: string, p: Progress) {
  setPending({ ...pending(), [path]: { ...p, at: Date.now() } })
  await flushProgress()
}
let retry: ReturnType<typeof setTimeout> | undefined
async function flushProgress() {
  clearTimeout(retry)
  for (const [path, p] of Object.entries(pending())) {
    try {
      // The server keeps what it has when that is newer (watched on elsewhere meanwhile).
      await api.saveProgress(path, p.positionMs, p.durationMs, p.at)
    } catch (e) {
      const status = (e as { status?: number }).status
      // 4xx: the file has gone (or the sign-in has; then it waits for the next start).
      if (status === undefined || status >= 500 || status === 401) {
        if (status !== 401) retry = setTimeout(() => void flushProgress(), 15_000)
        return
      }
    }
    const left = pending()
    if (left[path]?.positionMs === p.positionMs) {
      delete left[path]
      setPending(left)
    }
  }
}

export const player = new Player()

// whenFree asks again, a few times, while the server is busy (429) or could not read the file (503).
async function whenFree<T>(ask: () => Promise<T>, still: () => boolean): Promise<T> {
  for (let i = 0; ; i++) {
    try {
      return await ask()
    } catch (e) {
      const status = (e as { status?: number }).status
      if ((status !== 429 && status !== 503) || i > 3 || !still()) throw e
      await new Promise((r) => setTimeout(r, 400 * 2 ** i))
    }
  }
}

function readPref(key: string): string | null {
  try { return localStorage.getItem(key) } catch { return null }
}
function writePref(key: string, v: string) {
  try { localStorage.setItem(key, v) } catch { /* storage unavailable */ }
}
