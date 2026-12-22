// The hearing test, without sound or screen: which tone comes next and what the answers mean.
// The usual way of finding a threshold: 10 dB quieter after a tone that was heard, 5 dB louder after
// one that was not, until the same quietest level was heard twice on the way up. Some rounds are
// silent, to notice presses that answer nothing.
import { HEARING_HZ, type Thresholds } from './soundSettings'

export type Ear = 'left' | 'right'
export type Round = { ear: Ear; hz: number; db: number; silent: boolean; gapMs: number }

export const START_DB = -45 // below full scale: quiet
export const LOUDEST_DB = -20 // a tone is never louder than this
export const QUIETEST_DB = -90
const SILENT_PART = 0.2
export const PULSES = { count: 3, onMs: 220, offMs: 180, fadeMs: 30 }
export const ANSWER_MS = 1200 // after the last pulse
export const toneMs = PULSES.count * (PULSES.onMs + PULSES.offMs)

export class Staircase {
  db = START_DB
  // undefined: not found yet; null: not heard even at the loudest
  result: number | null | undefined = undefined
  private rising = false // the last tone was not heard
  private heardAt = new Map<number, number>()
  private missedTop = 0
  answer(heard: boolean) {
    if (this.result !== undefined) return
    if (!heard) {
      if (this.db >= LOUDEST_DB && ++this.missedTop >= 2) this.result = null
      this.rising = true
      this.db = Math.min(LOUDEST_DB, this.db + 5)
      return
    }
    if (this.rising || this.db <= QUIETEST_DB) {
      const n = (this.heardAt.get(this.db) ?? 0) + 1
      this.heardAt.set(this.db, n)
      if (n >= 2) {
        this.result = this.db
        return
      }
    }
    this.rising = false
    this.db = Math.max(QUIETEST_DB, this.db - 10)
  }
}

export class HearingTest {
  left: Thresholds = {}
  right: Thresholds = {}
  // Frequencies one ear could not hear at all: they are left out of the correction.
  unheard: { ear: Ear; hz: number }[] = []
  private todo: { ear: Ear; hz: number }[]
  private at = 0
  private stairs = new Staircase()
  private silents = 0
  private falsePresses = 0
  private now: Round | null = null
  private wasSilent = true // the first round never is
  private random: () => number

  constructor(random: () => number = Math.random, hz: readonly number[] = HEARING_HZ) {
    this.random = random
    // 1000 Hz first: the easiest to recognise.
    const order = [...hz].sort((a, b) => Number(b === 1000) - Number(a === 1000) || a - b)
    this.todo = order.flatMap((f): { ear: Ear; hz: number }[] => (random() < 0.5 ? [{ ear: 'left', hz: f }, { ear: 'right', hz: f }] : [{ ear: 'right', hz: f }, { ear: 'left', hz: f }]))
  }
  get done() { return this.at >= this.todo.length }
  get step() { return this.at } // tones settled
  get steps() { return this.todo.length }
  // sure: the presses followed the tones.
  get sure() { return this.falsePresses < 2 || this.falsePresses * 3 <= this.silents }

  // round: what to play now. The same one until it is answered.
  round(): Round | null {
    if (this.done) return null
    if (!this.now) {
      const silent = !this.wasSilent && this.random() < SILENT_PART
      this.now = { ...this.todo[this.at], db: this.stairs.db, silent, gapMs: Math.round(700 + this.random() * 1800) }
    }
    return this.now
  }
  answer(heard: boolean) {
    const r = this.now
    if (!r) return
    this.now = null
    this.wasSilent = r.silent
    if (r.silent) {
      this.silents++
      if (heard) this.falsePresses++
      return
    }
    this.stairs.answer(heard)
    const res = this.stairs.result
    if (res === undefined) return
    if (res === null) this.unheard.push({ ear: r.ear, hz: r.hz })
    else this[r.ear][r.hz] = res
    this.at++
    this.stairs = new Staircase()
  }
  // early: pressed before the tone began. Counts as a press at nothing.
  early() {
    this.falsePresses++
  }
}
