<script lang="ts" module>
  export type SelectReq = { path: string | null; scrollTop?: number; seq: number }
  // Shared by every instance, so a remounted folder view (after a search) doesn't replay the
  // last request.
  let selectDone = 0
  let hiddenKinds = $state<KindGroup[]>(readHidden())
</script>

<script lang="ts">
  import { t as tx } from '../lib/i18n.svelte'
  import { keepItem } from '../lib/offline'
  import { docs, isDoc } from '../lib/docs.svelte'
  import { downloadOf } from '../lib/zip.svelte'
  import { onDestroy, untrack } from 'svelte'
  import type { Entry, UserSettings } from '../lib/api'
  import { movedPath } from '../lib/files'
  import { files } from '../lib/files.svelte'
  import { kindGroup, ofKinds, readHidden, saveHidden, type KindGroup } from '../lib/kinds'
  import { player } from '../lib/player.svelte'
  import { createHover } from '../lib/hover'
  import { clear, click, remap, selectAll, type Sel } from '../lib/selection'
  import { isBelow, isLibrary, surpriseLoc } from '../lib/nav'
  import { actions, canQueue } from '../lib/actions.svelte'
  import { seriesApi } from '../lib/series'
  import { SORT_LABELS, firstOrder, keepSort, newSeed, readSeed, readSort, sortEntries, type SortBy } from '../lib/sort'
  import type { SearchSort } from '../lib/search'
  import { nameOf } from '../lib/sfw.svelte'
  import { blockedTags } from '../lib/blocked.svelte'
  import { lengths } from '../lib/lengths.svelte'
  import BlockedNote from './BlockedNote.svelte'
  import Icon from './Icon.svelte'
  import { cards } from '../lib/cards.svelte'
  import { hasCard } from '../lib/works'
  import Grid from './Grid.svelte'
  import Details from './Details.svelte'
  import ContextMenu, { type MenuItem } from './ContextMenu.svelte'
  import Tile from './Tile.svelte'
  import KindFilter from './KindFilter.svelte'
  import SelectionBar from './SelectionBar.svelte'
  import ViewSwitch from './ViewSwitch.svelte'
  import type { OnMark } from './MarkButtons.svelte'
  import { keysBlocked } from '../lib/overlay'

  let {
    path, entries: given, left = 0, onSort = null, view, tileSize, settings, initialSort = null, select = null, flat = false, emptyText = tx('This folder is empty'),
    onNavigate, onOpenFolder, onPlay, onOpenImage, onPreview, onSelectionChange, onOffline, onOpenLocation, onTags, capped = false,
    onMark, toggles = [], onTracks = null, onSurprise = null,
  }: {
    path: string
    entries: Entry[]
    left?: number // how many the server already left out for a blocked tag
    onSort?: ((s: SearchSort) => void) | null // set where the server sorts: the entries come in their order
    view: 'grid' | 'details'
    tileSize: number
    settings: UserSettings
    // The sort of a library nobody chose one for yet.
    initialSort?: { sort: SortBy; order: 'asc' | 'desc' } | null
    // A request to select the entry with this path once it is listed (seq makes repeats distinct).
    // scrollTop restores a remembered scroll position instead of just revealing the entry;
    // path null only scrolls.
    select?: SelectReq | null
    // A flat list from many folders (search results): sorted like a library, with locations shown.
    flat?: boolean
    emptyText?: string
    onNavigate: (path: string) => void
    onOpenFolder: (e: Entry) => void // an item folder: its folder page
    onPlay: (e: Entry, list: Entry[]) => void // a video or audio file, with the list it is in
    onOpenImage: (e: Entry, images: Entry[]) => void
    onPreview: (e: Entry) => void
    onSelectionChange: (e: Entry[]) => void
    onOffline: (e: Entry) => void
    onOpenLocation: (e: Entry) => void
    onTags: (e: Entry) => void
    capped?: boolean // only the first of the files are listed
    onMark: OnMark
    toggles?: { label: string; pill?: boolean; on: boolean; title: string; onToggle: () => void }[] // filters; a pill stands beside the panel with the others
    onTracks?: (() => void) | null // set when this folder also has a tracks page
    onSurprise?: (() => void) | null // set in a real folder: something from here at random
  } = $props()

  const inLibrary = $derived(isLibrary(path) || flat)
  // A phone's row has no room for pills: they go into Filter with the rest. A search has no Filter.
  const phone = matchMedia('(max-width: 767px)')
  let narrow = $state(phone.matches)
  $effect(() => {
    const change = () => (narrow = phone.matches)
    phone.addEventListener('change', change)
    return () => phone.removeEventListener('change', change)
  })
  const isPill = (t: { pill?: boolean }) => path === 'search' || (!!t.pill && !narrow)

  // Works with a tag the user never wants to see stay out until asked for.
  const entries = $derived(blockedTags.seen(given))
  const leftOut = $derived(left + (given.length - entries.length || given.filter((e) => e.blocked).length))

  // The sort is remembered: one for all folders, one per library, one for search.
  let sortBy = $state<SortBy>('name')
  let order = $state<'asc' | 'desc'>('asc')
  let seed = $state(readSeed())
  const place = $derived(flat || isLibrary(path) ? path : 'folders')
  let sortedFor: string | null = null
  $effect.pre(() => {
    const p = path
    untrack(() => {
      if (p === sortedFor) return
      sortedFor = p
      const s = readSort(place)
      sortBy = s?.by ?? initialSort?.sort ?? 'name'
      order = s?.order ?? initialSort?.order ?? 'asc'
    })
  })
  // The search has kinds of its own.
  const hidden = $derived(path === 'search' ? [] : hiddenKinds)
    const kindCounts = $derived.by(() => {
    const n: Record<KindGroup, number> = { dir: 0, video: 0, audio: 0, image: 0, text: 0, other: 0 }
    for (const e of entries) n[kindGroup(e)]++
    return n
  })
  function setHidden(h: KindGroup[]) {
    hiddenKinds = h
    saveHidden(h)
  }
  function setSort(by: SortBy, o: 'asc' | 'desc') {
    sortBy = by
    order = o
    keepSort(place, by, o)
    onSort?.({ by, order: o, seed })
  }
  function shuffle() {
    seed = newSeed()
    onSort?.({ by: sortBy, order, seed })
  }
  $effect(() => { if (sortBy === 'duration' && !onSort) void lengths.want(entries) })
  const sorted = $derived(onSort ? entries : sortEntries(ofKinds(entries, hidden), sortBy, order, !inLibrary, { seed, folderMs: sortBy === 'duration' ? lengths.ms : undefined }))

  // Full cards say more under the title.
  const full = $derived(!cards.compact && sorted.some(hasCard))

  // Selection is held as indices into `sorted` (what the lib operates on) and
  // re-mapped by entry path whenever the sorted list changes (re-sort or reload),
  // so it survives sorting and reloads; vanished entries drop out.
  let sel = $state.raw<Sel>(clear())
  let prevKeys: string[] = []
  $effect(() => {
    const keys = sorted.map((e) => e.path)
    untrack(() => {
      sel = remap(sel, files.last.length ? prevKeys.map((p) => movedPath(p, files.last) ?? p) : prevKeys, keys)
      prevKeys = keys
    })
  })
  $effect(() => {
    const s = sel
    // Untracked: the callback reads the parent's selection state, which must not become a
    // dependency of this effect (it writes that state, so it would re-run without end).
    untrack(() => {
      const list = sorted
      onSelectionChange([...s.selected].sort((a, b) => a - b).map((i) => list[i]).filter(Boolean))
    })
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

  // Select (and scroll to) a requested entry once it is in the list.
  let grid: { reveal: (i: number) => void; getScroll: () => number; setScroll: (y: number) => void } | undefined = $state()
  $effect(() => {
    const req = select
    if (!req || req.seq <= selectDone) return
    const i = req.path === null ? -1 : sorted.findIndex((e) => e.path === req.path)
    // An entry that isn't listed (hidden, filtered out) just starts the folder at the top.
    const r: SelectReq = i < 0 && req.scrollTop === undefined ? { ...req, scrollTop: 0 } : req
    untrack(() => {
      selectDone = r.seq
      sel = i >= 0 ? click(clear(), i, { ctrl: false, shift: false }) : clear()
      // After the grid has laid out the new list.
      requestAnimationFrame(() => {
        if (r.scrollTop !== undefined) grid?.setScroll(r.scrollTop)
        else if (i >= 0) grid?.reveal(i)
      })
    })
  })

  // snapshot: where this view is, so coming back can put it there again.
  export function snapshot(): { scrollTop: number; path: string | null } {
    const f = sel.focus ?? (sel.selected.size === 1 ? [...sel.selected][0] : null)
    return { scrollTop: grid?.getScroll() ?? 0, path: f !== null ? (sorted[f]?.path ?? null) : null }
  }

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
    focusGrid() // so F2 and Delete work on them
  }

  function sort(by: SortBy) {
    if (sortBy === by) setSort(by, order === 'asc' ? 'desc' : 'asc')
    else setSort(by, firstOrder(by))
  }

  function open(e: Entry, forceFolder: boolean) {
    if (e.offline) { onOffline(e); return }
    if (e.kind === 'dir') {
      if (!forceFolder && e.item) onOpenFolder(e)
      else onNavigate(e.path)
    } else if (e.kind === 'image') onOpenImage(e, sorted.filter((x) => x.kind === 'image' && !x.offline))
    else if (e.kind === 'video' || e.kind === 'audio') onPlay(e, sorted)
    else if (isDoc(e)) docs.show(e, sorted)
    else onPreview(e)
  }

  // The menu acts on the whole selection when it was opened on a selected entry.
  function marked(): Entry[] {
    const picked = [...sel.selected].map((i) => sorted[i]).filter(Boolean)
    return picked.some((e) => e.path === menu!.entry.path) ? picked : [menu!.entry]
  }
  const watchable = (e: Entry) => e.kind === 'dir' || e.kind === 'video' || e.kind === 'audio'

  const isFolder = (e: Entry) => e.kind === 'dir' && e.path.includes('/')
  // Fingers have no Ctrl key: in this mode each tap adds or takes away.
  let picking = $state(false)
  const picked = $derived([...sel.selected].sort((a, b) => a - b).map((i) => sorted[i]).filter(Boolean))
  function endPicking() {
    picking = false
    sel = clear()
  }
  $effect(() => { void path; untrack(() => (picking = false)) })

  // F2 and Delete, as in any file manager. Only while the list has the focus.
  function onKey(e: KeyboardEvent) {
    if (e.key === 'Escape' && picking) picking = false
    if (!files.allowed || keysBlocked(e) || player.viewOpen || !(e.target as Element).closest('[role=listbox]') || isTyping(e.target as Element) || e.ctrlKey || e.metaKey || e.altKey || !picked.length) return
    if (e.key === 'F2') files.start('rename', picked)
    else if (e.key === 'Delete' && !e.shiftKey) files.start('delete', picked)
    else return
    e.preventDefault()
  }

  let menu = $state<{ x: number; y: number; entry: Entry } | null>(null)
  // A folder's menu is grouped and at most nine lines. Whatever is not named here is under More,
  // so no line can get lost.
  function folderItems(all: MenuItem[]): MenuItem[] {
    const slots = ['open', 'mark', 'series', 'get', 'file'] as const
    const series = all.filter((i) => i.slot === 'series')
    const taken = new Set(series)
    const out = slots.map((s) => (s === 'series' ? [] : all.filter((i) => i.slot === s)))
    out.flat().forEach((i) => taken.add(i))
    out[2] = series.some((i) => !i.hidden) ? [{ label: tx('Cover and series…'), sub: series.map((i) => ({ ...i, rule: false })) }] : []
    const more = all.filter((i) => !taken.has(i)).map((i) => ({ ...i, rule: false }))
    return [...out.flatMap((g) => g.map((i, n) => ({ ...i, rule: n === 0 }))), { label: tx('More…'), sub: more }]
  }
  const menuItems = $derived.by(() => {
    const all: MenuItem[] = menu
      ? [
          { slot: 'open', label: tx('Open'), action: () => open(menu!.entry, false) },
          {
            slot: 'open', label: tx('Play'), hidden: !(menu.entry.kind === 'video' || menu.entry.kind === 'audio' || menu.entry.item),
            disabled: !!menu.entry.offline, action: () => open(menu!.entry, false),
          },
          { label: tx('Open folder'), hidden: menu.entry.kind !== 'dir', action: () => open(menu!.entry, true) },
          {
            slot: 'open', label: tx('Surprise me from here'), hidden: menu.entry.kind !== 'dir' || !!menu.entry.item || !!menu.entry.offline,
            action: () => onNavigate(surpriseLoc(menu!.entry.path)),
          },
          keepItem(menu.entry.path, !!menu.entry.offline || !['dir', 'video', 'audio'].includes(menu.entry.kind)),
          {
            label: tx('Open in new tab'), hidden: menu.entry.kind === 'dir', disabled: !!menu.entry.offline,
            action: () => window.open('/api/file/' + menu!.entry.id, '_blank', 'noopener'),
          },
          downloadOf(marked()),
          { label: tx('Open file location'), hidden: !inLibrary, action: () => onOpenLocation(menu!.entry) },
          {
            slot: 'mark', label: menu.entry.watched ? tx('Mark as not watched') : tx('Mark as watched'), hidden: !watchable(menu.entry),
            action: () => onMark('watched', marked().filter(watchable), !menu!.entry.watched),
          },
          {
            slot: 'mark', label: menu.entry.favorite ? tx('Remove from favourites') : tx('Add to favourites'),
            action: () => onMark('favorite', marked(), !menu!.entry.favorite),
          },
          { slot: 'series', label: tx('Make a series'), hidden: !files.allowed || marked().filter(isFolder).length < 2, action: () => (actions.series = { kind: 'make', entries: marked().filter(isFolder) }) },
          { slot: 'series', label: tx('Add to series…'), hidden: !files.allowed || !isFolder(menu.entry), action: () => (actions.series = { kind: 'add', entries: marked().filter(isFolder) }) },
          { slot: 'series', label: tx('Show as series'), hidden: !files.allowed || !isFolder(menu.entry) || !!menu.entry.item || marked().length > 1, action: () => { const p = menu!.entry.path; void seriesApi.show(p, true).then(() => onNavigate(p), () => {}) } },
          { label: tx('Add to playlist…'), hidden: !canQueue(menu.entry), action: () => (actions.addTo = marked().filter(canQueue)) },
          { label: tx('Select several'), touch: true, action: () => { picking = true } },
          { slot: 'series', label: tx('Cover and PV…'), hidden: !files.allowed || menu.entry.kind !== 'dir' || !menu.entry.path.includes('/'), action: () => (actions.cover = { path: menu!.entry.path, name: menu!.entry.label ?? menu!.entry.name }) },
          { label: tx('Tags…'), hidden: !files.allowed, disabled: !!menu.entry.offline, action: () => onTags(menu!.entry) },
          { label: tx('Properties'), action: () => onPreview(menu!.entry) },
          ...files.items(marked()),
        ]
      : []
    return menu?.entry.kind === 'dir' ? folderItems(all) : all
  })

  const barOpen = $derived(picking || (picked.length > 0 && (files.allowed || picked.length > 1)))
  const status = $derived(
    (capped ? tx('Showing the first 100,000 files') : tx(sorted.length === 1 ? '{n} item' : '{n} items', { n: sorted.length.toLocaleString() })) +
      (sorted.length < entries.length ? ' · ' + tx('{n} hidden by kind', { n: (entries.length - sorted.length).toLocaleString() }) : ''),
  )
</script>

<svelte:window onkeydown={onWindowKey} />

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="browser" bind:this={root} onkeydown={onKey}>
  <div class="sortbar">
    {#if onTracks}<ViewSwitch mode="files" onPick={onTracks} />{/if}
    {#each toggles.filter(isPill) as t (t.label)}
      <button class="toggle" aria-pressed={t.on} title={t.title} onclick={t.onToggle}>{t.label}</button>
    {/each}
    {#if path !== 'search'}<KindFilter {hidden} counts={kindCounts} toggles={toggles.filter((t) => !isPill(t))} onChange={setHidden} />{/if}
    <BlockedNote count={leftOut} />
    <span class="count"></span>
    <div class="sorts">{#if onSurprise}<button class="iconbtn surprise" aria-label={tx('Surprise me from here')} title={tx('Surprise me from here')} onclick={onSurprise}><Icon name="wand" size={17} /></button>{/if}<label class="sortby">
      <span>{tx('Sort by')}</span>
      <select class="field" aria-label={tx('Sort by')} value={sortBy} onchange={(e) => { const by = e.currentTarget.value as SortBy; setSort(by, firstOrder(by)) }}>
        {#each SORT_LABELS as o (o.by)}<option value={o.by}>{tx(o.label)}</option>{/each}
      </select>
    </label>
    {#if sortBy === 'random'}<button class="iconbtn" aria-label={tx('Shuffle again')} title={tx('Shuffle again')} onclick={shuffle}><Icon name="shuffle" size={17} /></button>
    {:else}<button class="iconbtn" aria-label={order === 'asc' ? tx('Ascending') : tx('Descending')} title={order === 'asc' ? tx('Ascending') : tx('Descending')}
      onclick={() => setSort(sortBy, order === 'asc' ? 'desc' : 'asc')}>
      {#if order === 'asc'}
        <svg viewBox="0 0 16 16"><path d="M8 13V3M4 7l4-4 4 4" /></svg>
      {:else}
        <svg viewBox="0 0 16 16"><path d="M8 3v10M4 9l4 4 4-4" /></svg>
      {/if}
    </button>{/if}</div>
  </div>
  {#if entries.length === 0}<p class="empty">{leftOut && emptyText ? tx('Everything here has a tag you never want to see.') : emptyText}</p>
  {:else if sorted.length === 0}
    <div class="empty act"><p>{tx('None of the {n} items here are of the kinds you chose to see.', { n: entries.length.toLocaleString() })}</p><button class="btn" onclick={() => setHidden([])}>{tx('Show all kinds')}</button></div>
  {/if}
  {#if view === 'grid'}
    <Grid bind:this={grid} items={sorted} bind:sel bind:dragging {picking} tail={barOpen ? 64 : 0} {tileSize} labelH={full ? 128 : 44} label={tx('Files')} onOpen={open}
      onContext={(x, y, entry) => (menu = { x, y, entry })}>
      {#snippet tile(e: Entry, size: number)}
        <Tile entry={e} {size} {inLibrary} hovering={hoverId === e.id} hoverSound={settings.hoverSound}
          hoverVolume={settings.hoverVolume}
          onEnter={(id) => { if (!blocked()) hover.enter(id) }} onLeave={(id) => hover.leave(id)}
          onTouchStart={(id) => { if (!blocked()) hoverId = id }}
          onTouchEnd={(id) => { if (hoverId === id) hoverId = null }} />
      {/snippet}
    </Grid>
  {:else}
    <Details bind:this={grid} items={sorted} {full} bind:sel {picking} tail={barOpen ? 64 : 0} list={isBelow(path) ? 'below' : inLibrary ? 'library' : 'folder'} {sortBy} {order} onSort={sort} onOpen={open}
      onContext={(x, y, entry) => (menu = { x, y, entry })} />
  {/if}
  <div class="status" role="status">{status}</div>
  {#if barOpen}
    <SelectionBar entries={picked} {picking} onPick={() => (picking = true)} onAll={() => (sel = selectAll(sel, sorted.length))} all={picked.length === sorted.length} onClose={endPicking} />
  {/if}
  {#if menu}
    <ContextMenu x={menu.x} y={menu.y} items={menuItems} onClose={() => { menu = null; focusGrid() }} />
  {/if}
</div>

<style>
  .browser { height: 100%; display: flex; flex-direction: column; min-height: 0; }
  .status { flex: none; padding: 5px 14px; font-size: 12px; color: var(--muted); font-variant-numeric: tabular-nums; }
  .sortbar { flex: none; display: flex; align-items: center; gap: 8px; padding: 14px 12px 14px 16px; }
  .sortbar { container-type: inline-size; }
  @media (pointer: coarse) { .surprise { width: 40px; height: 40px; } }
  .toggle { height: 30px; padding: 0 12px; border: 1px solid var(--border-strong); border-radius: 999px; background: transparent; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  .toggle:hover { background: var(--hover); }
  .toggle[aria-pressed='true'] { background: var(--accent-soft); color: var(--accent-strong); border-color: transparent; }
  .count { flex: 1; color: var(--muted); font-size: 12px; font-weight: 600; }
  .sorts { display: flex; align-items: center; gap: 8px; flex: none; }
  .sortby { display: flex; align-items: center; gap: 8px; color: var(--muted); font-size: 13px; }
  .sortby select { height: 30px; font-size: 13px; font-weight: 500; }
  @container (max-width: 760px) { .sortby span { display: none; } }
  .empty { position: absolute; top: 120px; left: 0; right: 0; text-align: center; color: var(--muted); pointer-events: none; }
  .empty.act { z-index: 1; display: grid; justify-items: center; gap: 14px; padding: 0 24px; pointer-events: auto; }
  .empty.act p { margin: 0; text-wrap: balance; }
  .browser { position: relative; }
  /* One row on phones and wide windows; in between, the sort may take a second one. */
  @media (min-width: 768px) and (max-width: 1100px) { .sortbar { flex-wrap: wrap; } }
  @media (max-width: 767px) {
    .sortbar { gap: 6px; padding: 10px 10px 10px 12px; }
    .sorts { gap: 2px; flex: 0 1 auto; min-width: 0; }
    .sortby { min-width: 0; }
    .sortby select { min-width: 0; width: 100%; max-width: 92px; padding: 0 2px 0 6px; }
  }
</style>
