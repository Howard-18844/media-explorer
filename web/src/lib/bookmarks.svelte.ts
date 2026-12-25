import { call, type Entry } from './api'
import { insert, type Bookmark } from './bookmarks'
import { msg } from './i18n.svelte'
import { player } from './player.svelte'
import { fmtTime } from './time'

export type BookmarksAnswer = { bookmarks: Bookmark[]; entries: Entry[] }
export const bookmarksOf = (path: string) => call<BookmarksAnswer>('GET', '/api/bookmarks' + (path ? '?path=' + encodeURIComponent(path) : ''))

// The bookmarks of what plays: the panel, the marks on the seek line and the key B share them.
class NowBookmarks {
  list = $state.raw<Bookmark[]>([])
  path = ''
  changed = $state(0) // counts what was added, changed or removed, for pages that list them
  editing = $state<number | null>(null)
  draft = $state('')
  gone = $state.raw<Bookmark | null>(null) // the last one removed, for Undo
  said = $state.raw<{ text: string; time: string } | null>(null) // shown for a moment over the bar
  private seq = 0
  private saidTimer: ReturnType<typeof setTimeout> | undefined

  // can: there is a time to keep. Not while another player has the file.
  get can(): boolean {
    const e = player.current
    return !!e && e.id > 0 && (e.kind === 'audio' || e.kind === 'video') && !!player.info && player.info.mode !== 'unsupported' && !player.mxNote
  }

  async load(path: string) {
    if (path !== this.path) {
      this.commit() // a note being written when the next file starts is kept
      this.list = []
      this.gone = null
    }
    this.path = path
    const seq = ++this.seq
    if (!path) return
    try {
      const r = await bookmarksOf(path)
      if (seq === this.seq) this.list = r.bookmarks
    } catch { /* offline: none to show */ }
  }

  private say(text: string, time = '') {
    this.said = { text, time }
    clearTimeout(this.saidTimer)
    this.saidTimer = setTimeout(() => (this.said = null), 2200)
  }

  private async post(path: string, atMs: number, note: string): Promise<boolean> {
    try {
      const b = await call<Bookmark>('POST', '/api/bookmarks', { path, atMs, note })
      if (path === this.path) {
        this.seq++ // a list on its way predates this one
        this.list = insert(this.list, b)
        void this.load(path) // for those the dropped answer had
      }
      this.changed++
      return true
    } catch {
      this.say(msg('Could not save the bookmark.'))
      return false
    }
  }

  async add() {
    if (!this.can) return
    const path = player.current!.path
    const atMs = Math.max(0, Math.round(player.time * 1000))
    player.poke() // the mark is seen where the bar had hidden itself
    if (await this.post(path, atMs, '')) this.say(msg('Bookmark added at {time}'), fmtTime(atMs))
  }

  edit(b: Bookmark) {
    this.commit()
    this.draft = b.note
    this.editing = b.id
  }
  cancel = () => { this.editing = null }
  commit() {
    const id = this.editing
    this.editing = null
    const old = this.list.find((b) => b.id === id)
    const typed = this.draft
    const note = typed.trim()
    const path = this.path
    if (!old || note === old.note) return
    this.seq++
    this.list = this.list.map((b) => (b.id === old.id ? { ...b, note } : b))
    call<void>('PUT', `/api/bookmarks/${old.id}`, { note }).then(() => this.changed++, () => {
      this.say(msg('The note was not saved.'))
      if (this.path !== path) return
      // Back as it was, and open again with what was typed, unless another note is being written.
      this.list = this.list.map((b) => (b.id === old.id ? old : b))
      if (this.editing !== null) return
      this.draft = typed
      this.editing = old.id
    })
  }

  async remove(b: Bookmark) {
    this.seq++
    this.list = this.list.filter((x) => x.id !== b.id)
    this.gone = b
    try {
      await call<void>('DELETE', `/api/bookmarks/${b.id}`)
      this.changed++
    } catch {
      this.gone = null
      this.say(msg('Could not save the bookmark.'))
      void this.load(this.path)
    }
  }
  async undo() {
    const b = this.gone
    this.gone = null
    if (b) await this.post(b.path, b.atMs, b.note)
  }
}
export const bookmarks = new NowBookmarks()
