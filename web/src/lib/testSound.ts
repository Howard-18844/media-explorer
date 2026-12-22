// The sounds of the hearing test. They go straight to the earphones, not through the player.
import { buildGraph, type Graph } from './audioGraph'
import { PULSES, type Round } from './hearing'
import { toGain, type Chain } from './soundMath'

// Noise shaped roughly like a voice, at -20 dB on average. Played equally in both ears that is
// NOISE_LUFS loud (measured with ffmpeg's ebur128).
export const NOISE_LUFS = -15.3
const NOISE_DB = -20

export function noiseBuffer(ctx: BaseAudioContext, pulsed: boolean): AudioBuffer {
  const rate = ctx.sampleRate, n = Math.round(rate * 4.8), out = ctx.createBuffer(1, n, rate), d = out.getChannelData(0)
  // A band from about 250 Hz to 3 kHz: one-pole filters are plenty for this. It is run in for a
  // while first, and the ends are blended, so it can go round without a seam.
  const lp = 1 - Math.exp((-2 * Math.PI * 3000) / rate), hp = 1 - Math.exp((-2 * Math.PI * 250) / rate)
  const seam = Math.round(rate * 0.1), all = new Float32Array(n + seam)
  let a = 0, b = 0, low = 0, seed = 12345
  for (let i = -rate / 2; i < all.length; i++) {
    seed = (seed * 16807) % 2147483647
    a += lp * ((seed / 2147483647) * 2 - 1 - a)
    b += lp * (a - b)
    low += hp * (b - low)
    if (i >= 0) all[Math.floor(i)] = b - low
  }
  let sum = 0
  for (let i = 0; i < n; i++) {
    const k = Math.min(1, i / seam)
    d[i] = all[i] * Math.sqrt(k) + (i < seam ? all[n + i] * Math.sqrt(1 - k) : 0)
    sum += d[i] * d[i]
  }
  const level = toGain(NOISE_DB) / Math.sqrt(sum / n)
  const on = 0.42, period = 0.6, fade = 0.03 // seconds; eight pulses go into the 4.8 s
  for (let i = 0; i < n; i++) {
    const t = (i / rate) % period
    d[i] *= level * (pulsed ? Math.max(0, Math.min(1, t / fade, (on - t) / fade)) : 1)
  }
  return out
}

export class TestSound {
  private ctx = new AudioContext()
  private graph: Graph | null = null
  private noise: AudioBufferSourceNode | null = null
  private tone: { osc: OscillatorNode; env: GainNode } | null = null

  // Call from a press, or the browser may not let it sound.
  async ready(): Promise<boolean> {
    if (this.ctx.state !== 'running') await Promise.race([this.ctx.resume(), new Promise((r) => setTimeout(r, 1000))])
    return this.ctx.state === 'running'
  }
  // play: a round's pulsed tone in one ear, now. A silent round plays nothing.
  play(r: Pick<Round, 'ear' | 'hz' | 'db' | 'silent'>) {
    this.hush()
    if (r.silent) return
    const { ctx } = this
    const osc = ctx.createOscillator(), env = ctx.createGain(), merge = ctx.createChannelMerger(2)
    osc.frequency.value = r.hz
    env.gain.value = 0
    const peak = toGain(r.db), fade = PULSES.fadeMs / 1000, from = ctx.currentTime + 0.02
    for (let i = 0; i < PULSES.count; i++) {
      const t = from + (i * (PULSES.onMs + PULSES.offMs)) / 1000, end = t + PULSES.onMs / 1000
      env.gain.setValueAtTime(0, t)
      env.gain.linearRampToValueAtTime(peak, t + fade)
      env.gain.setValueAtTime(peak, end - fade)
      env.gain.linearRampToValueAtTime(0, end)
    }
    osc.connect(env).connect(merge, 0, r.ear === 'left' ? 0 : 1)
    merge.connect(ctx.destination)
    osc.start(from)
    osc.stop(from + (PULSES.count * (PULSES.onMs + PULSES.offMs)) / 1000)
    osc.onended = () => merge.disconnect()
    this.tone = { osc, env }
  }
  // hush ends the tone early, without a click.
  hush() {
    const t = this.tone
    this.tone = null
    if (!t) return
    const now = this.ctx.currentTime
    t.env.gain.cancelScheduledValues(now)
    t.env.gain.setTargetAtTime(0, now, 0.008)
    try { t.osc.stop(now + 0.06) } catch { /* it has ended */ }
  }
  // startNoise plays noise through a chain; level() and chain() change it while it plays.
  startNoise(c: Chain, db: number, pulsed: boolean) {
    this.stopNoise()
    if (!this.graph) {
      this.graph = buildGraph(this.ctx)
      this.graph.output.connect(this.ctx.destination)
    }
    this.graph.set(c, 1, 0, false)
    this.noise = this.ctx.createBufferSource()
    this.noise.buffer = noiseBuffer(this.ctx, pulsed)
    this.noise.loop = true
    this.noise.connect(this.graph.input)
    this.noise.start()
    this.setNoise(c, db)
  }
  // db: gain on the noise's own level.
  setNoise(c: Chain, db: number) {
    this.graph?.set(c, 1, toGain(db))
  }
  stopNoise() {
    const n = this.noise
    this.noise = null
    if (!n) return
    this.graph?.output instanceof GainNode && this.graph.output.gain.setTargetAtTime(0, this.ctx.currentTime, 0.015)
    try { n.stop(this.ctx.currentTime + 0.1) } catch { /* not started */ }
  }
  close() {
    this.hush()
    this.stopNoise()
    setTimeout(() => void this.ctx.close().catch(() => {}), 150)
  }
}
