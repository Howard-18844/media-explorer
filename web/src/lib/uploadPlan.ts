// The arithmetic of uploading in pieces.

export const PIECE = 8 * 1024 * 1024 // the server takes up to 16 MB
export const AT_ONCE = 2 // files

// pieceEnd is where the piece that starts at offset ends.
export const pieceEnd = (offset: number, size: number, piece = PIECE) => Math.min(size, offset + piece)

// retryWait grows with each failure in a row: 1, 2, 4 … 30 seconds.
export const retryWait = (tries: number) => Math.min(30_000, 1000 * 2 ** Math.min(tries, 10))

// retryable: the same request may work later. status 0: no answer came.
export const retryable = (status: number, error = '') =>
  status === 0 || status === 408 || status === 429 || (status >= 500 && status !== 507) || (status === 409 && (error === 'offline' || error === 'offset'))

export type Mark = { at: number; bytes: number } // bytes that had arrived at a time (ms)

// A server that keeps failing is given up on; a connection that is gone is
// waited for as long as it takes. failures: answers of 500 and more in a row.
export const SERVER_TRIES = 8
export const giveUp = (status: number, failures: number) => status >= 500 && failures > SERVER_TRIES

// speedOf keeps the marks of the last seconds and answers the bytes per second
// they show (0: not known yet).
export function speedOf(marks: Mark[], next: Mark, window = 8000): number {
  if (marks.length && next.bytes < marks[marks.length - 1].bytes) marks.length = 0 // began again
  marks.push(next)
  while (marks.length > 2 && next.at - marks[0].at > window) marks.shift()
  const first = marks[0]
  const ms = next.at - first.at
  return ms < 500 ? 0 : ((next.bytes - first.bytes) * 1000) / ms
}

export const secondsLeft = (size: number, sent: number, speed: number) => (speed > 0 ? Math.ceil((size - sent) / speed) : null)

// canUploadTo: path is a folder of a drive that is connected. A root without
// drives in it has one volume with no name.
export function canUploadTo(path: string, volumes: { root: string; name: string; online: boolean }[]): boolean {
  const [root, drive] = path.split('/')
  const of = volumes.filter((v) => v.root === root)
  const whole = of.find((v) => v.name === '')
  return whole ? whole.online : !!drive && of.some((v) => v.name === drive && v.online)
}
