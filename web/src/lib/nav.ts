// Explorer-style navigation history plus URL-hash encoding.

// Entry i mirrors browser history entry i (its state holds { me: i, loc }), so the browser's own
// back/forward (mouse buttons, phone back gesture) walk the same list. '' marks an entry from
// before a reload whose location is only known to the browser.
export function createNav(start: string) {
  let stack: string[] = [start]
  let i = 0
  return {
    get current() {
      return stack[i]
    },
    get index() {
      return i
    },
    // jump makes entry idx the current one, at loc (a browser back/forward landed there).
    jump(idx: number, loc: string) {
      if (idx < 0) return
      while (stack.length <= idx) stack.push('')
      stack[idx] = loc
      i = idx
    },
    get canBack() {
      return i > 0
    },
    get canForward() {
      return i < stack.length - 1
    },
    peekBack(): string | null {
      return i > 0 ? stack[i - 1] || null : null
    },
    peekForward(): string | null {
      return i < stack.length - 1 ? stack[i + 1] || null : null
    },
    peekUp(): string | null {
      return parentOf(stack[i])
    },
    back(): string | null {
      if (i <= 0) return null
      i--
      return stack[i]
    },
    forward(): string | null {
      if (i >= stack.length - 1) return null
      i++
      return stack[i]
    },
    up(): string | null {
      const parent = parentOf(stack[i])
      if (parent === null) return null
      stack = stack.slice(0, i + 1)
      stack.push(parent)
      i++
      return parent
    },
    go(path: string) {
      if (path === stack[i]) return
      stack = stack.slice(0, i + 1)
      stack.push(path)
      i++
    },
  }
}

// childToward: the child of folder `cur` on the way to `from` (a path inside it), or null.
// Going up from Movies/Film/Extras to Movies points at Movies/Film.
export function childToward(cur: string, from: string): string | null {
  if (!cur || !from.startsWith(cur + '/')) return null
  return cur + '/' + from.slice(cur.length + 1).split('/')[0]
}

// Locations: a folder path, 'lib:<id>' (a library), home, favourites, or 'item:<folder path>' (a folder page).
export const HOME = ':home' // a colon never starts a root name
export const isHome = (loc: string) => loc === HOME
export const FAVORITES = ':fav'
export const isFavorites = (loc: string) => loc === FAVORITES
// Lists in their own order: every playlist, the play history, or ':pl/<id>', one playlist.
export const PLAYLISTS = ':pls'
export const HISTORY = ':hist'
export const BOOKMARKS = ':marks' // the latest bookmarks
export const playlistLoc = (id: number) => ':pl/' + id
export const playlistId = (loc: string): number | null => (/^:pl\/\d+$/.test(loc) ? Number(loc.slice(4)) : null)
export const isListPage = (loc: string) => loc === PLAYLISTS || loc === HISTORY || loc === BOOKMARKS || playlistId(loc) !== null
// 'all:<folder path>': every file below a folder in one list.
export const isBelow = (loc: string) => loc.startsWith('all:')
export const belowLoc = (path: string) => 'all:' + path
// The start of the Drives tab, DLsite's ranking, and the questions that find something to play.
export const DRIVES = ':drives'
export const TRENDING = ':trend'
export const ASK = ':ask'
// What was listened to.
export const STATS = ':stats'
export const LOG = ':log' // what was done in the app, for admins
// "Surprise me": from everywhere, or from one folder (':surprise/<folder path>').
export const surpriseLoc = (path: string) => (path ? ':surprise/' + path : ':surprise')
export const surpriseIn = (loc: string): string | null => (loc === ':surprise' ? '' : loc.startsWith(':surprise/') ? loc.slice(10) : null)
// A series made by hand. A folder that is one keeps its own path.
export const seriesLoc = (id: number) => ':series/' + id
export const seriesId = (loc: string): number | null => (/^:series\/\d+$/.test(loc) ? Number(loc.slice(8)) : null)
// loadsItself: a page that asks the server for what it shows, so there is no listing to load for it.
export const loadsItself = (loc: string) => isHome(loc) || isListPage(loc) || loc === DRIVES || loc === TRENDING || loc === ASK || loc === STATS || loc === LOG || surpriseIn(loc) !== null || seriesId(loc) !== null
export const isItemPage = (loc: string) => loc.startsWith('item:')
export const itemLoc = (path: string) => 'item:' + path
// folderOf: the folder path a location shows ('' for home and libraries).
export function folderOf(loc: string): string {
  if (isItemPage(loc)) return loc.slice(5)
  if (isBelow(loc)) return loc.slice(4)
  if (loadsItself(loc) || isFavorites(loc) || isLibrary(loc)) return ''
  return loc
}

export function isLibrary(loc: string): boolean {
  return /^lib:\d+$/.test(loc)
}

export function libraryId(loc: string): number | null {
  return isLibrary(loc) ? Number(loc.slice(4)) : null
}

export function parentOf(path: string): string | null {
  if (playlistId(path) !== null) return PLAYLISTS
  if (path === TRENDING || path === ASK || path === LOG) return HOME
  const from = surpriseIn(path)
  if (from !== null) return from || HOME
  if (path === STATS || seriesId(path) !== null) return FAVORITES
  if (isLibrary(path) || loadsItself(path) || isFavorites(path)) return null
  if (isItemPage(path)) path = path.slice(5)
  if (isBelow(path)) return path.slice(4)
  const k = path.lastIndexOf('/')
  return k < 0 ? null : path.slice(0, k)
}

// affectsListing reports whether a "dir" event for eventPath changes the listing of current: the
// folder itself changed, or one of its direct children did (e.g. a probe result in a subfolder
// alters that subfolder's item tile, or a scan of the child rewrote its own entry).
export function affectsListing(eventPath: unknown, current: string): boolean {
  if (isItemPage(current)) current = current.slice(5)
  if (isBelow(current)) return typeof eventPath === 'string' && (eventPath === current.slice(4) || eventPath.startsWith(current.slice(4) + '/'))
  if (typeof eventPath !== 'string' || !current || loadsItself(current)) return false
  return eventPath === current || parentOf(eventPath) === current
}

const PAGES = [[DRIVES, '#/drives'], [TRENDING, '#/trending'], [ASK, '#/ask'], [STATS, '#/stats'], [LOG, '#/log']] as const
export function toHash(path: string): string {
  const id = libraryId(path)
  if (id !== null) return '#/l/' + id
  if (isHome(path)) return '#/home'
  if (isFavorites(path)) return '#/favorites'
  if (path === PLAYLISTS) return '#/playlists'
  if (path === HISTORY) return '#/history'
  if (path === BOOKMARKS) return '#/bookmarks'
  for (const [loc, h] of PAGES) if (path === loc) return h
  if (playlistId(path) !== null) return '#/playlist/' + playlistId(path)
  if (seriesId(path) !== null) return '#/series/' + seriesId(path)
  if (isItemPage(path)) return '#/i/' + enc(path.slice(5))
  if (isBelow(path)) return '#/a/' + enc(path.slice(4))
  const from = surpriseIn(path)
  if (from !== null) return from ? '#/surprise/' + enc(from) : '#/surprise'
  return '#/b/' + enc(path)
}
const enc = (p: string) => p.split('/').map(encodeURIComponent).join('/')

export function fromHash(hash: string): string {
  const m = /^#\/l\/(\d+)$/.exec(hash)
  if (m) return 'lib:' + m[1]
  if (hash === '#/home') return HOME
  if (hash === '#/favorites') return FAVORITES
  if (hash === '#/playlists') return PLAYLISTS
  if (hash === '#/history') return HISTORY
  if (hash === '#/bookmarks') return BOOKMARKS
  for (const [loc, h] of PAGES) if (hash === h) return loc
  const pl = /^#\/playlist\/(\d+)$/.exec(hash)
  if (pl) return playlistLoc(Number(pl[1]))
  const series = /^#\/series\/(\d+)$/.exec(hash)
  if (series) return seriesLoc(Number(series[1]))
  if (hash === '#/surprise') return surpriseLoc('')
  const item = hash.startsWith('#/i/')
  const all = hash.startsWith('#/a/')
  const surprise = hash.startsWith('#/surprise/')
  const pre = item ? '#/i/' : all ? '#/a/' : surprise ? '#/surprise/' : '#/b/'
  if (!hash.startsWith(pre)) return ''
  try {
    const p = hash.slice(pre.length).split('/').map(decodeURIComponent).join('/')
    return item || all || surprise ? (p ? (item ? 'item:' : all ? 'all:' : ':surprise/') + p : '') : p
  } catch {
    return ''
  }
}
