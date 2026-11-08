<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type Entry, type UserSettings } from '../lib/api'
  import { createNav, fromHash, toHash, parentOf, affectsListing } from '../lib/nav'
  import Toolbar from './Toolbar.svelte'
  import Tree from './Tree.svelte'
  import Browser from './Browser.svelte'
  import SettingsDialog from './SettingsDialog.svelte'
  import Toast from './Toast.svelte'
  import PreviewPane, { invalidateMains } from './PreviewPane.svelte'
  import ImageViewer from './ImageViewer.svelte'
  import { keysBlocked } from '../lib/overlay'
  import { tracker } from '../lib/thumbs'
  import { sound } from '../lib/sound'

  let { username, onLogout }: { username: string; onLogout: () => void } = $props()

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
  function sync() {
    current = nav.current
    canBack = nav.canBack
    canForward = nav.canForward
  }

  // Only the latest load's result is applied: 'ok', 'fail' or 'stale' (superseded).
  let loadSeq = 0
  async function load(path: string): Promise<'ok' | 'fail' | 'stale'> {
    const seq = ++loadSeq
    try {
      const r = await api.ls(path)
      if (seq !== loadSeq) return 'stale'
      entries = r.entries
      pathError = ''
      return 'ok'
    } catch (e) {
      if (seq !== loadSeq) return 'stale'
      pathError = (e as Error).message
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
      const r = await api.ls(path)
      if (seq !== refreshSeq || nav0 !== loadSeq || navLoads > 0 || path !== current) return
      entries = r.entries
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
      try { roots = (await api.roots()).map((r) => r.name) } catch { /* 401 handled by App */ }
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
          if (affectsListing(data, current)) scheduleRefresh()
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
    return () => { alive = false; clearTimeout(sizeTimer); clearTimeout(refreshTimer); flushSettings(); closeEvents(); window.removeEventListener('hashchange', onHash); mq.removeEventListener('change', onMq) }
  })
</script>

<svelte:window onkeydown={onKey} />

<div class="app">
  <Toolbar path={current} bind:error={pathError} {canBack} {canForward} canUp={parentOf(current) !== null}
    onBack={back} onForward={forward} onUp={up} onGo={go} {username} {onLogout} {view} {tileSize} onView={setView} onSize={setSize}
    hoverSound={settings.hoverSound} onToggleSound={toggleSound} onSettings={() => (settingsOpen = true)}
    onToggleTree={() => { treeOpen = !treeOpen; previewOpen = false }}
    onTogglePreview={() => { previewOpen = !previewOpen; treeOpen = false }} />
  <div class="body" style="--tree-w:{treeWidth}px">
    <aside class="tree" class:open={treeOpen} aria-label="Folders"><Tree {current} onGo={go} /></aside>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div class="split" role="separator" aria-orientation="vertical" aria-label="Resize folder pane"
      aria-valuenow={treeWidth} aria-valuemin="180" aria-valuemax="480" tabindex="0"
      onpointerdown={startDrag} onkeydown={splitKey}></div>
    <main>
      <Browser path={current} {entries} {view} {tileSize} {settings} onNavigate={go} onOpenItem={openItem} onOpenImage={openImage}
        onPreview={showEntry} onSelectionChange={selectionChanged} />
    </main>
    <aside class="preview" class:open={previewOpen} class:empty={!paneActive} aria-label="Preview">
      <PreviewPane entry={shown} selection={selected} {autoplay} paused={viewer !== null || (narrow && !previewOpen)} />
    </aside>
  </div>
  {#if settingsOpen}
    <SettingsDialog {settings} onChange={changeSettings} onClose={() => { settingsOpen = false; flushSettings() }} />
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
