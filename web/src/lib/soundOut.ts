// Sends the player's sound through the graph, once a setting asks for it. An element can't be taken
// back out again, so before that the sound is left alone, and an element is only taken in while the
// audio context is really running: behind one that isn't, it would play without a sound.
import { buildGraph, type Graph } from './audioGraph'
import type { Chain } from './soundMath'

const START_MS = 400 // how long the start of a file waits for the context
const REST_MS = 10_000 // paused this long, the context lets the phone's audio go to sleep

export class SoundOut {
  private ctx: AudioContext | null = null
  private graph: Graph | null = null
  private source: MediaElementAudioSourceNode | null = null
  private el: HTMLMediaElement | null = null
  private last: [Chain, number, number] | null = null
  private joining: Promise<boolean> | null = null
  private rest: ReturnType<typeof setTimeout> | undefined
  private playing = false

  get rate() { return this.ctx?.sampleRate ?? 48000 }
  has(el: HTMLMediaElement | null) { return !!el && this.el === el }

  // set: what is to be heard. Kept for an element that joins later.
  set(c: Chain, boost: number, volume: number) {
    this.last = [c, boost, volume]
    if (this.el) this.graph?.set(...this.last)
  }

  // join takes the element in; false if the browser does not let sound start yet.
  join(el: HTMLMediaElement): Promise<boolean> {
    if (this.el === el) return Promise.resolve(true)
    return (this.joining ??= this.take(el).finally(() => (this.joining = null)))
  }
  private async take(el: HTMLMediaElement): Promise<boolean> {
    if (typeof AudioContext === 'undefined') return false
    try {
      if (!this.ctx) {
        this.ctx = new AudioContext()
        // A call, or the phone's own audio, can stop it while the video plays on.
        this.ctx.onstatechange = () => { if (this.playing) this.wake() }
      }
      const ctx = this.ctx
      if (ctx.state !== 'running') await Promise.race([ctx.resume(), new Promise((r) => setTimeout(r, START_MS))])
      if ((ctx.state as string) !== 'running') return false
      if (!this.graph) {
        this.graph = buildGraph(ctx)
        this.graph.output.connect(ctx.destination)
      }
      const src = ctx.createMediaElementSource(el)
      this.source?.disconnect()
      this.source = src
      this.el = el
      if (this.last) this.graph.set(...this.last, false)
      src.connect(this.graph.input)
      return true
    } catch {
      return false
    }
  }
  private wake() {
    if (this.ctx && this.ctx.state !== 'running' && this.ctx.state !== 'closed') void this.ctx.resume().catch(() => {})
  }
  // The element began or stopped playing.
  played() {
    clearTimeout(this.rest)
    this.playing = true
    if (this.el) this.wake()
  }
  paused() {
    this.playing = false
    clearTimeout(this.rest)
    this.rest = setTimeout(() => void this.ctx?.suspend().catch(() => {}), REST_MS)
  }
  // The element is gone; the next one gets a source of its own.
  leave(el: HTMLMediaElement) {
    this.playing = false
    if (this.el !== el) return
    this.source?.disconnect()
    this.source = this.el = null
    clearTimeout(this.rest)
    void this.ctx?.suspend().catch(() => {})
  }
}

// elVolume: whether an element's own volume does anything (not on an iPhone).
let elVolumeCache: boolean | null = null
export function elVolume(): boolean {
  if (elVolumeCache === null) {
    const a = document.createElement('audio')
    a.volume = 0.5
    elVolumeCache = a.volume === 0.5
  }
  return elVolumeCache
}
