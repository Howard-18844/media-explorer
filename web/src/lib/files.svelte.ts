// What the file actions show, wherever they were started: which window is open, and the line that
// says what was done, with Undo. Layout fills in `changed` and says who may use them.
import { msg, t } from './i18n.svelte'
import { ApiError, type Entry } from './api'
import type { MenuItem } from '../components/ContextMenu.svelte'
import { failures, filesApi, nameOf, tasks, told, type Change, type ChangeResult, type Doing } from './files'
  import { sfw } from './sfw.svelte'

export type Ask = { what: 'rename' | 'names' | 'up' | 'delete'; entries: Entry[] }
export type Page = 'deleted' | 'dupes' | 'changes'
export type Said = { text: string; bad?: string; batch?: number; seq: number }

// Without an answer the server may still have done it.
export const LOST = msg('The connection was lost, so it may have been done. Look at the list or at Recent changes.')
const OFF = msg('Its drive is not connected. Connect it and try again.')

class Files {
  allowed = $state(false) // admins
  ask = $state.raw<Ask | null>(null)
  page = $state<Page | null>(null)
  said = $state.raw<Said | null>(null)
  busy = $state(false)
  working = $state.raw<{ count: number; total: number } | null>(null) // work that takes longer
  changes = $state(0) // goes up with every change, for lists that are open
  // sure: the server did it, and what was only shown before is taken back; before that a list
  // shows what is about to be, or answers false and shows nothing yet.
  changed: (done: Change[], sure: boolean) => boolean = () => false
  last: Change[] = [] // the change being shown, so a selection can follow its files
  private seq = 0

  constructor() { tasks.working = (count, total) => (this.working = { count, total }) }

  say(text: string, bad = '', batch?: number) { this.said = { text, bad, batch, seq: ++this.seq } }

  // run does one thing and says how it went. guess: what the lists can show at once.
  async run(kind: Doing | 'undo', call: () => Promise<ChangeResult>, guess: Change[] = []): Promise<ChangeResult | null> {
    this.busy = true
    this.last = guess
    if (guess.length && !this.changed(guess, false)) this.last = guess = []
    // A selection goes back to the old names, then on to what was really done.
    const undone = guess.filter((c) => c.to).map((c) => ({ from: c.to, to: c.from })).reverse()
    try {
      const r = await call()
      this.last = [...undone, ...r.done]
      this.changed(r.done, true)
      const n = r.done.length
      const first = r.done[0]
      // SFW mode: the old place was in a list, so it is known whether its name may be said.
      const name = first && !sfw.hides(first.from || first.to) ? nameOf((kind === 'rename' ? first.to : first.from) || first.to || '') : ''
      const text = !n ? t('Nothing was changed') : kind === 'undo' ? t('Undone') : told(kind, n, name)
      if (n || r.failed.length || !r.ask?.length) this.say(text, [failures(r.failed.map((f) => (sfw.hides(f.path) ? { ...f, name: '' } : f))), r.note ?? ''].filter(Boolean).join(' '), n && kind !== 'undo' ? r.batch : undefined)
      return r
    } catch (e) {
      this.last = undone
      this.changed([], true)
      const m = (e as Error).message
      if (!(e instanceof ApiError)) this.say(msg('No answer from the server'), LOST)
      else this.say(msg('Nothing was changed'), m === 'offline' ? OFF : m === 'admin' ? t('Only an admin can change files.') : m || t('The server could not be reached. Try again.'))
      return null
    } finally {
      this.busy = false
      this.working = null
      this.changes++
      const mine = this.last
      setTimeout(() => { if (this.last === mine) this.last = [] }, 500)
    }
  }
  delete(entries: Entry[]) {
    const paths = entries.map((e) => e.path)
    return this.run('delete', () => filesApi.delete(paths), paths.map((from) => ({ from })))
  }
  undo(batch: number) { return this.run('undo', () => filesApi.undo(batch)) }

  // The same lines in every menu; key: a list where the keys work too.
  items(entries: Entry[], key = true): MenuItem[] {
    const hidden = !this.allowed, disabled = !entries.some((e) => !e.offline)
    return [
      { slot: 'file', label: entries.length > 1 ? t('Rename {n} items…', { n: entries.length }) : t('Rename…'), key: key ? 'F2' : undefined, rule: true, hidden, disabled, action: () => this.start('rename', entries) },
      { label: t('Name from details…'), hidden: hidden || entries.length > 1 || !entries[0]?.work, disabled, action: () => this.start('names', entries) },
      { label: t('Move up one level…'), hidden, disabled, action: () => this.start('up', entries) },
      { slot: 'file', label: t('Delete'), key: key ? t('Del') : undefined, hidden, disabled, action: () => this.start('delete', entries) },
    ]
  }

  // The window each action opens; a single file is deleted at once, since Undo is right there.
  start(what: Ask['what'], entries: Entry[]) {
    const list = entries.filter((e) => !e.offline)
    if (!this.allowed || this.busy) return
    if (!list.length) { this.say(msg('Nothing was changed'), OFF); return }
    if (what === 'delete' && list.length === 1 && list[0].kind !== 'dir') { void this.delete(list); return }
    if (what === 'rename' && list.length > 1) what = 'names'
    this.ask = { what, entries: list }
  }
}
export const files = new Files()
