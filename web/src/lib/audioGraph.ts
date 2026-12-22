// The Web Audio nodes for a Chain (soundMath.ts). The nodes never change places: every setting is a
// gain that glides, so nothing clicks, and with everything at 0 dB the sound passes untouched.
import { EQ_HZ, HEARING_HZ } from './soundSettings'
import { BAND_Q, toGain, usable, type Chain } from './soundMath'

const GLIDE = 0.02 // seconds; about 0.1 s until a change is complete

// The limiter behind the boost. A compressor of the Web Audio specification also turns everything up
// by itself (0.6 of what it takes off a full-scale sound); that is taken back, so 200 % is 200 %.
const LIMIT = { threshold: -3, ratio: 20 }
const MAKEUP_DB = 0.6 * (LIMIT.threshold / LIMIT.ratio - LIMIT.threshold)

export type Graph = {
  input: AudioNode
  output: AudioNode
  // glide false: at once, before anything plays.
  set(c: Chain, boost: number, volume: number, glide?: boolean): void
}

export function buildGraph(ctx: BaseAudioContext): Graph {
  const gain = (v = 1) => { const g = ctx.createGain(); g.gain.value = v; return g }
  const bands = (hz: readonly number[]) => hz.map((f) => {
    const b = ctx.createBiquadFilter()
    b.type = 'peaking'
    b.frequency.value = Math.min(f, ctx.sampleRate / 2)
    b.Q.value = BAND_Q
    b.gain.value = 0
    return b
  })
  const chain = (...nodes: AudioNode[]) => nodes.reduce((a, b) => a.connect(b))

  // Mono becomes stereo first, or the right ear would be silent behind the splitter.
  const input = gain()
  input.channelCount = 2
  input.channelCountMode = 'explicit'
  input.channelInterpretation = 'speakers'
  const split = ctx.createChannelSplitter(2), merge = ctx.createChannelMerger(2)
  input.connect(split)
  const left = bands(HEARING_HZ), right = bands(HEARING_HZ), eq = bands(EQ_HZ)
  const leftOut = gain(), rightOut = gain(), pre = gain()
  split.connect(left[0], 0)
  chain(...left, leftOut).connect(merge, 0, 0)
  split.connect(right[0], 1)
  chain(...right, rightOut).connect(merge, 0, 1)
  chain(merge, ...eq, pre)

  // The boost has a way of its own, so the limiter touches nothing while there is none.
  const plain = gain(), boosted = gain(), boostedOut = gain(0), out = gain()
  const limit = ctx.createDynamicsCompressor()
  limit.threshold.value = LIMIT.threshold
  limit.ratio.value = LIMIT.ratio
  limit.knee.value = 0
  limit.attack.value = 0.002
  limit.release.value = 0.15
  chain(pre, plain, out)
  chain(pre, boosted, limit, boostedOut, out)

  return {
    input,
    output: out,
    set(c, boost, volume, glide = true) {
      const to = (p: AudioParam, v: number) => {
        if (glide) p.setTargetAtTime(v, ctx.currentTime, GLIDE)
        else p.value = v
      }
      const all = (nodes: BiquadFilterNode[], hz: readonly number[], db: number[]) => nodes.forEach((b, i) => to(b.gain, usable(hz[i], ctx.sampleRate) ? db[i] : 0))
      all(left, HEARING_HZ, c.left)
      all(right, HEARING_HZ, c.right)
      all(eq, EQ_HZ, c.eq)
      to(leftOut.gain, toGain(c.leftDb))
      to(rightOut.gain, toGain(c.rightDb))
      to(pre.gain, toGain(c.preDb + c.matchDb + c.trimDb))
      const on = boost > 1
      to(plain.gain, on ? 0 : 1)
      to(boosted.gain, on ? boost : 1)
      to(boostedOut.gain, on ? toGain(-MAKEUP_DB) : 0)
      to(out.gain, volume)
    },
  }
}
