<script lang="ts">
  import { onDestroy, untrack } from 'svelte'
  import type { Entry, UserSettings } from '../lib/api'
  import { createHover } from '../lib/hover'
  import { clear, remap, selectAll, type Sel } from '../lib/selection'
  import { sortEntries, type SortBy } from '../lib/sort'
  import Grid from './Grid.svelte'
  import Details from './Details.svelte'
  import ContextMenu from './ContextMenu.svelte'
  import Tile from './Tile.svelte'
  import { keysBlocked } from '../lib/overlay'

  let {
    path, entries, view, tileSize, settings, onNavigate, onOpenItem, onOpenImage, onPreview, onSelectionChange,
  }: {
    path: string
    entries: Entry[]
    view: 'grid' | 'details'
    tileSize: number
    settings: UserSettings
    onNavigate: (path: string) => void
    onOpenItem: (e: Entry) => void
    onOpenImage: (e: Entry, images: Entry[]) => void
    onPreview: (e: Entry) => void
    onSelectionChange: (e: Entry[]) => void
  } = $props()

  // Sort is session-only component state.
  let sortBy = $state<SortBy>('name')
  let order = $state<'asc' | 'desc'>('asc')
  const sorted = $derived(sortEntries(entries, sortBy, order))

  // Selection is held as indices into `sorted` (what the lib operates on) and
  // re-mapped by entry path whenever the sorted list changes (re-sort or reload),
  // so it survives sorting and reloads; vanished entries drop out.
  let sel = $state.raw<Sel>(clear())
  let prevKeys: string[] = []
  $effect(() => {
    const keys = sorted.map((e) => e.path)
    untrack(() => {
      sel = remap(sel, prevKeys, keys)
      prevKeys = keys
    })
  })
  $effect(() => {
    const s = sel
    const list = untrack(() => sorted)
    onSelectionChange([...s.selected].sort((a, b) => a - b).map((i) => list[i]).filter(Boolean))
  })

  // Hover previews: one controller per Browser; at most one tile hovering at a time.
  let hoverId = $state<number | null>(null)
  let dragging = $state(false)
  const hover = createHover({
    delayMs: untrack(() => settings.hoverDelayMs),
    start: (id) => { if (!blocked()) hoverId = id },
    stop: (id) => { if (hoverId === id) hoverId = null },
  })
  const blocked = () => dragging || menu !== null
  $effect(() => hover.setDelay(settings.hoverDelayMs))
  // A rubber-band drag or an open context menu ends any running preview.
  $effect(() => {
    if ((dragging || menu) && untrack(() => hoverId) !== null) hoverId = null
  })
  // Reloads/sorts can remove the hovered tile.
  $effect(() => {
    const id = hoverId
    if (id !== null && !sorted.some((e) => e.id === id)) untrack(() => (hoverId = null))
  })
  onDestroy(() => { hoverId = null })

  let root: HTMLDivElement
  function focusGrid() {
    root?.querySelector<HTMLElement>('[role=listbox]')?.focus({ preventScroll: true })
  }
  const isTyping = (t: Element | null) =>
    !!t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || (t as HTMLElement).isContentEditable)

  // Focus the grid only when the folder path changes (a navigation), never on same-path reloads,
  // and only if focus is nowhere meaningful (body, the grid itself, or a removed element).
  let focusedPath: string | null = null
  $effect(() => {
    const p = path
    untrack(() => {
      if (p === focusedPath) return
      focusedPath = p
      const a = document.activeElement
      const grid = root?.querySelector('[role=listbox]')
      if (!a || a === document.body || a === grid || !a.isConnected) focusGrid()
    })
  })

  // Ctrl+A anywhere outside text fields selects items, never page text.
  function onWindowKey(e: KeyboardEvent) {
    if (keysBlocked(e) || e.defaultPrevented || !(e.ctrlKey || e.metaKey) || e.altKey || e.key.toLowerCase() !== 'a') return
    if (isTyping(e.target as Element)) return
    e.preventDefault()
    sel = selectAll(sel, sorted.length)
  }

  function sort(by: SortBy) {
    if (sortBy === by) order = order === 'asc' ? 'desc' : 'asc'
    else { sortBy = by; order = 'asc' }
  }

  function open(e: Entry, forceFolder: boolean) {
    if (e.kind === 'dir') {
      if (!forceFolder && e.item && e.item.main.length === 1) onOpenItem(e)
      else onNavigate(e.path)
    } else if (e.kind === 'image') onOpenImage(e, sorted.filter((x) => x.kind === 'image'))
    else onPreview(e)
  }

  let menu = $state<{ x: number; y: number; entry: Entry } | null>(null)
  const menuItems = $derived(
    menu
      ? [
          { label: 'Open', action: () => open(menu!.entry, false) },
          { label: 'Open folder', hidden: menu.entry.kind !== 'dir', action: () => onNavigate(menu!.entry.path) },
          {
            label: 'Open in new tab', hidden: menu.entry.kind === 'dir',
            action: () => window.open('/api/file/' + menu!.entry.id, '_blank', 'noopener'),
          },
          { label: 'Properties', action: () => onPreview(menu!.entry) },
        ]
      : [],
  )

  const status = $derived(
    `${entries.length} items` + (sel.selected.size ? ` · ${sel.selected.size} selected` : ''),
  )
</script>

<svelte:window onkeydown={onWindowKey} />

<div class="browser" bind:this={root}>
  {#if view === 'grid'}
    <Grid items={sorted} bind:sel bind:dragging {tileSize} label="Files" onOpen={open}
      onContext={(x, y, entry) => (menu = { x, y, entry })}>
      {#snippet tile(e: Entry, size: number)}
        <Tile entry={e} {size} hovering={hoverId === e.id} hoverSound={settings.hoverSound}
          hoverVolume={settings.hoverVolume}
          onEnter={(id) => { if (!blocked()) hover.enter(id) }} onLeave={(id) => hover.leave(id)}
          onTouchStart={(id) => { if (!blocked()) hoverId = id }}
          onTouchEnd={(id) => { if (hoverId === id) hoverId = null }} />
      {/snippet}
    </Grid>
  {:else}
    <Details items={sorted} bind:sel {sortBy} {order} onSort={sort} onOpen={open}
      onContext={(x, y, entry) => (menu = { x, y, entry })} />
  {/if}
  <div class="status" role="status">{status}</div>
  {#if menu}
    <ContextMenu x={menu.x} y={menu.y} items={menuItems} onClose={() => { menu = null; focusGrid() }} />
  {/if}
</div>

<style>
  .browser { height: 100%; display: flex; flex-direction: column; min-height: 0; }
  .status { flex: none; padding: 4px 12px; font-size: 12px; color: var(--muted); border-top: 1px solid var(--border); background: var(--surface); }
</style>
