// The uploads of this page: two files at a time, each in pieces, going on by itself when the
// connection comes back.
import { msg } from './i18n.svelte'
import { ApiError, call, csrfToken } from './api'
import { crc32 } from './crc32'
import { AT_ONCE, giveUp, pieceEnd, retryWait, retryable, speedOf, type Mark } from './uploadPlan'

export type Upload = {
  key: number
  file: File
  dir: string
  state: 'waiting' | 'sending' | 'retrying' | 'finishing' | 'done' | 'failed'
  sent: number
  speed: number // bytes per second, 0: not known
  error: string // a key of the dictionary, or what the server said
}
type Run = { id: string; stop: AbortController; wake?: () => void; marks: Mark[] }

const STALL = 60_000 // ms without a byte before a piece is given up
const UNREADABLE = msg('The file can no longer be read. Choose it again.')
const REFUSED = msg('The server refused the upload.')
const LOST = msg('Paused: no connection. Trying again…')
const OFFLINE = msg('Paused: the drive is not connected. Trying again…')
const TROUBLE = msg('Paused: the server can’t take it just now. Trying again…')

class Failed extends Error {
  status: number
  code: string
  constructor(status: number, code: string, message = code) {
    super(message)
    this.status = status
    this.code = code
  }
}

// XMLHttpRequest and not fetch: only it says how much of a body has gone.
function putPiece(url: string, body: Blob, signal: AbortSignal, progress: (n: number) => void): Promise<number> {
  return new Promise((resolve, reject) => {
    const x = new XMLHttpRequest()
    let stall: ReturnType<typeof setTimeout>
    const alive = () => { clearTimeout(stall); stall = setTimeout(() => x.abort(), STALL) }
    const stop = () => x.abort()
    const end = () => { clearTimeout(stall); signal.removeEventListener('abort', stop) }
    x.open('PUT', url)
    x.setRequestHeader('X-CSRF-Token', csrfToken())
    x.upload.onprogress = (e) => { alive(); progress(e.loaded) }
    x.onload = () => {
      end()
      let r: { offset?: number; error?: string } = {}
      try { r = JSON.parse(x.responseText) } catch { /* a proxy's own page */ }
      if (x.status === 200 && typeof r.offset === 'number') resolve(r.offset)
      else reject(new Failed(x.status === 200 ? 0 : x.status, r.error ?? ''))
    }
    x.onerror = x.onabort = () => { end(); reject(new Failed(0, '')) }
    signal.addEventListener('abort', stop)
    alive()
    x.send(body)
  })
}

async function ask<T>(method: string, url: string, body: unknown, signal: AbortSignal): Promise<T> {
  try {
    return await call<T>(method, url, body, signal)
  } catch (e) {
    if (e instanceof ApiError) throw new Failed(e.status, e.message)
    throw new Failed(0, '')
  }
}

class Uploads {
  items = $state<Upload[]>([])
  target = $state('') // the folder a new upload goes into; '': none here
  pick: () => void = () => {} // opens the file chooser; the panel sets it
  finished: (dir: string) => void = () => {} // a file is in its folder
  private runs = new Map<number, Run>()
  private key = 0

  get busy() { return this.items.some((u) => u.state !== 'done' && u.state !== 'failed') }

  add(files: Iterable<File>, dir: string) {
    for (const file of files) {
      const same = (u: Upload) => u.dir === dir && u.file.name === file.name && u.file.size === file.size && u.file.lastModified === file.lastModified
      if (this.items.some((u) => same(u) && u.state !== 'done' && u.state !== 'failed')) continue
      this.items.push({ key: ++this.key, file, dir, state: 'waiting', sent: 0, speed: 0, error: '' })
    }
    this.pump()
  }

  retry(u: Upload) {
    u.state = 'waiting'
    u.error = ''
    this.pump()
  }

  // cancel also takes a finished or failed line off the list.
  cancel(u: Upload) {
    const run = this.runs.get(u.key)
    run?.stop.abort()
    run?.wake?.()
    // Not asked to be sure: without a connection the server forgets it after a day.
    if (run?.id && u.state !== 'done') void call('DELETE', '/api/upload/' + run.id).catch(() => {})
    this.runs.delete(u.key)
    this.items = this.items.filter((x) => x.key !== u.key)
    this.pump()
  }

  clearDone() { for (const u of this.items.filter((x) => x.state === 'done')) this.cancel(u) }

  // stop: the page of this account is going away.
  stop() {
    for (const r of this.runs.values()) { r.stop.abort(); r.wake?.() }
    this.runs.clear()
    this.items = []
  }

  // The connection is said to be back: no more waiting.
  wake() { for (const r of this.runs.values()) r.wake?.() }

  private pump() {
    let going = this.items.filter((u) => u.state !== 'waiting' && u.state !== 'done' && u.state !== 'failed').length
    for (const u of this.items) {
      if (going >= AT_ONCE) return
      if (u.state !== 'waiting') continue
      going++
      void this.send(u)
    }
  }

  private async send(u: Upload) {
    let run = this.runs.get(u.key)
    const id = run?.id ?? ''
    run = { id, stop: new AbortController(), marks: [] }
    this.runs.set(u.key, run)
    u.state = 'sending'
    try {
      await this.pieces(u, run)
      u.state = 'done'
      u.sent = u.file.size
      this.finished(u.dir)
    } catch (e) {
      if (!run.stop.signal.aborted) {
        const f = e instanceof Failed ? e : null
        u.state = 'failed'
        u.error = f && f.message && f.message !== 'admin' && f.message !== 'csrf' ? f.message : REFUSED
      }
    }
    u.speed = 0
    this.pump()
  }

  private async pieces(u: Upload, run: Run) {
    const { signal } = run.stop
    let tries = 0
    let failures = 0 // of the server, in a row
    let lost = 0 // times the server no longer knew the upload
    let offset = -1 // not known: ask
    for (;;) {
      signal.throwIfAborted()
      try {
        if (!run.id) {
          const r = await ask<{ id: string; offset: number }>('POST', '/api/upload', { path: u.dir, name: u.file.name, size: u.file.size, modified: u.file.lastModified }, signal)
          run.id = r.id
          offset = r.offset
          if (signal.aborted) { void call('DELETE', '/api/upload/' + r.id).catch(() => {}); return }
        }
        if (offset < 0) offset = (await ask<{ offset: number }>('GET', '/api/upload/' + run.id, undefined, signal)).offset
        u.sent = offset
        u.state = 'sending'
        while (offset < u.file.size) {
          const from = offset
          const piece = u.file.slice(from, pieceEnd(from, u.file.size))
          let bytes: ArrayBuffer
          try {
            bytes = await piece.arrayBuffer()
          } catch {
            throw new Failed(400, UNREADABLE)
          }
          const crc = crc32(new Uint8Array(bytes)).toString(16)
          offset = await putPiece(`/api/upload/${run.id}?offset=${from}&crc=${crc}`, piece, signal, (n) => {
            u.sent = from + n
            u.speed = speedOf(run.marks, { at: performance.now(), bytes: u.sent })
          })
          u.sent = offset
          tries = failures = 0
        }
        u.state = 'finishing'
        await ask('POST', `/api/upload/${run.id}/finish`, undefined, signal)
        return
      } catch (e) {
        if (signal.aborted || !(e instanceof Failed)) throw e
        offset = -1
        if (e.status === 404 && run.id && lost++ < 1) { run.id = ''; continue }
        if (e.status >= 500) failures++
        else if (e.status) failures = 0
        if (!retryable(e.status, e.code) || giveUp(e.status, failures)) throw e
        // A file that was moved or changed on the phone fails like a lost connection.
        try {
          await u.file.slice(0, 1).arrayBuffer()
        } catch {
          throw new Failed(400, UNREADABLE)
        }
        u.state = 'retrying'
        // Why it waits: the drive is away, the server is in trouble, or nothing came back.
        u.error = e.code === 'offline' ? OFFLINE : e.status ? TROUBLE : LOST
        u.speed = 0
        run.marks = []
        await new Promise<void>((done) => {
          const t = setTimeout(done, retryWait(tries++))
          run.wake = () => { clearTimeout(t); done() }
        })
        run.wake = undefined
      }
    }
  }
}

export const uploads = new Uploads()
