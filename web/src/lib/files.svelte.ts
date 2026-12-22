// What the file actions show, wherever they were started: which window is open, and the line that
// says what was done, with Undo. Layout fills in `changed` and says who may use them.
import type { Entry } from './api'
import { failures, filesApi, nameOf, told, type Change, type ChangeResult, type Doing } from './files'

export type Ask = { what: 'rename' | 'names' | 'up' | 'delete'; entries: Entry[] }
export type Page = 'deleted' | 'dupes' | 'changes'
export type Said = { text: string; bad?: string; batch?: number; seq: number }

const OFF = 'Its drive is not connected. Connect it and try again.'

class Files {
  allowed = $state(false) // admins
  ask = $state.raw<Ask | null>(null)
  page = $state<Page | null>(null)
  said = $state.raw<Said | null>(null)
  busy = $state(false)
  changes = $state(0) // goes up with every change, for lists that are open
  // sure: the server did it; before that a list only shows what is about to be.
  changed: (done: Change[], sure: boolean) => void = () => {}
  last: Change[] = [] // the change being shown, so a selection can follow its files
  private seq = 0

  say(text: string, bad = '', batch?: number) { this.said = { text, bad, batch, seq: ++this.seq } }

  // run does one thing and says how it went. guess: what the lists can show at once.
  async run(kind: Doing | 'undo', call: () => Promise<ChangeResult>, guess: Change[] = []): Promise<ChangeResult | null> {
    this.busy = true
    this.last = guess
    if (guess.length) this.changed(guess, false)
    try {
      const r = await call()
      this.last = [...guess, ...r.done]
      this.changed(r.done, true)
      const n = r.done.length
      const first = r.done[0]
      const name = first ? nameOf((kind === 'rename' ? first.to : first.from) || first.to || '') : ''
      const text = !n ? 'Nothing was changed' : kind === 'undo' ? 'Undone' : told(kind, n, name)
      this.say(text, [failures(r.failed), r.note ?? ''].filter(Boolean).join(' '), n && kind !== 'undo' ? r.batch : undefined)
      return r
    } catch (e) {
      this.changed([], true)
      const m = (e as Error).message
      this.say('Nothing was changed', m === 'offline' ? OFF : m === 'admin' ? 'Only an admin can change files.' : m || 'The server could not be reached. Try again.')
      return null
    } finally {
      this.busy = false
      this.changes++
      setTimeout(() => (this.last = []), 500)
    }
  }
  delete(entries: Entry[]) {
    const paths = entries.map((e) => e.path)
    return this.run('delete', () => filesApi.delete(paths), paths.map((from) => ({ from })))
  }
  undo(batch: number) { return this.run('undo', () => filesApi.undo(batch)) }

  // The window each action opens; a single file is deleted at once, since Undo is right there.
  start(what: Ask['what'], entries: Entry[]) {
    const list = entries.filter((e) => !e.offline)
    if (!this.allowed || this.busy) return
    if (!list.length) { this.say('Nothing was changed', OFF); return }
    if (what === 'delete' && list.length === 1 && list[0].kind !== 'dir') { void this.delete(list); return }
    if (what === 'rename' && list.length > 1) what = 'names'
    this.ask = { what, entries: list }
  }
}
export const files = new Files()
