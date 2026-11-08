<script lang="ts">
  import { onMount } from 'svelte'
  import { api, ApiError, type Entry, type Library, type LibraryView, type UserSettings } from '../lib/api'
  import { createNav, fromHash, toHash, parentOf, affectsListing, isLibrary, libraryId } from '../lib/nav'
  import { affectsLibrary, defaultSort, inVolume, libViewKey, offlineMessage, visibleEntries } from '../lib/library'
  import Toolbar from './Toolbar.svelte'
  import Libraries from './Libraries.svelte'
  import LibraryEditor from './LibraryEditor.svelte'
  import Tree from './Tree.svelte'
  import Browser from './Browser.svelte'
  import SettingsDialog from './SettingsDialog.svelte'
  import Toast from './Toast.svelte'
  import PreviewPane, { invalidateMains } from './PreviewPane.svelte'
  import ImageViewer from './ImageViewer.svelte'
  import { keysBlocked } from '../lib/overlay'
  import { tracker } from '../lib/thumbs'
  import { sound } from '../lib/sound'

  let { username, isAdmin = false, onLogout }: { username: string; isAdmin?: boolean; onLogout: () => void } = $props()

  let nav = createNav('')
  let current = $state('')
  let canBack = $state(false)
  let canForward = $state(false)
  let entries = $state<Entry[]>([])
  let pathError = $state('')
  let treeOpen = $state(false)
  let previewOpen = $state(false)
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
  let volumeSignal = $state<{ root: string; seq: number } | null>(null)
  let selectReq = $state<{ path: string; seq: number } | null>(null)
  const libName = $derived(libs.find((l) => l.id === libraryId(current))?.name ?? currentLib?.name ?? '')
  const libSort = $derived(isLibrary(current) && currentLib ? defaultSort(currentLib.type) : null)
  const shownEntries = $derived(visibleEntries(entries, hideOffline))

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
    if (sound.needsHint(settings)) {
      sound.markHintShown()
      toast = 'Click anywhere once to allow hover sound'
    }
  })
  let selected = $state<Entry[]>([])
  let autoplay = $state(0)
  let narrow = $state(false)
  let viewer = $state<{ images: Entry[]; startId: number } | null>(null)
  // An explicit preview request wins over the selection until the selection changes.
  const shown = $derived(previewEntry ?? (selected.length === 1 ? selected[0] : null))
  const paneActive = $derived(shown !== null || selected.length > 1)
  function showEntry(e: Entry) {
    previewEntry = e
    previewOpen = true
    treeOpen = false
  }
  function openItem(e: Entry) {
    showEntry(e)
    autoplay++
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
    await navLoad(current)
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
    if (libraryId(current) === id) await go(roots[0] ?? '')
  }
  function reorderLibs(ids: number[]) {
    const byId = new Map(libs.map((l) => [l.id, l]))
    libs = ids.flatMap((id) => byId.get(id) ?? [])
    api.reorderLibraries(ids).catch(() => {
      toast = 'Could not re-order libraries'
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
  type Listing = { entries: Entry[]; lib: Library | null; view: LibraryView }
  async function fetchListing(path: string): Promise<Listing> {
    const id = libraryId(path)
    if (id === null) return { entries: (await api.ls(path)).entries, lib: null, view: 'items' }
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
  }
  // Only the latest load's result is applied: 'ok', 'fail' or 'stale' (superseded).
  // A folder on an offline drive keeps the previous listing and says so in a toast.
  let loadSeq = 0
  async function load(path: string): Promise<'ok' | 'fail' | 'stale'> {
    const seq = ++loadSeq
    try {
      const l = await fetchListing(path)
      if (seq !== loadSeq) return 'stale'
      apply(l)
      pathError = ''
      return 'ok'
    } catch (e) {
      if (seq !== loadSeq) return 'stale'
      if (isOffline(e)) offlineToast(e.volume || path.split('/')[0])
      else pathError = (e as Error).message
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
  function scheduleRefresh() {
    clearTimeout(refreshTimer)
    refreshTimer = setTimeout(refresh, 300)
  }
  async function refresh() {
    const path = current
    if (!path) return
    if (navLoads > 0) { scheduleRefresh(); return } // the navigation may fail and leave this folder
    const nav0 = loadSeq
    const seq = ++refreshSeq
    try {
      const l = await fetchListing(path)
      if (seq !== refreshSeq || nav0 !== loadSeq || navLoads > 0 || path !== current) return
      apply(l)
    } catch { /* keep the current listing */ }
  }
  async function navLoad(path: string) {
    navLoads++
    try { return await load(path) } finally { navLoads-- }
  }
  // Navigation commits to history, hash and tree only after a successful load.
  async function go(path: string) {
    if (path === current) return
    if ((await navLoad(path)) !== 'ok') return
    nav.go(path)
    commit()
  }
  async function move(target: string | null, apply: () => void) {
    if (target === null) return
    if ((await navLoad(target)) !== 'ok') return
    apply()
    commit()
  }
  function commit() {
    sync()
    const h = toHash(nav.current)
    if (location.hash !== h) history.replaceState(null, '', h)
    treeOpen = false
  }
  const back = () => move(nav.peekBack(), () => nav.back())
  const forward = () => move(nav.peekForward(), () => nav.forward())
  const up = () => move(nav.peekUp(), () => nav.up())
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

  onMount(() => {
    let closeEvents = () => {}
    let alive = true
    api.settings().then((s) => {
      if (!alive) return
      if (s.view === 'grid' || s.view === 'details') view = s.view
      settings = { ...settings, hoverSound: !!s.hoverSound, hoverDelayMs: s.hoverDelayMs ?? 300, hoverVolume: s.hoverVolume ?? 0.6 }
      if (s.tileSize >= 96 && s.tileSize <= 384) tileSize = s.tileSize
    }).catch(() => {})
    ;(async () => {
      const libsLoaded = loadLibs() // known before a library start location loads (its default sort)
      try { roots = (await api.roots()).map((r) => r.name) } catch { /* 401 handled by App */ }
      await libsLoaded
      if (!alive) return
      let start = fromHash(location.hash)
      if (!start || (await load(start)) !== 'ok') {
        if (!alive) return
        if (start) pathError = ''
        start = roots[0] ?? ''
        await load(start)
      }
      if (!alive) return
      nav = createNav(start)
      sync()
      history.replaceState(null, '', toHash(start))
      if (!alive) return
      closeEvents = api.events((type, data) => {
        if (type === 'dir') {
          if (typeof data === 'string') invalidateMains(data)
          const hit = isLibrary(current)
            ? typeof data === 'string' && currentLib !== null && affectsLibrary(data, currentLib)
            : affectsListing(data, current)
          if (hit) scheduleRefresh()
        } else if (type === 'volume' || type === 'library') {
          scheduleLibs()
          const vol = type === 'volume' && data && typeof data.root === 'string' ? data : null
          // A library, or a folder on the volume that changed (its root, or under its label).
          if (isLibrary(current) || (vol && inVolume(current, vol.root, vol.rel ?? ''))) scheduleRefresh()
          if (vol) volumeSignal = { root: vol.root, seq: (volumeSignal?.seq ?? 0) + 1 }
        } else if (type === 'thumb' && data && typeof data.id === 'number') tracker.ready(data.id, String(data.v))
      })
    })()
    const onHash = () => {
      const p = fromHash(location.hash)
      if (p && p !== current) go(p)
    }
    window.addEventListener('hashchange', onHash)
    const mq = window.matchMedia('(max-width: 767px)')
    const onMq = () => (narrow = mq.matches)
    onMq()
    mq.addEventListener('change', onMq)
    return () => { alive = false; clearTimeout(sizeTimer); clearTimeout(refreshTimer); clearTimeout(libsTimer); flushSettings(); closeEvents(); window.removeEventListener('hashchange', onHash); mq.removeEventListener('change', onMq) }
  })
</script>

<svelte:window onkeydown={onKey} />

<div class="app">
  <Toolbar path={current} bind:error={pathError} {libName} libView={isLibrary(current) ? libView : null} onLibView={setLibView} {canBack} {canForward} canUp={parentOf(current) !== null}
    onBack={back} onForward={forward} onUp={up} onGo={go} {username} {onLogout} {view} {tileSize} onView={setView} onSize={setSize}
    hoverSound={settings.hoverSound} onToggleSound={toggleSound} onSettings={() => (settingsOpen = true)}
    onToggleTree={() => { treeOpen = !treeOpen; previewOpen = false }}
    onTogglePreview={() => { previewOpen = !previewOpen; treeOpen = false }} />
  <div class="body" style="--tree-w:{treeWidth}px">
    <aside class="tree" class:open={treeOpen} aria-label="Folders">
      <Libraries {libs} {current} {isAdmin} onGo={go} onEdit={(l) => (editing = { lib: l })} onReorder={reorderLibs} />
      <Tree {current} onGo={go} onOffline={offlineToast} volume={volumeSignal} />
    </aside>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div class="split" role="separator" aria-orientation="vertical" aria-label="Resize folder pane"
      aria-valuenow={treeWidth} aria-valuemin="180" aria-valuemax="480" tabindex="0"
      onpointerdown={startDrag} onkeydown={splitKey}></div>
    <main>
      <Browser path={current} entries={shownEntries} {view} {tileSize} {settings} initialSort={libSort} select={selectReq}
        onNavigate={go} onOpenItem={openItem} onOpenImage={openImage} onPreview={showEntry} onSelectionChange={selectionChanged}
        onOffline={(e) => offlineToast(e.location || e.path.split('/')[0])} onOpenLocation={openLocation} />
    </main>
    <aside class="preview" class:open={previewOpen} class:empty={!paneActive} aria-label="Preview">
      <PreviewPane entry={shown} selection={selected} {autoplay} paused={viewer !== null || (narrow && !previewOpen)} />
    </aside>
  </div>
  {#if settingsOpen}
    <SettingsDialog {settings} {hideOffline} onChange={changeSettings} onHideOffline={setHideOffline} onClose={() => { settingsOpen = false; flushSettings() }} />
  {/if}
  {#if editing}
    <LibraryEditor lib={editing.lib} onSaved={libSaved} onDeleted={libDeleted} onClose={() => (editing = null)} />
  {/if}
  {#if viewer}
    <ImageViewer images={viewer.images} startId={viewer.startId} onClose={() => (viewer = null)} />
  {/if}
  {#if toast}<Toast message={toast} onDone={() => (toast = '')} />{/if}
  {#if treeOpen || previewOpen}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="backdrop" onclick={() => { treeOpen = false; previewOpen = false }}></div>
  {/if}
</div>

<style>
  .app { height: 100%; display: flex; flex-direction: column; }
  .body { flex: 1; min-height: 0; display: flex; position: relative; }
  .tree { width: var(--tree-w); flex: none; overflow: auto; background: var(--surface); padding: 6px 2px; }
  .split { width: 5px; flex: none; cursor: col-resize; background: var(--border); background-clip: content-box; border: 2px solid transparent; border-width: 0 2px; }
  .split:hover, .split:focus-visible { background-color: var(--accent); }
  main { flex: 1; min-width: 0; overflow: hidden; background: var(--surface-2); }
  .preview { width: 300px; flex: none; border-left: 1px solid var(--border); background: var(--surface); }
  .preview { user-select: text; -webkit-user-select: text; }
  .preview { overflow: hidden; transition: width 0.15s; }
  @media (min-width: 768px) {
    .preview.empty { width: 0; border-left-width: 0; }
    .preview :global(.pane) { width: 300px; }
  }
  @media (prefers-reduced-motion: reduce) { .preview { transition: none; } }
  .backdrop { display: none; }
  @media (max-width: 767px) {
    .split { display: none; }
    .tree, .preview {
      position: absolute; top: 0; bottom: 0; z-index: 20; transform: translateX(-100%);
      transition: transform 0.15s; border-right: 1px solid var(--border); width: min(300px, 85vw);
    }
    .preview { left: auto; right: 0; transform: translateX(100%); border-left: 1px solid var(--border); }
    .tree.open, .preview.open { transform: none; }
    .backdrop { display: block; position: absolute; inset: 0; z-index: 10; background: rgba(0, 0, 0, 0.4); }
  }
</style>
