// Time formatting for the player and progress labels.

const pad = (x: number) => String(x).padStart(2, '0')

// fmtTime: 0:07, 12:34, 1:45:02 (rounded down to the second; negative and NaN read as 0).
export function fmtTime(ms: number): string {
  const s = Number.isFinite(ms) && ms > 0 ? Math.floor(ms / 1000) : 0
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), r = s % 60
  return h ? `${h}:${pad(m)}:${pad(r)}` : `${m}:${pad(r)}`
}

// fmtPair: "12:34 / 1:45:02". When the total has hours, the position is shown with hours too.
export function fmtPair(posMs: number, durMs: number): string {
  const total = fmtTime(durMs)
  let pos = fmtTime(posMs)
  if (total.split(':').length === 3 && pos.split(':').length === 2) pos = '0:' + pos.padStart(5, '0')
  return `${pos} / ${total}`
}
