<script lang="ts">
  import { msg, t as tx } from '../lib/i18n.svelte'
  import { onMount, tick, untrack } from 'svelte'
  import { Kept, keptLists } from '../lib/kept'
  import { coverOf, fly, look, turnPage } from '../lib/motion'
  import { api, ApiError, type ContinueItem, type Entry, type FolderData, type Library, type LibraryView, type TermKind, type UserSettings } from '../lib/api'
  import { createNav, fromHash, toHash, parentOf, affectsListing, isLibrary, libraryId, HOME, isHome, isItemPage, itemLoc, isBelow, belowLoc, folderOf, childToward, FAVORITES, isFavorites, isListPage, loadsItself, playlistId, playlistLoc, ASK, DRIVES, LOG, STATS, TRENDING, seriesId, surpriseIn, surpriseLoc, BOOKMARKS } from '../lib/nav'
  import SeriesPage from './SeriesPage.svelte'
  import SeriesCards from './SeriesCards.svelte'
  import SeriesDialog from './SeriesDialog.svelte'
  import { queueFrom, seriesApi, type Episode } from '../lib/series'
  import { actions } from '../lib/actions.svelte'
  import FloatingLyrics from './FloatingLyrics.svelte'
  import { TAB_ROOT, beside, isTab, tabOf, tabOrder, type Tab } from '../lib/tabs'
  import { still, swipe } from '../lib/swipe'
  import Tabs from './Tabs.svelte'
  import ListTabs from './ListTabs.svelte'
  import BookmarksPage from './BookmarksPage.svelte'
  import DrivesPage from './DrivesPage.svelte'
  import TrendingPage from './TrendingPage.svelte'
  import { isTagLang, tagWords } from '../lib/tagWords.svelte'
  import StatsPage from './StatsPage.svelte'
  import LogPage from './LogPage.svelte'
  import { nameOf } from '../lib/sfw.svelte'
  import { realPath } from '../lib/realPath.svelte'
  import { files } from '../lib/files.svelte'
  import { canGuess, filesApi, movedEntries, movedFolder, movedPath, type Change } from '../lib/files'
  import FileActions from './FileActions.svelte'
  import Uploads from './Uploads.svelte'
  import Icon from './Icon.svelte'
  import ListPage from './ListPage.svelte'
  import PlaylistDialog from './PlaylistDialog.svelte'
  import { smart, type SmartEdit } from '../lib/smart.svelte'
  import Home from './Home.svelte'
  import FolderPage from './FolderPage.svelte'
  import CoverDialog from './CoverDialog.svelte'
  import PlayerStage from './PlayerStage.svelte'
  import PlayerBar from './PlayerBar.svelte'
  import MiniPlayer from './MiniPlayer.svelte'
  import Empty from './Empty.svelte'
  import Playlist from './Playlist.svelte'
  import SearchBar from './SearchBar.svelte'
  import TagDialog from './TagDialog.svelte'
  import type { Mark } from './MarkButtons.svelte'
  import { player } from '../lib/player.svelte'
  import { native } from '../lib/native'
  import { tellHidden } from '../lib/offline'
  import { watchActivity } from '../lib/active'
  import { playable, workQueue } from '../lib/playlist'
  import { firstTrack } from '../lib/covers'
  import { tracksOf } from '../lib/tree'
  import { debounce } from '../lib/debounce'
  import { NO_FILTERS, SEARCH_DEBOUNCE_MS, fromRule, onlyTerm, search, searchActive, searchQuery, type Filters, type SearchSort } from '../lib/search'
  import { readSeed, readSort } from '../lib/sort'
  import { sfw } from '../lib/sfw.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import { lengths } from '../lib/lengths.svelte'
  import { affectsLibrary, defaultSort, inVolume, libViewKey, offlineMessage, visibleEntries } from '../lib/library'
  import Toolbar from './Toolbar.svelte'
  import Libraries from './Libraries.svelte'
  import LibraryEditor from './LibraryEditor.svelte'
  import Tree from './Tree.svelte'
  import Browser, { type SelectReq } from './Browser.svelte'
  import LineResults from './LineResults.svelte'
  import Segmented from './Segmented.svelte'
  import SettingsDialog from './SettingsDialog.svelte'
  import Toast from './Toast.svelte'
  import PreviewPane, { invalidateMains } from './PreviewPane.svelte'
  import ImageViewer from './ImageViewer.svelte'
  import DocViewer from './DocViewer.svelte'
  import ZipDialog from './ZipDialog.svelte'
  import { zip } from '../lib/zip.svelte'
  import { docs } from '../lib/docs.svelte'
  import { keysBlocked, overlayOpen as keysBlockedNow } from '../lib/overlay'
  import { tracker } from '../lib/thumbs'
  import { sound } from '../lib/sound'

  let { username, isAdmin = false, onLogout }: { username: string; isAdmin?: boolean; onLogout: () => void } = $props()

  let nav = createNav('')
  let current = $state('')
  let canBack = $state(false)
  let canForward = $state(false)
  let entries = $state.raw<Entry[]>([]) // always replaced, never changed in place
  let entriesFor = $state('') // the location they were last loaded for
  let favSeries = $state(-1) // series cards above the favourites
  let folderSeries = $state('') // 'on': the folder is shown as a series; 'off': someone chose folders
  let truncated = $state(false) // the list of everything below was cut short
  let pathError = $state('')
  let previewOpen = $state(false)
  // The desktop's side pane can be shut to give the listing its room; remembered on this device.
  let paneShut = $state(readFlag('me.paneShut'))
  function setPane(shut: boolean) {
    paneShut = shut
    try { localStorage.setItem('me.paneShut', shut ? '1' : '0') } catch { /* storage unavailable */ }
  }
  let treeWidth = $state(readWidth())
  let roots: string[] = []
  let view = $state<UserSettings['view']>('grid')
  let tileSize = $state(160)
  let settings = $state<UserSettings>({ hoverSound: false, hoverDelayMs: 300, hoverVolume: 0.6, tileSize: 160, view: 'grid' })
  let settingsOpen = $state(false)
  let toast = $state('')
  let settingsTimer: ReturnType<typeof setTimeout> | undefined
  let pendingSettings: Partial<UserSettings> = {}
  let previewEntry = $state<Entry | null>(null)
  let sizeTimer: ReturnType<typeof setTimeout> | undefined
  // Libraries: the sidebar list, and the open library (from its last load) with its view.
  let libs = $state<Library[]>([])
  let currentLib = $state<Library | null>(null)
  let libView = $state<LibraryView>('items')
  let hideOffline = $state(readHideOffline())
  let hideWatched = $state(readFlag('me.hideWatched'))
  let volumeSignal = $state<{ root: string; seq: number } | null>(null)
  let selectReq = $state<SelectReq | null>(null)
  // Where each folder view was scrolled to and which entry was picked, for coming back to it.
  const memo = new Map<string, { scrollTop: number; path: string | null }>()
  let browser: { snapshot: () => { scrollTop: number; path: string | null } } | undefined = $state()
  const isBrowseLoc = (loc: string) => !isItemPage(loc) && !loadsItself(loc)
  function remember() {
    if (current && current !== goneAt && !loadsItself(current)) pages.put(current, listing())
    if (!searching && browser && isBrowseLoc(current)) memo.set(current, browser.snapshot())
    keepPlace()
  }
  // The other pages keep where they and their rows were scrolled to.
  const places = new Map<string, { y: number; x: [string, number][] }>()
  const rowsOf = (box: HTMLElement) => [...box.querySelectorAll<HTMLElement>('[data-row]')]
  function keepPlace() {
    const box = searching ? null : main?.querySelector<HTMLElement>('[data-scroll]')
    if (box) places.set(current, { y: box.scrollTop, x: rowsOf(box).map((r) => [r.dataset.row!, r.scrollLeft]) })
  }
  async function backToPlace() {
    const p = places.get(current), at = current
    if (!p) return
    await tick()
    const box = current === at ? main?.querySelector<HTMLElement>('[data-scroll]') : null
    if (!box) return
    box.scrollTop = p.y
    const x = new Map(p.x)
    for (const r of rowsOf(box)) r.scrollLeft = x.get(r.dataset.row!) ?? 0
  }

  // The four tabs. Each remembers the page it was left on; coming back to it finds that page.
  let tab = $state<Tab>('home')
  const tabLoc: Record<Tab, string> = { ...TAB_ROOT }
  const pageOf = () => main?.querySelector<HTMLElement>(':scope > :not(.stage, .still)') ?? null
  // How each tab looked when it was left, to show it beside the page under a swiping finger.
  const stills = new Map<Tab, HTMLElement>()
  $effect(() => { void sfw.on; void blockedTags.changed; void view; stills.clear() })
  function leaveTab() {
    const page = narrow ? pageOf() : null
    if (page) stills.set(activeTab, still(page))
  }
  // The last search, for coming back to the tab Search.
  let lastSearch: { q: string; filters: Filters; results: Entry[]; total: number; leftOut: number; top: number } | null = null
  let searchBrowser: { snapshot: () => { scrollTop: number } } | undefined = $state()
  let searchPlace = $state<SelectReq | null>(null)
  function keepSearch() {
    if (searching) lastSearch = { q: searchQ, filters, results, total, leftOut, top: searchBrowser?.snapshot().scrollTop ?? 0 }
  }
  function openSearch() {
    const l = lastSearch
    if (!searching && l) {
      searchQ = lastQ = l.q
      filters = { ...l.filters, kinds: filters.kinds }
      results = l.results
      total = l.total
      leftOut = l.leftOut
      searchPlace = { path: null, scrollTop: l.top, seq: (selectReq?.seq ?? 0) + 1 }
      selectReq = { path: null, seq: searchPlace.seq }
    }
    previewOpen = false
    filtersOpen = true
    searchEdits++
  }
  let toolbar: { focusSearch: () => void } | undefined = $state()
  // pickTab: another tab opens where it was left, the one that is open goes to where it starts.
  async function pickTab(t: Tab, swiped = false) {
    const from = activeTab, same = t === from
    if (player.viewOpen) player.closeView()
    if (!swiped) leaveTab()
    if (t === 'search' && (same || !tabLoc.search)) {
      if (searching) { toolbar?.focusSearch(); return }
      openSearch()
      if (!swiped) { await tick(); turnPage(pageOf(), 14 * Math.sign(tabOrder(t) - tabOrder(from))) }
      return
    }
    const root = TAB_ROOT[t]
    const to = same ? root : tabLoc[t]
    if (same && to === current) {
      const calm = matchMedia('(prefers-reduced-motion: reduce)').matches
      main?.querySelector('[data-scroll]')?.scrollTo({ top: 0, behavior: calm ? 'auto' : 'smooth' })
      if (isBrowseLoc(current)) selectReq = { path: null, scrollTop: 0, seq: (selectReq?.seq ?? 0) + 1 }
      return
    }
    const how = { tab: t, side: swiped ? 0 : same ? -1 : Math.sign(tabOrder(t) - tabOrder(from)) }
    const going = go(to, null, false, how)
    const mine = loadSeq
    // The folder it was left in has gone, or its drive has.
    if (!(await going) && loadSeq === mine && root && to !== root) await go(root, null, false, how)
  }
  let shownStill: HTMLElement | null = null
  const swiping = {
    can: () => narrow && !player.viewOpen && !player.fullscreen && navLoads === 0 && !keysBlockedNow(),
    begin(dir: 1 | -1) {
      const page = pageOf(), to = beside(activeTab, dir)
      if (!page) return null
      let next: HTMLElement | null = null
      if (to) {
        next = stills.get(to) ?? null
        if (!next) {
          next = document.createElement('div')
          next.className = 'still'
        }
        next.style.transform = `translate3d(${dir * 100}%, 0, 0)`
        main!.append(next)
        next.dispatchEvent(new Event('placed'))
        shownStill = next
      }
      return { page, next }
    },
    async end(dir: 1 | -1, on: boolean) {
      const to = beside(activeTab, dir)
      if (on && to) {
        const page = pageOf()
        const copy = page ? still(page) : null
        const was = activeTab
        await pickTab(to, true)
        if (copy) stills.set(was, copy)
        // A list first fits its columns and goes back to where it was scrolled.
        await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
      }
      shownStill?.remove()
      shownStill = null
    },
  }
  // arrive: restore the view of a folder we were in before, or, coming up out of a subfolder,
  // point at the folder we came out of. A new folder starts at the top.
  function arrive(prev: string) {
    if (!isBrowseLoc(current)) return
    const seq = (selectReq?.seq ?? 0) + 1
    const m = memo.get(current)
    if (m) { selectReq = { ...m, seq }; return }
    const child = childToward(current, isItemPage(prev) ? folderOf(prev) : prev)
    selectReq = child ? { path: child, seq } : { path: null, scrollTop: 0, seq }
  }
  const libName = $derived(libs.find((l) => l.id === libraryId(current))?.name ?? currentLib?.name ?? '')
  const libSort = $derived(isLibrary(current) && currentLib ? defaultSort(currentLib.type) : null)
  const shownEntries = $derived(visibleEntries(entries, hideOffline, hideWatched))

  function setView(v: UserSettings['view']) {
    view = v
    api.saveSettings({ view: v }).catch(() => {})
  }
  function setSize(n: number) {
    tileSize = n
    clearTimeout(sizeTimer)
    sizeTimer = setTimeout(() => api.saveSettings({ tileSize: n }).catch(() => {}), 300)
  }
  // Hover settings apply immediately; saving is debounced so slider drags don't spam the server.
  function changeSettings(p: Partial<UserSettings>) {
    settings = { ...settings, ...p }
    if (p.tagLang) tagWords.set(p.tagLang)
    pendingSettings = { ...pendingSettings, ...p }
    clearTimeout(settingsTimer)
    settingsTimer = setTimeout(flushSettings, 300)
  }
  function flushSettings() {
    clearTimeout(settingsTimer)
    const p = pendingSettings
    pendingSettings = {}
    if (Object.keys(p).length) api.saveSettings(p).catch(() => {})
  }
  function toggleSound() {
    changeSettings({ hoverSound: !settings.hoverSound })
    flushSettings()
  }
  // Once per page session, if sound is on but the page was never clicked, say how to enable it.
  $effect(() => {
    if (sound.needsHint(settings) && matchMedia('(hover: hover)').matches) { // nothing to hover with on touch
      sound.markHintShown()
      toast = tx('Click anywhere once to allow hover sound')
    }
  })
  let selected = $state<Entry[]>([])
  let narrow = $state(false)
  let viewer = $state<{ images: Entry[]; startId: number } | null>(null)
  // An explicit preview request wins over the selection until the selection changes.
  const shown = $derived(previewEntry ?? (selected.length === 1 ? selected[0] : null))
  function showEntry(e: Entry) {
    previewEntry = e
    previewOpen = true
    if (paneShut) setPane(false)
  }

  // Folder pages: the open page's data, and a track to point out (from Continue watching).
  let folderData = $state.raw<FolderData | null>(null)
  let highlight = $state<string | null>(null)
  // The cover on its way: seen before the page changes, sent off once the new page stands.
  let main: HTMLElement | undefined = $state()
  const worksOf = (...locs: string[]) => locs.filter((l) => l && isItemPage(l)).map(folderOf)
  function seen(...locs: string[]) {
    for (const path of worksOf(...locs)) {
      const c = look(coverOf(path))
      if (c) return { path, c }
    }
    return null
  }
  async function pageTurned(from: ReturnType<typeof seen>, back: boolean) {
    await tick()
    const page = main?.querySelector(':scope > :not(.stage)')
    turnPage(page, from ? 0 : back ? -14 : 14)
    if (!from) return
    // A list first fits its columns and goes back to where it was scrolled: two frames.
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)))
    if (page?.isConnected) fly(from.c, coverOf(from.path))
  }
  // The player opens out of the bar's cover, or the page's, and goes back into the bar.
  let wasOpen = false
  $effect.pre(() => {
    const open = player.viewOpen && player.active
    if (open === wasOpen) return
    wasOpen = open
    const bar = () => document.querySelector<HTMLElement>('footer.bar button.th')
    const art = () => document.querySelector<HTMLElement>('.stage.audio .art:not(.vid)')
    const from = untrack(() => (open ? look(isItemPage(current) ? coverOf(folderOf(current)) : null) ?? look(bar()) : look(art())))
    void tick().then(() => fly(from, open ? art() : bar(), true))
  })
  const folderName = (p: string) => p.slice(p.lastIndexOf('/') + 1) || p
  // An item folder opens its page; one with a single video starts playing at once.
  async function openFolder(e: Entry) {
    if (!(await go(itemLoc(e.path)))) return
    if (e.item?.mainKind !== 'video') return
    // Where it was left off may have changed since the page was last here.
    const at = current
    if (fromMemory && !(await refresh(true))) return
    const d = folderData
    if (current === at && d && e.item.main.length === 1 && d.tracks.length === 1 && d.tracks[0].kind === 'video' && !d.tree?.length && d.tracks[0].path !== d.pv?.entry?.path) playFolder(d.tracks[0])
  }
  // The page of a work was opened: have its drive awake and the first seconds read before play is pressed.
  let warmed = ''
  $effect(() => {
    const d = folderData
    if (!d || d.entry.path === warmed) return
    warmed = d.entry.path
    const at = (e: Entry) => player.progressFor(e)?.positionMs ?? 0
    const list = playable(tracksOf(d))
    const t = list.find((e) => at(e) > 0) ?? list.find((e) => !e.watched) ?? list[0]
    if (t) api.warm(t.id, untrack(() => at(t))).catch(() => {})
  })
  // playFolder: play the open folder page's tracks from t (startMs undefined = resume).
  function playFolder(t: Entry, startMs?: number) {
    const d = folderData
    if (!d) return
    const queue = workQueue(playable(tracksOf(d)), t, d.pv?.entry?.path)
    const i = queue.findIndex((x) => x.path === t.path)
    if (i < 0) {
      if (t.offline) offlineToast(t.location || t.path.split('/')[0])
      return
    }
    player.play(queue, i, { folder: folderOf(current), title: d.work?.title || d.title || d.entry.name, poster: d.poster, backdrop: d.backdrop, coverVideo: d.coverVideo }, { startMs })
  }
  // playSeries: an episode and, after it, the following ones.
  function playSeries(eps: Episode[], i: number, title: string) {
    const { queue, start } = queueFrom(eps, i)
    const e = eps[i].entry
    if (!queue.length) {
      if (e.offline) offlineToast(e.location || e.path.split('/')[0])
      else toast = tx('Nothing to play in this episode.')
      return
    }
    player.play(queue, start, { folder: e.path, title })
  }
  async function showAs(path: string, on: boolean) {
    try {
      await seriesApi.show(path, on)
      pages.drop(path)
      pages.drop(itemLoc(path))
      if (!on && isItemPage(current)) await go(path)
      else await refresh()
    } catch (e) {
      toast = (e as Error).message
    }
  }
  // playFile: play a file from a listing, with the playable files around it as the queue.
  function playFile(e: Entry, list: Entry[]) {
    if (e.offline) { offlineToast(e.location || e.path.split('/')[0]); return }
    const queue = playable(list)
    const i = queue.findIndex((x) => x.path === e.path)
    if (i < 0) { showEntry(e); return }
    const where = parentOf(e.path) ?? ''
    const title = searching ? tx('Search results') : isLibrary(current) ? libName : isFavorites(current) ? tx('Favourites') : folderName(where)
    player.play(queue, i, { folder: searching || isLibrary(current) || isFavorites(current) ? '' : where, title })
  }
  // closeAsk: the dialog is a place of its own, so the phone's Back button closes it too.
  function closeAsk() {
    const from = surpriseIn(current)
    if (current !== ASK && from === null) return // already left, for a work
    if (nav.canBack) history.back()
    else void go(from || HOME, null, true)
  }
  // playSurprise: a work as above; a film lying loose is played in its folder, not under the dialog.
  async function playSurprise(e: Entry) {
    if (e.kind === 'dir') return playWork(e)
    const folder = parentOf(e.path) ?? ''
    if (await go(folder.includes('/') ? itemLoc(folder) : folder, e.path)) void player.play([e], 0, { folder, title: nameOf(e) })
  }
  // playWork: open a work and start it where it was left.
  async function playWork(e: Entry) {
    if (e.kind !== 'dir') return void player.play([e], 0, { folder: parentOf(e.path) ?? '', title: nameOf(e) })
    if (!(await go(itemLoc(e.path)))) return
    const t = folderData?.entry.path === e.path ? firstTrack(playable(tracksOf(folderData)), folderData.pv, false) : undefined
    if (t) playFolder(t)
  }
  // openWork: a work offered on another's page; one that is a single file is pointed out in its folder.
  function openWork(e: Entry) {
    const folder = parentOf(e.path) ?? ''
    if (e.offline) offlineToast(e.path.split('/')[0])
    else if (e.kind === 'dir') go(itemLoc(e.path))
    else go(folder.includes('/') ? itemLoc(folder) : folder, e.path)
  }
  function previewPlay(e: Entry) {
    if (e.kind === 'dir' && e.item) openFolder(e)
    else playFile(e, searching ? shownResults : shownEntries)
  }
  async function openContinue(c: ContinueItem) {
    // A file straight under a root has no folder page (roots aren't folders of their own).
    await go(c.folder.includes('/') ? itemLoc(c.folder) : c.folder, c.entry.path)
  }

  // Search: the toolbar box and the filters; results replace the main view while active.
  let searchQ = $state('')
  let filters = $state<Filters>({ ...NO_FILTERS, kinds: readKinds() })
  let searchEdits = 0 // counts changes by the user, so a finished load only closes the search it was started from
  let filtersOpen = $state(false) // the search page without anything searched for yet
  // What kinds to show is a lasting choice; the other filters belong to one search.
  function readKinds(): string[] {
    try { return (localStorage.getItem('me.searchKinds') ?? '').split(',').filter(Boolean) } catch { return [] }
  }
  function setFilters(f: Filters) {
    if (!smart.edit && f.kinds.join() !== filters.kinds.join()) { // a rule's kinds are its own
      try { localStorage.setItem('me.searchKinds', f.kinds.join()) } catch { /* storage unavailable */ }
    }
    filters = f
    filtersOpen = true
    searchEdits++
  }
  // showTerm: a tag, person or circle on a details card: everything with it.
  function showTerm(kind: TermKind, name: string) {
    const f = onlyTerm(filters, kind, name)
    searchQ = ''
    previewOpen = false
    setFilters(f)
    if (player.viewOpen) player.closeView()
  }
  let results = $state<Entry[]>([])
  const shownResults = $derived(visibleEntries(results, false, hideWatched))
  let total = $state(0)
  let leftOut = $state(0) // results with a tag the user never wants to see
  let searchSort = $state<SearchSort>({ by: 'name', order: 'asc', ...readSort('search'), seed: readSeed() })
  let searchLoading = $state(false)
  let searchErr = $state('')
  let searchNonce = $state(0)
  const searching = $derived(filtersOpen || searchActive(searchQ, filters))
  // The search finds titles, or the lines of subtitles and lyrics.
  let searchFor = $state<'titles' | 'lines'>('titles')
  const inLines = $derived(searchFor === 'lines' && searchQ.trim() !== '')
  // A series folder looked into for its other files: for this visit only, the saved choice stays.
  let foldersFor = $state('')
  $effect(() => { if (foldersFor && folderOf(current) !== foldersFor) foldersFor = '' })
  async function lookInside(path: string) {
    foldersFor = path
    if (isItemPage(current)) await go(path)
  }
  const showsSeries = $derived(seriesId(current) !== null || (folderSeries === 'on' && foldersFor !== folderOf(current) && (isBrowseLoc(current) || isItemPage(current))))
  const favEmpty = $derived(isFavorites(current) && entriesFor === current && !entries.length && favSeries === 0)
  // Files shown as a grid or a list: what the view controls of the top bar are about.
  const showsFiles = $derived(searching || current === DRIVES || (isBrowseLoc(current) && !showsSeries && !favEmpty))
  const activeTab = $derived<Tab>(searching ? 'search' : tab)
  const atStart = $derived(searching || Object.values(TAB_ROOT).includes(current) || (isListPage(current) && playlistId(current) === null))
  // A search replaces the folder view, so save it just before that happens.
  let wasSearching = false
  $effect.pre(() => {
    const s = searching
    if (s && !wasSearching && browser && isBrowseLoc(untrack(() => current))) memo.set(untrack(() => current), browser.snapshot())
    wasSearching = s
  })
  const hereFolder = $derived(folderOf(current))
  let searchSeq = 0
  let lastQ = ''
  let searchCall: AbortController | undefined // the running request; a newer search calls it off
  const runSearch = debounce(async (p: string) => {
    const seq = ++searchSeq
    searchCall = new AbortController()
    try {
      const r = await search(p, searchCall.signal)
      await sfw.know(r.entries)
      if (seq !== searchSeq) return
      results = r.entries
      const was = previewEntry?.path
      previewEntry = (was && results.find((e) => e.path === was)) || previewEntry
      total = r.total
      leftOut = r.hidden ?? 0
      searchErr = ''
    } catch (e) {
      if (seq !== searchSeq) return
      searchErr = (e as Error).message || tx('Search failed')
    } finally {
      if (seq === searchSeq) searchLoading = false
    }
  }, SEARCH_DEBOUNCE_MS)
  $effect(() => {
    void searchNonce
    const p = searchQuery(searchQ, filters, hereFolder, searchSort, blockedTags.show)
    // A newer search calls the running one off at once, and only typing is waited for.
    searchSeq++
    searchCall?.abort()
    const typed = searchQ !== lastQ
    lastQ = searchQ
    if (!searchActive(searchQ, filters)) {
      runSearch.cancel()
      results = []
      total = leftOut = 0
      searchLoading = false
      searchErr = ''
      return
    }
    searchLoading = true
    runSearch(p)
    if (!typed) runSearch.flush()
  })
  // A smart playlist is made or changed on the search page, with its rule's filters; the kinds
  // chosen for searching stay as they were.
  async function smartSearch(edit: SmartEdit) {
    const r = edit.rule ? fromRule(edit.rule) : { q: '', filters: NO_FILTERS, folder: '' }
    if (r.folder && r.folder !== hereFolder && !(await go(r.folder))) {
      // Renamed outside the app, or deleted: the rule is changed without it.
      pathError = ''
      r.filters = { ...r.filters, here: false }
      toast = tx('The folder of this playlist is gone. Saving keeps the rule without it.')
    }
    searchFor = 'titles'
    smart.edit = edit
    searchQ = r.q
    filters = r.filters
    filtersOpen = true
    searchEdits++
  }
  smart.saved = (id) => { clearSearch(); void go(playlistLoc(id)) }
  function clearSearch(keep = false) {
    const ruled = !!smart.edit
    if (ruled) { smart.edit = null; lastSearch = null }
    else if (keep) keepSearch()
    else lastSearch = null
    searchQ = ''
    filters = { ...NO_FILTERS, kinds: ruled ? readKinds() : filters.kinds }
    filtersOpen = false
  }

  // Tags: the dialog (from the context menu), and keeping every copy of an entry in step.
  let tagFor = $state<Entry | null>(null)
  let listPage: ReturnType<typeof ListPage> | undefined = $state()
  const patchFolder = (d: FolderData, change: (e: Entry) => Entry): FolderData =>
    ({ ...d, entry: change(d.entry), tracks: d.tracks.map(change), folders: (d.folders ?? []).map(change), tree: d.tree?.map(change) })
  // patchEntries: change every shown or remembered copy of some entries.
  function patchEntries(change: (e: Entry) => Entry) {
    entries = entries.map(change)
    coming.clear()
    pages.update((l) => ({ ...l, entries: l.entries.map(change), folder: l.folder && patchFolder(l.folder, change) }))
    keptLists.update((v) => (v && typeof v === 'object' && 'entries' in v && Array.isArray(v.entries) ? { ...v, entries: (v.entries as Entry[]).map(change) } : v))
    results = results.map(change)
    if (previewEntry) previewEntry = change(previewEntry)
    if (folderData) folderData = patchFolder(folderData, change)
    player.patchAll(change)
    listPage?.patch(change)
  }
  function tagsChanged(path: string, tags: string[]) {
    patchEntries((e) => (e.path === path ? { ...e, tags } : e))
    if (filters.tags.length + filters.notTags.length) searchNonce++
  }
  // Watched and favourite marks show at once; the refresh then brings the folder counts in step.
  // Requests go out one after the other, so quick clicks land in the order they were made.
  let markQueue: Promise<unknown> = Promise.resolve()
  function mark(kind: Mark, list: Entry[], on: boolean) {
    const paths = list.map((e) => e.path)
    const exact = new Set(paths)
    const folders = list.filter((e) => e.kind === 'dir').map((e) => e.path + '/')
    const before = new Map<string, Entry>()
    refreshSeq++ // an answer already on its way predates this
    if (kind === 'favorite') pages.drop(FAVORITES)
    patchEntries((e) => {
      const inside = kind === 'watched' && folders.some((f) => e.path.startsWith(f))
      if (!exact.has(e.path) && !inside) return e
      if (!before.has(e.path)) before.set(e.path, e)
      if (kind === 'favorite') return { ...e, favorite: on }
      return { ...e, watched: on, ...(e.kind === 'dir' ? { watchedCount: on ? e.mediaCount : 0 } : {}) }
    })
    const undoPlayer = kind === 'watched' ? player.markedByHand(paths, on) : () => {}
    markQueue = markQueue.then(async () => {
      try {
        await (kind === 'watched' ? api.setWatched(paths, on) : api.setFavorite(paths, on))
      } catch {
        toast = tx('Could not save that. Try again.')
        undoPlayer()
        patchEntries((e) => {
          const b = before.get(e.path)
          return b ? { ...e, watched: b.watched, watchedCount: b.watchedCount, favorite: b.favorite } : e
        })
      }
      if (searching) searchNonce++
      scheduleRefresh()
    })
  }
  actions.rate = (entry, stars) => {
    const before = entry.stars
    const set = (n: number | undefined) => patchEntries((e) => (e.path === entry.path ? { ...e, stars: n || undefined } : e))
    refreshSeq++
    set(stars)
    markQueue = markQueue.then(() => api.setRating(entry.path, stars)).then(() => { if (searching) searchNonce++; scheduleRefresh() }, () => {
      toast = tx('Could not save that. Try again.')
      set(before)
    })
  }
  $effect(() => { document.documentElement.classList.toggle('private', player.privacy) })
  $effect(() => { void sfw.hides(player.current?.path); untrack(() => player.retell()) })
  $effect(() => { void sfw.on; tellHidden(player.privacy) })
  onMount(() => void blockedTags.load())
  // Another list of blocked tags: what is remembered was marked by the old one.
  $effect(() => {
    if (!blockedTags.changed) return
    pages.clear()
    coming.clear()
    keptLists.clear()
    untrack(() => { searchNonce++; scheduleRefresh() })
  })
  // A file played to its end: the server marks it, so only the shown copies change.
  player.onWatched = (path) => {
    refreshSeq++
    patchEntries((e) => (e.path === path ? { ...e, watched: true } : e))
    setTimeout(scheduleRefresh, 1000)
  }
  // The folder tree reads the folders again that something left or came to.
  async function refreshTree(done: Change[]) {
    const dirs = new Set(done.filter((c) => c.dir).flatMap((c) => [c.from, c.to]).map((p) => p && parentOf(p)))
    for (const root of [...dirs].slice(0, 20)) {
      if (root) volumeSignal = { root, seq: (volumeSignal?.seq ?? 0) + 1 }
      await tick()
    }
  }
  // Files were renamed, moved or deleted. Before the server has answered (sure: false) only the
  // open lists change; then every place that knows the old paths follows, and all is read again.
  $effect(() => { files.allowed = isAdmin })
  type Shown = { entries: Entry[]; results: Entry[]; folder: FolderData | null }
  let guessed: Shown & { was: Shown } | null = null
  const inFolder = () => [...(folderData?.tree ?? folderData?.tracks ?? []), ...(folderData?.folders ?? [])]
  files.changed = (done: Change[], sure: boolean) => {
    if (!sure && !(canGuess(entries, done) && canGuess(results, done) && canGuess(inFolder(), done))) return false
    // Lists read again meanwhile are true already.
    if (guessed && entries === guessed.entries) entries = guessed.was.entries
    if (guessed && results === guessed.results) results = guessed.was.results
    if (guessed && folderData === guessed.folder) folderData = guessed.was.folder
    const was = { entries, results, folder: folderData }
    refreshSeq++ // an answer already on its way predates this
    coming.clear()
    entries = movedEntries(entries, done, isBrowseLoc(current) && !isLibrary(current) && !isFavorites(current) && !isBelow(current) ? current : null)
    results = movedEntries(results, done, null)
    if (folderData) folderData = movedFolder(folderData, done)
    guessed = sure ? null : { entries, results, folder: folderData, was }
    if (!sure) return true
    void refreshTree(done)
    pages.clear()
    keptLists.clear()
    player.pathsMoved((p) => movedPath(p, done))
    if (previewEntry) previewEntry = movedEntries([previewEntry], done, null)[0] ?? null
    if (searching) searchNonce++
    listPage?.reload()
    // The open folder itself, or one above it, may have another name now, or be gone.
    const here = folderOf(current)
    const now = here ? movedPath(here, done) : here
    if (now !== here) void go(now === null ? (parentOf(done.find((c) => c.from && !c.to && (here + '/').startsWith(c.from + '/'))?.from ?? '') ?? HOME) : current.slice(0, current.length - here.length) + now, null, true)
    else scheduleRefresh()
    return true
  }
  // Details were corrected: fetch what is shown again.
  function workChanged() {
    sfw.refresh()
    if (searching) searchNonce++
    scheduleRefresh()
  }
  // coversChanged: another cover, position or PV for a folder. Any remembered page may show it, and
  // so does the player when it plays from there.
  async function coversChanged(path: string) {
    pages.clear()
    keptLists.clear()
    coming.clear()
    workChanged()
    listPage?.reload()
    const from = player.source.folder
    if (!player.active || !(from === path || from.startsWith(path + '/') || path.startsWith(from + '/'))) return
    const d = await fetchListing(itemLoc(from)).then((l) => l.folder, () => undefined)
    if (!d || player.source.folder !== from) return
    if (player.source.poster !== undefined) player.source = { ...player.source, poster: d.poster, backdrop: d.backdrop, coverVideo: d.coverVideo }
    const now = new Map(tracksOf(d).map((t) => [t.path, t]))
    player.patchAll((e) => { const t = now.get(e.path); return t ? { ...e, thumb: t.thumb, coverVideo: t.coverVideo, coverStill: t.coverStill } : e })
  }
  function openImage(e: Entry, images: Entry[]) {
    viewer = { images, startId: e.id }
  }
  function selectionChanged(s: Entry[]) {
    const same = s.length === selected.length && s.every((x, i) => x.path === selected[i].path)
    selected = s
    if (!same) previewEntry = null
  }

  function readWidth(): number {
    try {
      const v = Number(localStorage.getItem('me.treeWidth'))
      if (v >= 180 && v <= 480) return v
    } catch { /* storage unavailable */ }
    return 260
  }
  function readFlag(key: string): boolean {
    try { return localStorage.getItem(key) === '1' } catch { return false }
  }
  function toggleHideWatched() {
    hideWatched = !hideWatched
    try { localStorage.setItem('me.hideWatched', hideWatched ? '1' : '0') } catch { /* storage unavailable */ }
  }
  const watchedToggle = $derived({ label: tx('Hide watched'), on: hideWatched, title: tx('Leave out what you have finished'), onToggle: toggleHideWatched })
  const toggles = $derived([
    watchedToggle,
    // Only where something is on a drive that is not connected.
    ...(entries.some((e) => e.offline) ? [{ label: tx('Hide offline drives'), on: hideOffline, title: tx('Leave out what is on drives that are not connected'),
      onToggle: () => setHideOffline(!hideOffline) }] : []),
  ])
  // Every file below the open folder in one list.
  let opening = $state(false)
  const belowToggle = $derived({ label: tx('With subfolders'), pill: true, on: isBelow(current) || opening, title: tx('List every file below this folder, whatever folder it is in'),
    onToggle: async () => {
      if (opening) return
      opening = !isBelow(current)
      await go(isBelow(current) ? folderOf(current) : belowLoc(current))
      opening = false
    } })
  // A folder below a drive or root has a tracks page too, unless it holds nothing to play or open.
  const hasTracks = $derived(current.includes('/') && !isItemPage(current) && !isBelow(current) && entries.some((e) => e.kind === 'audio' || e.kind === 'video' || e.kind === 'dir'))
  function readHideOffline(): boolean {
    try { return localStorage.getItem('me.hideOffline') === '1' } catch { return false }
  }
  function setHideOffline(v: boolean) {
    hideOffline = v
    try { localStorage.setItem('me.hideOffline', v ? '1' : '0') } catch { /* storage unavailable */ }
  }
  // The view is kept per library; the in-memory copy covers unavailable storage.
  const libViews: Record<number, LibraryView> = {}
  function readLibView(id: number): LibraryView {
    if (libViews[id]) return libViews[id]
    let v: string | null = null
    try { v = localStorage.getItem(libViewKey(id)) } catch { /* storage unavailable */ }
    return v === 'folders' || v === 'files' ? v : 'items'
  }
  async function setLibView(v: LibraryView) {
    const id = libraryId(current)
    if (id === null || v === libView) return
    libViews[id] = v
    try { localStorage.setItem(libViewKey(id), v) } catch { /* storage unavailable */ }
    await navLoad(current, true)
  }
  let libsSeq = 0
  async function loadLibs() {
    const seq = ++libsSeq
    try {
      const l = await api.libraries()
      if (seq === libsSeq) libs = l
    } catch { /* keep the current list */ }
  }
  let libsTimer: ReturnType<typeof setTimeout> | undefined
  function scheduleLibs() {
    clearTimeout(libsTimer)
    libsTimer = setTimeout(loadLibs, 300)
  }
  // The library editor: lib null = add.
  let editing = $state<{ lib: Library | null } | null>(null)
  async function libSaved(l: Library, created: boolean) {
    await loadLibs()
    if (created) go('lib:' + l.id)
    else if (libraryId(current) === l.id) scheduleRefresh() // its folders may have changed
  }
  async function libDeleted(id: number) {
    await loadLibs()
    if (libraryId(current) === id) await go(HOME, null, true) // not a click: no new history entry
  }
  function reorderLibs(ids: number[]) {
    const byId = new Map(libs.map((l) => [l.id, l]))
    libs = ids.flatMap((id) => byId.get(id) ?? [])
    api.reorderLibraries(ids).catch(() => {
      toast = tx('Could not re-order libraries')
      loadLibs()
    })
  }
  const offlineToast = (location: string) => (toast = offlineMessage(location))
  function isOffline(e: unknown): e is ApiError {
    return e instanceof ApiError && e.status === 409 && e.message === 'offline'
  }

  function sync() {
    current = nav.current
    canBack = nav.canBack
    canForward = nav.canForward
  }

  // A location is a folder path or 'lib:<id>' (a library, in its per-library view).
  // 'home' has no listing; a folder page ('item:<path>') loads its page data instead.
  type Listing = { entries: Entry[]; lib: Library | null; view: LibraryView; folder?: FolderData; series?: string; truncated?: boolean }
  async function fetchListing(path: string): Promise<Listing> {
    const l = await fetchPage(path)
    const f = l.folder
    await sfw.know(f ? [f.entry, ...f.tracks, ...(f.folders ?? [])] : l.entries, [folderOf(path)].filter(Boolean))
    return l
  }
  async function fetchPage(path: string): Promise<Listing> {
    if (loadsItself(path)) return { entries: [], lib: null, view: 'items' }
    if (isFavorites(path)) return { entries: (await api.favorites()).entries, lib: null, view: 'items' }
    if (isItemPage(path)) {
      const folder = await api.folder(folderOf(path))
      // The poster is a tile URL, which (like item tiles) needs a size.
      if (folder.poster && /^\/api\/(thumb|art)\//.test(folder.poster) && !/[?&]v=/.test(folder.poster)) {
        folder.poster += (folder.poster.includes('?') ? '&' : '?') + 'v=512'
      }
      return { entries: [], lib: null, view: 'items', folder, series: folder.series }
    }
    if (isBelow(path)) {
      const r = await filesApi.below(folderOf(path))
      return { entries: r.entries, truncated: r.truncated, lib: null, view: 'items' }
    }
    const id = libraryId(path)
    if (id === null) {
      const l = await api.ls(path)
      return { entries: l.entries, lib: null, view: 'items', series: l.series }
    }
    const view = readLibView(id)
    const known = libs.find((l) => l.id === id)
    const s = known ? defaultSort(known.type) : undefined
    const r = await api.library(id, view, s?.sort, s?.order)
    return { entries: r.entries, lib: r.library, view }
  }
  function apply(l: Listing) {
    entries = l.entries
    currentLib = l.lib
    libView = l.view
    folderData = l.folder ?? null
    folderSeries = l.series ?? ''
    truncated = !!l.truncated
  }
  const listing = (): Listing => ({ entries, lib: currentLib, view: libView, folder: folderData ?? undefined, series: folderSeries || undefined, truncated })
  // Only the latest load's result is applied: 'ok', 'fail' or 'stale' (superseded).
  // A folder on an offline drive keeps the previous listing and says so in a toast.
  let loadSeq = 0
  // A page seen before shows at once and is checked right after (recheck); one whose button is
  // just being pressed is already on its way (ahead).
  const pages = new Kept<Listing>()
  const coming = new Map<string, Promise<Listing>>()
  let fromMemory = false // the open page is as it was last seen, not checked yet
  let goneAt = '' // the open page, once it turned out to be no longer there
  let recheckError = false // the message shown is recheck's
  let recheckTimer: ReturnType<typeof setTimeout> | undefined
  function ahead(path: string) {
    if (path === current || pages.get(path) || coming.has(path) || loadsItself(path)) return
    const p = fetchListing(path)
    coming.set(path, p)
    p.then((l) => { if (l.folder?.poster) new Image().src = l.folder.poster }, () => coming.delete(path))
    setTimeout(() => { if (coming.get(path) === p) coming.delete(path) }, 3000) // pressed, but not opened
  }
  function pressed(e: PointerEvent) {
    const t = e.target as Element
    const el = e.button === 0 && t.closest?.<HTMLElement>('[data-go]')
    if (!el) return
    const button = t.closest('button')
    if (button && button !== el && el.contains(button)) return // one with a job of its own
    if (el.dataset.go) ahead(el.dataset.go)
  }
  function recheck(path: string) {
    clearTimeout(recheckTimer)
    // After the page has arrived: filling it anew would hold the movement up.
    recheckTimer = setTimeout(() => { if (path === current) void refresh(true) }, 500)
  }
  async function load(path: string, fresh = false): Promise<'ok' | 'fail' | 'stale'> {
    const seq = ++loadSeq
    clearTimeout(recheckTimer)
    const kept = fresh ? undefined : pages.get(path)
    if (kept) {
      apply(kept)
      entriesFor = path
      pathError = goneAt = ''
      fromMemory = true
      recheck(path)
      return 'ok'
    }
    try {
      const early = fresh ? undefined : coming.get(path)
      const l = await (early ?? fetchListing(path))
      coming.delete(path)
      if (seq !== loadSeq) return 'stale'
      apply(l)
      entriesFor = path
      pathError = goneAt = ''
      fromMemory = false
      if (early) recheck(path)
      return 'ok'
    } catch (e) {
      if (seq !== loadSeq) return 'stale'
      if (isOffline(e)) offlineToast(e.volume || path.split('/')[0])
      else { pathError = (e as Error).message; recheckError = false }
      if (current) recheck(current) // the page we stay on may have been waiting for its own
      return 'fail'
    }
  }
  // Background refresh of the open folder after a server "dir" event. It is not a navigation: it
  // never bumps loadSeq (so it cannot supersede a pending user navigation), is skipped while one is
  // loading (and tried again after it), is dropped if a navigation started or the folder changed
  // meanwhile, and stays silent on errors. Bursts are debounced.
  let navLoads = 0
  let refreshSeq = 0
  let refreshTimer: ReturnType<typeof setTimeout> | undefined
  let belowTimer: ReturnType<typeof setTimeout> | undefined
  function scheduleRefresh() {
    clearTimeout(refreshTimer)
    refreshTimer = setTimeout(refresh, 300)
  }
  // told: the user just came here and what they see is from memory, so a failure is said.
  async function refresh(told = false): Promise<boolean> {
    const path = current
    if (!path || loadsItself(path)) return false
    if (navLoads > 0) { scheduleRefresh(); return false } // the navigation may fail and leave this folder
    const nav0 = loadSeq
    const seq = ++refreshSeq
    try {
      const l = await fetchListing(path)
      if (seq !== refreshSeq || nav0 !== loadSeq || navLoads > 0 || path !== current) return false
      fromMemory = false
      goneAt = ''
      if (recheckError) { pathError = ''; recheckError = false }
      // The same again (nearly always): nothing to draw anew.
      if (JSON.stringify(l) !== JSON.stringify(listing())) { apply(l); sfw.refresh() }
      // The details panel shows its own copy of an entry.
      const shownPath = previewEntry?.path
      const fresh = shownPath ? [...l.entries, ...(l.folder?.tracks ?? []), ...(l.folder?.folders ?? [])].find((e) => e.path === shownPath) : undefined
      if (fresh) previewEntry = fresh
      return true
    } catch (e) { // otherwise keep the current listing
      if (!told || path !== current || nav0 !== loadSeq) return false
      pages.drop(path)
      if (isOffline(e)) offlineToast(e.volume || path.split('/')[0])
      else if (e instanceof ApiError) {
        pathError = e.message
        recheckError = true
        if (e.status === 404) { goneAt = path; apply({ entries: [], lib: currentLib, view: libView }) }
      }
      return false
    }
  }
  async function navLoad(path: string, fresh = false) {
    navLoads++
    try { return await load(path, fresh) } finally { navLoads-- }
  }
  // Navigation commits to history, hash and tree only after a successful load. It reports whether
  // the location is now `path`; hl is a track for the folder page to point out.
  // replace: the browser already made the entry (a hash typed into the address bar).
  // A search closes only once the new location is here: closed any sooner, the page behind it
  // would show up while loading, and stay if the load fails.
  // how: the tab it is opened in, and the side the page comes from.
  async function go(path: string, hl: string | null = null, replace = false, how: { tab: Tab; side: number } | null = null): Promise<boolean> {
    if (path === current) {
      if (navLoads > 0) {
        if (pendingPop) history.go(nav.index - pendingPop.me)
        callOff()
      }
      clearSearch(true)
      if (how) tab = how.tab
      if (how?.side) void tick().then(() => turnPage(pageOf(), 14 * how.side))
      highlight = hl
      return true
    }
    const prev = current
    const edits = searchEdits
    remember()
    const from = seen(path, prev)
    if ((await navLoad(path)) !== 'ok') return false
    settlePop()
    nav.go(path)
    highlight = hl
    commit(replace ? 'replace' : 'push', edits, how?.tab ?? null)
    arrive(prev)
    if (how || !isItemPage(path)) void backToPlace()
    if (!how) void pageTurned(from, false)
    else if (how.side) void tick().then(() => turnPage(pageOf(), 14 * how.side))
    return true
  }
  async function move(target: string | null, apply: () => void) {
    if (target === null) return
    const prev = current
    const edits = searchEdits
    remember()
    const from = seen(target, prev)
    if ((await navLoad(target)) !== 'ok') return
    settlePop()
    apply()
    highlight = null
    commit('push', edits)
    arrive(prev)
    void backToPlace()
    void pageTurned(from, true) // only used to go up
  }
  // Every app location is its own browser history entry, so the mouse's back/forward buttons,
  // the browser's buttons and a phone's back gesture all step through folders, not out of the app.
  type HistState = { me: number; loc: string; tab?: Tab }
  const histState = (): HistState => ({ me: nav.index, loc: nav.current, tab })
  function commit(mode: 'push' | 'replace' | 'none', edits: number, into: unknown = null) {
    const from = activeTab
    if (edits === searchEdits) clearSearch(true)
    // Going somewhere else leaves the player view (audio keeps playing in the bar).
    if (player.viewOpen) player.closeView()
    sync()
    tab = isTab(into) ? into : tabOf(current, from)
    tabLoc[tab] = current
    if (isItemPage(current)) tracksSeen.add(folderOf(current))
    else tracksSeen.delete(current)
    const h = toHash(nav.current)
    if (mode === 'push') history.pushState(histState(), '', h)
    else if (mode === 'replace') history.replaceState(histState(), '', h)
  }
  // A phone without anything behind the page goes to where the tab starts.
  const back = () => { if (nav.canBack) history.back(); else if (narrow) void pickTab(activeTab) }
  const forward = () => { if (nav.canForward) history.forward() }
  // Up from a tracks page goes to the folder above as a tracks page when that is how it was last seen.
  const tracksSeen = new Set<string>()
  function up() {
    const p = nav.peekUp()
    if (p !== null && isItemPage(current) && tracksSeen.has(p)) go(itemLoc(p))
    else move(p, () => nav.up())
  }

  // The browser moved to one of our entries. Back first closes what covers the folder on a phone
  // (player view, side panels), then the search; a location that fails to load puts the browser back
  // where it was.
  // A browser step whose load is still running. A folder opened meanwhile builds on the entry the
  // browser is now at, so the app's list catches up with it first.
  let pendingPop: HistState | null = null
  function settlePop() {
    if (pendingPop) nav.jump(pendingPop.me, pendingPop.loc)
    pendingPop = null
  }
  // callOff: the user changed their mind about a location that is still loading. What else was
  // being fetched for this one is dropped with it, so ask again.
  function callOff() {
    loadSeq++
    pendingPop = null
    // An address typed in for it has its own entry by now.
    if (typeof (history.state as HistState | null)?.me !== 'number') history.replaceState(histState(), '', toHash(current))
    scheduleRefresh()
  }
  let navReady = false
  // The Android app's Back asks here first, so it also works with no history behind the page.
  window.meBack = () => {
    const dialog = [...document.querySelectorAll<HTMLDialogElement>('dialog[open]')].pop() // the one on top
    if (player.fullscreen && player.locked) { player.lockAsked++; return true } // only shows the unlock button
    if (dialog) { if (dialog.dispatchEvent(new Event('cancel', { cancelable: true }))) dialog.close() } // like Escape
    else if (player.menuOpen) player.menuOpen = false
    else if (player.fullscreen) player.exitFullscreen()
    else if (player.viewOpen) player.closeView()
    else if (narrow && previewOpen) previewOpen = false
    else if (searching) {
      clearSearch(true)
      if (!pendingPop) callOff()
    } else return false
    return true
  }
  async function onPop(e: PopStateEvent) {
    const s = e.state as HistState | null
    if (!navReady) return // still starting up; the start location comes from the URL
    if (!s || typeof s.me !== 'number' || typeof s.loc !== 'string') return // a typed hash: onHash
    // Putting the browser back lands on the current entry again, which is ignored here.
    const delta = s.me - nav.index
    if (delta === 0) {
      if (pendingPop) callOff() // back again before the other location had loaded
      return
    }
    const undo = () => history.go(-delta)
    const panel = narrow && previewOpen
    if (delta < 0 && (player.mini || player.fullscreen || player.viewOpen || panel || searching)) {
      if (player.mini) player.mini = false
      else if (player.fullscreen) player.exitFullscreen()
      else if (player.viewOpen) player.closeView()
      else if (panel) previewOpen = false
      else {
        clearSearch(true)
        callOff()
      }
      undo()
      return
    }
    const prev = current
    const edits = searchEdits
    remember()
    pendingPop = s
    const from = seen(s.loc, prev)
    const r = await navLoad(s.loc)
    if (r === 'stale') return
    if (pendingPop === s) pendingPop = null
    if (r !== 'ok') { undo(); return }
    nav.jump(s.me, s.loc)
    highlight = null
    commit('none', edits, s.tab)
    arrive(prev)
    void backToPlace()
    void pageTurned(from, delta < 0)
  }
  // From a library: go to the entry's real folder and select it there.
  async function openLocation(e: Entry) {
    const p = parentOf(e.path)
    if (p === null) return
    await go(p)
    if (current === p) selectReq = { path: e.path, seq: (selectReq?.seq ?? 0) + 1 }
  }

  function onKey(e: KeyboardEvent) {
    if (keysBlocked(e)) return
    const t = e.target as HTMLElement | null
    const typing = !!t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable)
    if (e.altKey && e.key === 'ArrowLeft') { e.preventDefault(); back() }
    else if (e.altKey && e.key === 'ArrowRight') { e.preventDefault(); forward() }
    else if (e.altKey && e.key === 'ArrowUp') { e.preventDefault(); up() }
    else if (e.key === 'Backspace' && !typing && !e.altKey && !e.ctrlKey && !e.metaKey) { e.preventDefault(); up() }
  }

  function startDrag(e: PointerEvent) {
    const el = e.currentTarget as HTMLElement
    el.setPointerCapture(e.pointerId)
    const move = (ev: PointerEvent) => { treeWidth = Math.min(480, Math.max(180, ev.clientX)) }
    const done = () => {
      el.removeEventListener('pointermove', move)
      el.removeEventListener('pointerup', done)
      try { localStorage.setItem('me.treeWidth', String(treeWidth)) } catch { /* ignore */ }
    }
    el.addEventListener('pointermove', move)
    el.addEventListener('pointerup', done)
  }
  function splitKey(e: KeyboardEvent) {
    const d = e.key === 'ArrowLeft' ? -16 : e.key === 'ArrowRight' ? 16 : 0
    if (!d) return
    treeWidth = Math.min(480, Math.max(180, treeWidth + d))
    try { localStorage.setItem('me.treeWidth', String(treeWidth)) } catch { /* ignore */ }
  }

  onMount(() => player.startNative())
  // In fullscreen the phone's Back and Home come and go with the controls, which keep clear of them.
  let room = $state({ left: 0, right: 0, bottom: 0 })
  $effect(() => {
    if (!native?.controls || !player.fullscreen) return
    native.controls(!player.controlsHidden)
    untrack(measureRoom)
  })
  function measureRoom() {
    if (!native?.buttonRoom || !player.fullscreen) return
    try { room = { left: 0, right: 0, bottom: 0, ...JSON.parse(native.buttonRoom()) } } catch { /* as before */ }
  }
  onMount(() => void tagWords.load())
  onMount(() => () => { if (player.fullscreen) player.exitFullscreen() }) // signed out: the login page is not a full screen
  onMount(() => watchActivity(api.active))
  onMount(() => () => { clearTimeout(recheckTimer); keptLists.clear() })
  onMount(() => {
    let closeEvents = () => {}
    let alive = true
    api.settings().then((s) => {
      if (!alive) return
      if (s.view === 'grid' || s.view === 'details') view = s.view
      settings = { ...settings, hoverSound: !!s.hoverSound, hoverDelayMs: s.hoverDelayMs ?? 300, hoverVolume: s.hoverVolume ?? 0.6 }
      if (isTagLang(s.tagLang) && s.tagLang !== tagWords.lang) tagWords.set(s.tagLang)
      if (s.tileSize >= 96 && s.tileSize <= 384) tileSize = s.tileSize
    }).catch(() => {})
    ;(async () => {
      const libsLoaded = loadLibs() // known before a library start location loads (its default sort)
      try { const all = await api.roots(); roots = all.map((r) => r.name); realPath.roots = all } catch { /* 401 handled by App */ }
      await libsLoaded
      if (!alive) return
      let start = fromHash(location.hash) || HOME
      if ((await load(start)) !== 'ok') {
        if (!alive) return
        pathError = ''
        start = HOME
        await load(start)
      }
      if (!alive) return
      nav = createNav(start)
      // After a reload the browser still has the earlier entries; carry on from the same spot.
      const hs = history.state as HistState | null
      // (Even when the saved place failed to load and this is home instead: the earlier entries stay.)
      if (hs && typeof hs.me === 'number' && hs.me >= 0) nav.jump(hs.me, start)
      sync()
      tab = isTab(hs?.tab) ? hs.tab : tabOf(start, 'drives')
      tabLoc[tab] = start
      history.replaceState(histState(), '', toHash(start))
      navReady = true
      if (!alive) return
      closeEvents = api.events((type, data) => {
        if (type === 'dir' || type === 'volume' || type === 'library') coming.clear()
        if (type === 'dir') {
          lengths.forget()
          if (typeof data === 'string') invalidateMains(data)
          const hit = isLibrary(current)
            ? typeof data === 'string' && currentLib !== null && affectsLibrary(data, currentLib)
            : affectsListing(data, current) || (!!folderData?.tree && typeof data === 'string' && data.startsWith(folderOf(current) + '/'))
          if (hit && isBelow(current)) belowTimer ??= setTimeout(() => { belowTimer = undefined; scheduleRefresh() }, 15_000) // a long list: not at every sign of life
          else if (hit) scheduleRefresh()
        } else if (type === 'covers') { // chosen here or by somebody else
          pages.clear()
          keptLists.clear()
          coming.clear()
          scheduleRefresh()
        } else if (type === 'volume' || type === 'library') {
          pages.clear() // a drive came or went
          scheduleLibs()
          const vol = type === 'volume' && data && typeof data.root === 'string' ? data : null
          // A library, or a folder on the volume that changed (its root, or under its label).
          if (isLibrary(current) || (vol && inVolume(current, vol.root, vol.rel ?? ''))) scheduleRefresh()
          if (vol) volumeSignal = { root: vol.root, seq: (volumeSignal?.seq ?? 0) + 1 }
        } else if (type === 'thumb' && data && typeof data.id === 'number') tracker.ready(data.id, String(data.v))
      })
    })()
    // Only a hash typed into the address bar (an entry without our state) is handled here;
    // back/forward between our entries also fire hashchange but belong to onPop.
    const onHash = () => {
      const s = history.state as HistState | null
      if (s && typeof s.me === 'number') return
      const p = fromHash(location.hash)
      if (p && p !== current) go(p, null, true)
    }
    window.addEventListener('hashchange', onHash)
    window.addEventListener('popstate', onPop)
    const mq = window.matchMedia('(max-width: 767px)')
    const onMq = () => (narrow = mq.matches)
    onMq()
    mq.addEventListener('change', onMq)
    return () => { alive = false; clearTimeout(sizeTimer); clearTimeout(refreshTimer); clearTimeout(belowTimer); clearTimeout(libsTimer); flushSettings(); closeEvents(); window.removeEventListener('hashchange', onHash); window.removeEventListener('popstate', onPop); mq.removeEventListener('change', onMq) }
  })
</script>

<svelte:window onkeydown={onKey} onresize={measureRoom} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="app" class:inapp={!!native && !player.fullscreen} class:fs={player.fullscreen} class:hidectl={player.controlsHidden}
  style:--room-l="{room.left}px" style:--room-r="{room.right}px" style:--room-b="{room.bottom}px"
  onpointerdowncapture={pressed}
  onpointermove={(e) => { if (player.fullscreen && e.pointerType === 'mouse') player.poke() }}>
  <Toolbar bind:this={toolbar} path={current} bind:error={pathError} {libName} libView={isLibrary(current) && !searching ? libView : null} onLibView={setLibView} canBack={canBack || (narrow && !atStart)} {canForward} start={atStart} listing={showsFiles} canUp={parentOf(current) !== null}
    onBack={back} onForward={forward} onUp={up} onGo={(p) => go(p)} {view} {tileSize} onView={setView} onSize={setSize}
    hoverSound={settings.hoverSound} onToggleSound={toggleSound} onSettings={() => (settingsOpen = true)}
    search={searchQ} onSearch={(q) => { searchQ = q; searchEdits++ }} onSearchClear={() => (filtersOpen ? (searchQ = '') : clearSearch())}
    filtersOpen={searching} onFilters={() => { if (searching) clearSearch(true); else openSearch() }}
    onTogglePreview={() => (previewOpen = !previewOpen)} />
  <div class="body" style="--tree-w:{treeWidth}px">
    <aside class="tree" aria-label={tx('Folders')}>
      {#if !narrow}<Tabs tab={activeTab} onPick={pickTab} />{/if}
      <Libraries {libs} {current} {isAdmin} onGo={(l) => go(l)} onEdit={(l) => (editing = { lib: l })} onReorder={reorderLibs} />
      <div class="section">{tx('Folders & drives')}</div>
      <Tree {current} onGo={(p) => go(p)} onOffline={offlineToast} volume={volumeSignal} {hideOffline} />
      {#if isAdmin}<button class="navbtn tidy" onclick={() => (files.page = 'deleted')}><Icon name="trash" size={17} />{tx('Clean up')}</button>
        <button class="navbtn" aria-current={current === LOG ? 'page' : undefined} onclick={() => go(LOG)}><Icon name="list" size={17} />{tx('What happened')}</button>{/if}
    </aside>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div class="split" role="separator" aria-orientation="vertical" aria-label={tx('Resize folder pane')}
      aria-valuenow={treeWidth} aria-valuemin="180" aria-valuemax="480" tabindex="0"
      onpointerdown={startDrag} onkeydown={splitKey}></div>
    <main bind:this={main} use:swipe={swiping}>
      {#if searching}
        <div class="col">
          {#if searchQ.trim()}
            <div class="for"><Segmented label={tx('Search in')} options={[{ v: 'titles', label: msg('Titles') }, { v: 'lines', label: msg('Lines') }]} value={searchFor} onPick={(v) => (searchFor = v)} /></div>
          {/if}
          {#if inLines}
            <LineResults q={searchQ} folder={filters.here ? hereFolder : ''} onPlay={(e, ms, track) => void player.playAt(e, ms, track, { folder: '', title: tx('Search results') })} />
          {:else}
          <SearchBar q={searchQ} {filters} here={hereFolder} count={results.length} {total} loading={searchLoading} error={searchErr}
            onChange={setFilters} onSearch={(q, f) => { searchQ = q; setFilters(f) }} onClose={clearSearch} />
          <div class="grow">
            <Browser bind:this={searchBrowser} select={searchPlace} path="search" flat entries={shownResults} left={leftOut} onSort={(s) => (searchSort = s)} {view} {tileSize} {settings} emptyText={searchLoading || !searchActive(searchQ, filters) ? '' : results.length ? tx('Everything found is hidden by “Hide watched”.') : tx('Nothing matches.')}
              onNavigate={go} onOpenFolder={openFolder} onPlay={playFile} onOpenImage={openImage} onPreview={showEntry}
              onSelectionChange={selectionChanged} onOffline={(e) => offlineToast(e.location || e.path.split('/')[0])}
              onOpenLocation={openLocation} onTags={(e) => (tagFor = e)} onMark={mark} toggles={[watchedToggle]} />
          </div>
          {/if}
        </div>
      {:else if isHome(current) || current === ASK || surpriseIn(current) !== null}
        {#key blockedTags.changed}<Home {libs} asking={current === ASK} surprise={surpriseIn(current)} onPlaySurprise={playSurprise} onAsked={closeAsk} onPlay={playWork} onOpen={openContinue} onWork={openWork} onGo={go} onOffline={offlineToast} />{/key}
      {:else if current === TRENDING}
        <TrendingPage onOpen={openWork} />
      {:else if current === STATS}
        <StatsPage onOpen={openWork} onTerm={showTerm} />
      {:else if current === LOG}
        <LogPage onGo={(p) => void go(p)} />
      {:else if current === DRIVES}
        <DrivesPage {libs} {isAdmin} {view} {hideOffline} signal={volumeSignal?.seq ?? 0} onGo={go} onOffline={offlineToast} onEdit={(l) => (editing = { lib: l })} onReorder={reorderLibs} onCleanUp={() => (files.page = 'deleted')} />
      {:else if isListPage(current)}
        <div class="col">
          {#if playlistId(current) === null}<ListTabs loc={current} onGo={go} />{/if}
          <div class="grow">{#if current === BOOKMARKS}<BookmarksPage onOffline={offlineToast} />{:else}<ListPage bind:this={listPage} loc={current} onGo={go} onOffline={offlineToast} onToast={(m) => (toast = m)} onRule={smartSearch} />{/if}</div>
        </div>
      {:else if showsSeries}
        {#key current}
        <SeriesPage at={seriesId(current) !== null ? current : folderOf(current)} onPlay={playSeries} onOpen={(e) => (e.offline ? offlineToast(e.path.split('/')[0]) : void go(itemLoc(e.path)))} onTerm={showTerm}
          onFolders={(p) => showAs(p, false)} onRest={lookInside} onDeleted={() => go(FAVORITES)} />
        {/key}
      {:else if isItemPage(current) && folderData}
        <!-- A page of its own for each folder: going from one work to another starts at the top. -->
        {#key folderData.entry.path}
        <FolderPage data={folderData} {highlight} onSurprise={() => go(surpriseLoc(folderData!.entry.path))} onPlay={playFolder} onBrowse={() => go(folderOf(current))}
          onOpenFolder={(e) => (e.offline ? offlineToast(e.path.split('/')[0]) : openFolder(e))} onMark={mark} {hideWatched} onHideWatched={toggleHideWatched} onTerm={showTerm} onWork={workChanged} onOpenWork={openWork} />
        {/key}
      {:else}
        <div class="col">
        {#if isFavorites(current)}<ListTabs loc={current} onGo={go} />{/if}
        {#if isFavorites(current)}<SeriesCards parent={null} onGo={go} bind:count={favSeries} />{:else if !isLibrary(current)}<SeriesCards parent={current} onGo={go} />{/if}
        <div class="grow">
        {#if favEmpty}
          <Empty icon="heart"><p>{tx('No favourites yet. Use the heart on a file or folder to add it.')}</p></Empty>
        {:else}
        <Browser bind:this={browser} path={current} flat={isFavorites(current) || isBelow(current)} entries={shownEntries} {view} {tileSize} {settings} initialSort={libSort} select={selectReq}
          capped={truncated && isBelow(current)} onSurprise={hereFolder ? () => go(surpriseLoc(hereFolder)) : null} onMark={mark} toggles={[...(hereFolder ? [belowToggle] : []), ...((folderSeries === 'off' && files.allowed) || foldersFor === current ? [...toggles, { label: tx('Show as series'), on: false, title: tx('Show this folder as a series'), onToggle: () => { if (foldersFor) foldersFor = ''; else void showAs(current, true) } }] : toggles)]} onTracks={hasTracks ? () => go(itemLoc(current)) : null}
          emptyText={entries.length ? tx('Everything here is hidden by the filters above.') : isFavorites(current) ? tx('No favourites yet. Use the heart on a file or folder to add it.') : tx('This folder is empty')}
          onNavigate={go} onOpenFolder={openFolder} onPlay={playFile} onOpenImage={openImage} onPreview={showEntry} onSelectionChange={selectionChanged}
          onOffline={(e) => offlineToast(e.location || e.path.split('/')[0])} onOpenLocation={openLocation} onTags={(e) => (tagFor = e)} />
        {/if}
        </div>
        </div>
      {/if}
      {#if player.active}<PlayerStage visible={player.viewOpen} onMark={mark} />{/if}
    </main>
    <aside class="preview" class:shut={paneShut && !player.viewOpen} class:open={previewOpen} class:spare={!searching && !player.viewOpen && (loadsItself(current) || isItemPage(current) || showsSeries || favEmpty)} aria-label={player.viewOpen ? tx('Playlist') : tx('Preview')}>
      {#if !player.viewOpen}
        <button class="iconbtn paneb" aria-label={paneShut ? tx('Show the details pane') : tx('Hide the details pane')} title={paneShut ? tx('Show details') : tx('Hide details')} aria-expanded={!paneShut} onclick={() => setPane(!paneShut)}><Icon name={paneShut ? 'left' : 'chevron'} /></button>
      {/if}
      {#if player.viewOpen}
        <Playlist />
      {:else}
        <PreviewPane entry={shown} selection={selected} onPlay={previewPlay} onTagsChanged={tagsChanged} onMark={mark} onTerm={showTerm} onWork={workChanged} />
      {/if}
    </aside>
    {#if toast}<Toast message={toast} onDone={() => (toast = '')} />{/if}
  </div>
  <PlayerBar />
  {#if player.mini && player.active}<MiniPlayer onMark={mark} {toast} onToastDone={() => (toast = '')} />{/if}
  {#if narrow && !player.viewOpen && !player.fullscreen}<Tabs bottom tab={activeTab} onPick={pickTab} />{/if}
  {#if settingsOpen}
    <SettingsDialog {onLogout} onStats={() => go(STATS)} onLog={isAdmin ? () => go(LOG) : undefined} {settings} {hideOffline} onChange={changeSettings} onHideOffline={setHideOffline} onClose={() => { settingsOpen = false; flushSettings() }} />
  {/if}
  {#if editing}
    <LibraryEditor lib={editing.lib} onSaved={libSaved} onDeleted={libDeleted} onClose={() => (editing = null)} />
  {/if}
  {#if docs.open}<DocViewer />{/if}
  {#if zip.asked}<ZipDialog />{/if}
  {#if viewer}
    <ImageViewer images={viewer.images} startId={viewer.startId} onClose={() => (viewer = null)} />
  {/if}
  {#if tagFor}
    <TagDialog entry={tagFor} onChanged={tagsChanged} onClose={() => (tagFor = null)} />
  {/if}
  {#if actions.addTo}
    <PlaylistDialog entries={actions.addTo} onDone={(m) => { toast = m; listPage?.reload() }} onClose={() => (actions.addTo = null)} />
  {/if}
  {#if actions.series}
    {#key actions.series}<SeriesDialog ask={actions.series} onDone={(m) => { toast = m; actions.seriesChanged++ }} onClose={() => (actions.series = null)} />{/key}
  {/if}
  <FileActions />
  <Uploads path={searching || current.startsWith(':') || isLibrary(current) || isBelow(current) ? '' : folderOf(current)} onGo={(p) => go(p)} onUploaded={(dir) => { if (folderOf(current) === dir) scheduleRefresh() }} />
  {#if actions.cover}
    {#key actions.cover}<CoverDialog {...actions.cover} onChanged={coversChanged} onToast={(m) => (toast = m)} onClose={() => (actions.cover = null)} />{/key}
  {/if}
  {#if previewOpen}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="backdrop" onclick={() => (previewOpen = false)}></div>
  {/if}
</div>

<FloatingLyrics />

<style>
  .app { --safe-left: env(safe-area-inset-left); --safe-right: env(safe-area-inset-right); --safe-bottom: env(safe-area-inset-bottom); }
  /* The Android app keeps clear of the camera and the system bars itself; after a turn its web view reports old values. */
  .app.inapp { --safe-left: 0px; --safe-right: 0px; --safe-bottom: 0px; }
  /* dvh: on phones the bar stays above the browser's own toolbar instead of under it. */
  .app { height: 100%; height: 100dvh; display: flex; flex-direction: column; background: var(--bg); }
  /* Clipped so the off-screen side panels on phones never widen or lengthen the page. */
  /* clip (not just hidden) so scrollIntoView inside a closed panel can't slide the page sideways either. */
  .body { flex: 1; min-height: 0; display: flex; position: relative; overflow: hidden; overflow: clip; }
  .tree { width: var(--tree-w); flex: none; overflow: auto; padding: 6px 6px 16px 10px; }
  .navbtn {
    width: 100%; display: flex; align-items: center; gap: 10px; padding: 8px 10px; text-align: left;
    background: transparent; border: 0; border-radius: var(--radius-sm); font-weight: 500; color: var(--muted);
  }
  .navbtn:hover { background: var(--hover); color: var(--text); }
  .tidy { margin-top: 18px; }
  .section { padding: 18px 10px 6px; font-size: 12px; font-weight: 500; color: var(--faint); }
  .split { width: 7px; flex: none; cursor: col-resize; background: transparent; background-clip: content-box; border: 2px solid transparent; border-width: 40px 2px; border-radius: 8px; }
  .split:hover, .split:focus-visible { background-color: var(--accent); }
  main { flex: 1; min-width: 0; overflow: hidden; background: var(--surface-2); position: relative; border-radius: var(--radius-lg); box-shadow: inset 0 0 0 1px var(--border); }
  /* The hairline lies over whatever fills the panel. */
  main::after { content: ''; position: absolute; inset: 0; z-index: 31; border-radius: inherit; box-shadow: inset 0 0 0 1px var(--border); pointer-events: none; }
  .app.fs main { border-radius: 0; box-shadow: none; }
  .app.fs main::after { display: none; }
  .col { position: relative; overflow: clip; height: 100%; display: flex; flex-direction: column; min-height: 0; }
  .grow { flex: 1; min-height: 0; order: 1; } /* on phones the filters lie below it */
  .for { flex: none; display: flex; flex-direction: column; padding: 10px 12px 2px; }
  main > :global(.still) { position: absolute; inset: 0; background: var(--bg); }
  @media (max-width: 767px), (max-height: 520px) { .grow :global(.status) { display: none; } } /* the search says how many above */
  @media (max-height: 520px) { .grow :global(.sortbar) { display: none; } }
  /* The right panel keeps its width whatever is (or is not) selected, so the layout never jumps. */
  .preview { width: 300px; flex: none; overflow: hidden; }
  /* Pages where nothing can be selected use the whole width. */
  @media (min-width: 768px) { .preview.spare { width: 12px; visibility: hidden; } }
  .paneb { position: absolute; top: 6px; right: 6px; z-index: 2; width: 32px; height: 32px; color: var(--muted); }
  @media (min-width: 768px) {
    .preview { position: relative; }
    .preview.shut:not(.spare) { width: 44px; }
    .preview.shut:not(.spare) > :global(:not(.paneb)) { display: none; }
    /* Without the player bar the panel keeps the gap it has at its sides. */
    .app:not(.fs):has(> :global(footer.bar.idle)) main { margin-bottom: 12px; }
  }
  @media (max-width: 767px) { .paneb { display: none; } }
  .preview { user-select: text; -webkit-user-select: text; }
  .app.fs { position: fixed; inset: 0; z-index: 50; --safe-left: max(env(safe-area-inset-left), var(--room-l)); --safe-right: max(env(safe-area-inset-right), var(--room-r)); --safe-bottom: max(env(safe-area-inset-bottom), var(--room-b)); }
  .app.fs :global(.stage .top) { padding-left: max(8px, var(--safe-left)); padding-right: max(8px, var(--safe-right)); }
  /* Fullscreen: the bar floats over the bottom of the video on a dark fade and hides when idle. */
  .app.fs > :global(footer.bar) {
    position: absolute; left: 0; right: 0; bottom: 0; z-index: 60; padding-top: 28px;
    background: linear-gradient(180deg, transparent, rgba(0, 0, 0, 0.55) 35%, rgba(0, 0, 0, 0.85)); border-top: 0; color: #fff;
    --text: #fff; --bg: #000; --muted: rgba(255, 255, 255, 0.78); --faint: rgba(255, 255, 255, 0.6);
    --border: rgba(255, 255, 255, 0.22); --border-strong: rgba(255, 255, 255, 0.35); --surface-3: rgba(255, 255, 255, 0.14);
    --hover: rgba(255, 255, 255, 0.14); transition: opacity 0.25s var(--ease);
  }
  .app.fs :global(.stage .top) { transition: opacity 0.25s var(--ease); }
  .app.hidectl > :global(footer.bar), .app.hidectl :global(.stage .top) { opacity: 0; pointer-events: none; }
  .app.hidectl { cursor: none; }
  .app.fs:not(.hidectl) :global(.stage .cc) { bottom: max(var(--cc-pos), calc(var(--bar-h) + 36px)); }
  .app.fs :global(.toolbar), .app.fs .tree, .app.fs .split, .app.fs .preview { display: none; }
  .backdrop { display: none; }
  @media (min-width: 768px) and (max-width: 1100px) {
    .preview { width: 260px; }
  }
  @media (max-width: 767px) {
    .split { display: none; }
    main { border-radius: 0; box-shadow: none; background: var(--bg); }
    main::after { display: none; }
    .tree { display: none; } /* the tab Drives there */
    /* Over the tabs the player is a slim bar: what plays, play and close. The rest is in the player itself. */
    .app:has(> :global(nav.bottom)) > :global(footer.bar) { --safe-bottom: 0px; grid-template-columns: minmax(0, 1fr) auto auto; gap: 4px; padding: 7px 8px 7px 10px; }
    .app:has(> :global(nav.bottom)) > :global(footer.bar .th) { width: 46px; height: 46px; }
    .app:has(> :global(nav.bottom)) > :global(footer.bar .mid) { grid-column: 2; grid-row: 1; }
    .app:has(> :global(nav.bottom)) > :global(footer.bar :is(.seek, .buttons .iconbtn:not(.phone), .right > :not(.stopbtn))) { display: none; }
    .app:has(> :global(nav.bottom)) > :global(footer.bar .buttons) { width: auto; flex-direction: row; }
    .app:has(> :global(nav.bottom)) > :global(footer.bar .buttons)::before { display: none; }
    .app:has(> :global(nav.bottom)) > :global(footer.bar .stopbtn) { width: 40px; height: 44px; }
    /* The phone's keyboard needs the room. */
    @media (max-height: 520px) { .app:has(:global(input:focus)) > :global(nav.bottom) { display: none; } }
    .preview { background: var(--surface); }
    .preview {
      position: absolute; top: 0; bottom: 0; z-index: 40; transform: translateX(-100%);
      transition: transform 0.2s var(--ease), visibility 0s 0.2s; border-right: 1px solid var(--border); width: min(300px, 85vw);
      box-shadow: var(--shadow-lg); visibility: hidden;
    }
    .preview.open { visibility: visible; transition: transform 0.32s var(--ease-out); }
    .preview { left: auto; right: 0; transform: translateX(100%); border-left: 1px solid var(--border); }
    .preview.open { transform: none; }
    .app.fs:not(.hidectl) :global(.stage .cc) { bottom: max(var(--cc-pos), 168px); }
    .backdrop { display: block; position: absolute; inset: 0; z-index: 35; background: rgba(0, 0, 0, 0.6); animation: me-fade 0.25s var(--ease); }
  }
</style>
