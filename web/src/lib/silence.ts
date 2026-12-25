// Long silences in songs and voice works are passed over. The server finds them
// (GET /api/silences); this decides where to jump. Nothing here touches the player.

export const SILENCE_LENGTHS = [2, 4, 8] // seconds a silence has to be longer than
export const EDGE = 0.5 // seconds of it kept at each side, so nothing is cut off

export type Span = [number, number] // ms
export type Silences = { state: 'ready' | 'working' | 'none'; spans: Span[] }
export type Jump = { to: number; skipped: number } // seconds

const spanAt = (spans: Span[], t: number) => spans.find(([a, b]) => t * 1000 >= a && t * 1000 < b)

export class SilenceSkip {
  private path = ''
  private spans: Span[] = []
  private done = false // nothing more to ask about this file
  private next = 0 // when to ask (again)
  private wait = 0
  // Where someone went by hand: the silence around that spot is played until it is left.
  private held: number | null = null

  constructor(private ask: (path: string) => Promise<Silences>) {}

  seeked(t: number | null) {
    this.held = t
  }

  // tick: the file at path is at t. len is the chosen length, 0 while nothing may be skipped.
  tick(path: string, t: number, len: number, now: number): Jump | null {
    if (path !== this.path) {
      this.path = path
      this.spans = []
      this.done = false
      this.next = this.wait = 0
    }
    if (!len) return null
    if (!this.done && now >= this.next) void this.fetch(path, now)
    const span = spanAt(this.spans, t)
    if (this.held !== null && this.spans.length) {
      if (span && spanAt(this.spans, this.held) === span) return null
      this.held = null
    }
    if (!span || span[1] - span[0] <= len * 1000) return null
    const to = span[1] / 1000 - EDGE
    if (t < span[0] / 1000 + EDGE || to - t < 0.25) return null
    this.held = to // a seek may land a little early: once is enough
    return { to, skipped: to - t }
  }

  private async fetch(path: string, now: number) {
    this.wait = Math.min(30_000, this.wait * 2 || 3000)
    this.next = now + this.wait
    try {
      const r = await this.ask(path)
      if (path !== this.path || r.state === 'working') return
      this.done = true
      this.spans = r.spans
    } catch { /* asked again later */ }
  }
}
