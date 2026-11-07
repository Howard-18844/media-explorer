<script lang="ts">
  import { onMount } from 'svelte'
  import { api, type Entry } from '../lib/api'
  import { createNav, fromHash, toHash, parentOf } from '../lib/nav'
  import Toolbar from './Toolbar.svelte'
  import Tree from './Tree.svelte'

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
  // Navigation commits to history, hash and tree only after a successful load.
  async function go(path: string) {
    if (path === current) return
    if ((await load(path)) !== 'ok') return
    nav.go(path)
    commit()
  }
  async function move(target: string | null, apply: () => void) {
    if (target === null) return
    if ((await load(target)) !== 'ok') return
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
        if (type === 'dir' && data === current) load(current)
      })
    })()
    const onHash = () => {
      const p = fromHash(location.hash)
      if (p && p !== current) go(p)
    }
    window.addEventListener('hashchange', onHash)
    return () => { alive = false; closeEvents(); window.removeEventListener('hashchange', onHash) }
  })
</script>

<svelte:window onkeydown={onKey} />

<div class="app">
  <Toolbar path={current} bind:error={pathError} {canBack} {canForward} canUp={parentOf(current) !== null}
    onBack={back} onForward={forward} onUp={up} onGo={go} {username} {onLogout}
    onToggleTree={() => { treeOpen = !treeOpen; previewOpen = false }}
    onTogglePreview={() => { previewOpen = !previewOpen; treeOpen = false }} />
  <div class="body" style="--tree-w:{treeWidth}px">
    <aside class="tree" class:open={treeOpen} aria-label="Folders"><Tree {current} onGo={go} /></aside>
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <div class="split" role="separator" aria-orientation="vertical" aria-label="Resize folder pane"
      aria-valuenow={treeWidth} aria-valuemin="180" aria-valuemax="480" tabindex="0"
      onpointerdown={startDrag} onkeydown={splitKey}></div>
    <main>
      <!-- Placeholder list; Task 15 replaces this with Grid/Details. -->
      <ul class="plain">
        {#each entries as e (e.id || e.path)}
          <li><button onclick={() => e.kind === 'dir' && go(e.path)}>{e.name}</button></li>
        {/each}
      </ul>
    </main>
    <aside class="preview" class:open={previewOpen} aria-label="Preview"></aside>
  </div>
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
  main { flex: 1; min-width: 0; overflow: auto; background: var(--surface-2); }
  .preview { width: 300px; flex: none; border-left: 1px solid var(--border); background: var(--surface); }
  .plain { list-style: none; margin: 0; padding: 8px; }
  .plain button { background: transparent; border: 0; padding: 4px 8px; border-radius: var(--radius-sm); width: 100%; text-align: left; }
  .plain button:hover { background: var(--hover); }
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
