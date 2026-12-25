// The small pictures over the seek bar. The server joins them into one sheet, ten to a row; how
// many there are follows from the length alone (internal/thumbs: SeekFrames).

const EVERY_MS = 10_000, MIN = 10, MAX = 100, ACROSS = 10
const KNOB = 14 // px, the slider's thumb: its middle stays half of it inside either end

export const frameCount = (durationMs: number): number =>
  Math.min(MAX, Math.max(MIN, Math.floor(durationMs / EVERY_MS)))

// frameAt: which of n evenly spread frames stands for this part of the length (0 to 1).
export const frameAt = (frac: number, n: number): number => Math.max(0, Math.min(n - 1, Math.floor(frac * n) || 0))

// tileStyle shows frame i of a sheet of n as a background.
export function tileStyle(i: number, n: number): { size: string; position: string } {
  const cols = Math.min(ACROSS, n), rows = Math.ceil(n / ACROSS)
  const pos = (at: number, of: number) => (of > 1 ? +((at / (of - 1)) * 100).toFixed(4) : 0) + '%'
  return {
    size: `${cols * 100}% ${rows * 100}%`,
    position: `${pos(i % ACROSS, cols)} ${pos(Math.floor(i / ACROSS), rows)}`,
  }
}
export const sheetRows = (n: number): number => Math.ceil(n / ACROSS)

// timeAt: the time under a pointer x px into a slider this wide.
export function timeAt(x: number, width: number, duration: number): number {
  if (width <= KNOB) return 0
  return Math.max(0, Math.min(1, (x - KNOB / 2) / (width - KNOB))) * duration
}
// knobX: where on the slider that time is.
export const knobX = (frac: number, width: number): number => KNOB / 2 + Math.max(0, Math.min(1, frac)) * (width - KNOB)

// bubbleLeft centres a box on x, kept inside the screen.
export const bubbleLeft = (x: number, box: number, screen: number, margin = 8): number =>
  Math.max(margin, Math.min(screen - margin - box, x - box / 2))
