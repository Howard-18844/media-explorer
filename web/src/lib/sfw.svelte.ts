import { t } from './i18n.svelte'
import { msg } from './i18n.svelte'
import { SvelteMap } from 'svelte/reactivity'
import { call, type Entry } from './api'
import { tr } from './translate.svelte'
import { cardOf, type Card } from './works'

// SFW mode: covers of works not rated for all ages are blurred and their titles are not shown,
// everywhere. It is apart from "Blur covers", which blurs every picture there is.
//
// What is adult is asked from the server, for files (the pictures) and for paths (the titles),
// many at once, and only while the mode is on. Until the answer is here a thing counts as adult.

const KEY = 'me.sfw'
const BATCH = 1000
export const HIDDEN = msg('Hidden title')

const idOf = (url: string) => Number(/\/api\/(?:thumb|art|sprite|seek|file)\/(\d+)/.exec(url)?.[1] ?? 0)

class Sfw {
  on = $state(false)
  private ids = new SvelteMap<number, boolean>()
  private paths = new SvelteMap<string, boolean>()
  private askedIds = new Set<number>()
  private askedPaths = new Set<string>()
  private wantIds = new Set<number>()
  private wantPaths = new Set<string>()
  private timer: ReturnType<typeof setTimeout> | undefined
  constructor() {
    try { this.on = localStorage.getItem(KEY) === '1' } catch { /* private mode */ }
  }
  set(on: boolean) {
    this.on = on
    try { localStorage.setItem(KEY, on ? '1' : '0') } catch { /* private mode */ }
    this.refresh()
  }

  // hides: the title of what is at path is not to be shown.
  hides(path: string | undefined): boolean {
    if (!this.on || !path) return false
    this.want(0, path)
    return this.paths.get(path) ?? true
  }
  // hidesPic: the same for a picture or clip, by its address.
  hidesPic(url: string | undefined): boolean {
    // Pictures and samples from DLsite are not files here: their address says when they are not for all ages.
    if (this.on && url && /[?&]rated=0\b/.test(url)) return true
    const id = this.on && url ? idOf(url) : 0
    if (!id) return false
    this.want(id, '')
    return this.ids.get(id) ?? true
  }
  // pic is an address to show, '' while it must not be.
  pic(url: string | undefined): string {
    return !url || this.hidesPic(url) ? '' : url
  }
  // name is a title as shown for what is at path; nothing much while that is still being asked.
  name(path: string | undefined, title: string): string {
    if (!this.hides(path)) return title
    return this.paths.has(path!) ? t(HIDDEN) : '…'
  }
  // beside: words that go with a title (a folder, a location), gone with it.
  beside(path: string | undefined, text: string | undefined): string {
    return this.hides(path) ? '' : (text ?? '')
  }

  // know asks about what is about to be shown, so nothing has to change right after. It never
  // holds a page up for long.
  async know(entries: Entry[], paths: string[] = []): Promise<void> {
    if (!this.on) return
    for (const p of paths) this.want(0, p)
    for (const e of entries.slice(0, 300)) {
      this.want(0, e.path)
      for (const u of [e.thumb, e.cover, e.item?.tile]) if (u) this.want(idOf(u), '')
      for (const id of e.mosaic ?? []) this.want(id, '')
    }
    if (this.wantIds.size + this.wantPaths.size) await Promise.race([this.ask(), new Promise((r) => setTimeout(r, 1500))])
  }
  // refresh: works were found or corrected; what is on screen is asked again, and stays as it is meanwhile.
  refresh() {
    this.askedIds.clear()
    this.askedPaths.clear()
    if (!this.on) return
    for (const id of this.ids.keys()) if (this.wantIds.size < BATCH) this.want(id, '')
    for (const p of this.paths.keys()) if (this.wantPaths.size < BATCH) this.want(0, p)
  }

  private want(id: number, path: string) {
    if (id && !this.askedIds.has(id)) this.wantIds.add(id)
    else if (path && !this.askedPaths.has(path)) this.wantPaths.add(path)
    else return
    this.timer ??= setTimeout(() => void this.ask(), 20)
  }
  private async ask(): Promise<void> {
    clearTimeout(this.timer)
    this.timer = undefined
    const ids = [...this.wantIds].slice(0, BATCH)
    const paths = [...this.wantPaths].slice(0, BATCH)
    for (const x of ids) { this.wantIds.delete(x); this.askedIds.add(x) }
    for (const x of paths) { this.wantPaths.delete(x); this.askedPaths.add(x) }
    if (this.wantIds.size + this.wantPaths.size) this.timer = setTimeout(() => void this.ask(), 20)
    if (!ids.length && !paths.length) return
    try {
      const r = await call<{ ids: number[]; paths: string[] }>('POST', '/api/adult', { ids, paths })
      const adultIds = new Set(r.ids)
      const adultPaths = new Set(r.paths)
      for (const x of ids) if (this.ids.get(x) !== adultIds.has(x)) this.ids.set(x, adultIds.has(x))
      for (const x of paths) if (this.paths.get(x) !== adultPaths.has(x)) this.paths.set(x, adultPaths.has(x))
    } catch {
      // Not known, so still hidden; asked again when next shown.
      for (const x of ids) this.askedIds.delete(x)
      for (const x of paths) this.askedPaths.delete(x)
    }
  }
}
export const sfw = new Sfw()

// nameOf is the title of an entry as shown: in Chinese when that is on, hidden in SFW mode.
export const nameOf = (e: Entry): string => sfw.name(e.path, tr(e.label ?? e.name))
// tipOf is what shows on resting on it: the name of the file.
export const tipOf = (e: Entry): string | undefined => (sfw.hides(e.path) ? undefined : e.label ? `${e.label} (${e.name})` : e.name)
// cardFor is what the card of an entry says: in SFW mode without what tells what a hidden one is.
export function cardFor(e: Entry): Card {
  const c = cardOf(e, nameOf(e))
  return sfw.hides(e.path) ? { ...c, code: '', tags: [] } : c
}
