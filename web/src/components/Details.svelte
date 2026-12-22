<script lang="ts" module>
  export function humanSize(n: number): string {
    if (n < 1024) return `${n} B`
    const u = ['KB', 'MB', 'GB', 'TB']
    let v = n / 1024, i = 0
    while (v >= 1024 && i < u.length - 1) { v /= 1024; i++ }
    return `${v.toFixed(v < 10 ? 1 : 0)} ${u[i]}`
  }
  export function duration(ms: number): string {
    const s = Math.round(ms / 1000)
    const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), sec = s % 60
    const p = (x: number) => String(x).padStart(2, '0')
    return h ? `${h}:${p(m)}:${p(sec)}` : `${m}:${p(sec)}`
  }
</script>

<script lang="ts">
  import Icon from './Icon.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import type { Entry } from '../lib/api'
  import type { Sel } from '../lib/selection'
  import type { SortBy } from '../lib/sort'
  import { detailColumns } from '../lib/columns'
  import Grid from './Grid.svelte'
  import KindIcon from './KindIcon.svelte'

  let {
    items, sel = $bindable(), inLibrary = false, sortBy, order, onSort, onOpen, onContext,
  }: {
    items: Entry[]
    inLibrary?: boolean
    sel: Sel
    sortBy: SortBy
    order: 'asc' | 'desc'
    onSort: (by: SortBy) => void
    onOpen: (e: Entry, forceFolder: boolean) => void
    onContext: (x: number, y: number, e: Entry) => void
  } = $props()

  const cols = $derived(detailColumns(inLibrary))
  const COLS = $derived(cols.map((c) => c.width).join(' '))

  let grid: Grid | undefined = $state()
  export function reveal(i: number) { grid?.reveal(i) }
  export function getScroll(): number { return grid?.getScroll() ?? 0 }
  export function setScroll(y: number) { grid?.setScroll(y) }

  function type(e: Entry): string {
    if (e.kind === 'dir') return e.item ? 'Item folder' : 'File folder'
    const ext = e.name.includes('.') ? e.name.split('.').pop()!.toUpperCase() + ' ' : ''
    return `${ext}${e.kind === 'other' ? 'file' : e.kind}`
  }
</script>

<Grid bind:this={grid} {items} bind:sel rowsMode rowH={28} headerH={28} minWidth={inLibrary ? 1066 : 760} label="Files" {onOpen} {onContext}>
  {#snippet header()}
    <div class="row hrow" style="grid-template-columns:{COLS}">
      {#each cols as c (c.label)}
        {#if c.by}
          {@const by = c.by}
          <button class="h" class:right={c.right} onclick={() => onSort(by)} aria-label="Sort by {c.label}">
            {c.label}{#if sortBy === by}<span class="arrow">{order === 'asc' ? '▲' : '▼'}</span>{/if}
          </button>
        {:else}
          <span class="h" class:right={c.right}>{c.label}</span>
        {/if}
      {/each}
    </div>
  {/snippet}
  {#snippet cell({ entry: e })}
    <div class="row" class:offline={e.offline} style="grid-template-columns:{COLS}">
      <span class="name" title={tipOf(e)}><KindIcon kind={e.kind} size={16} /><span class="t">{nameOf(e)}</span>
        {#if e.favorite}<span class="fav" role="img" aria-label="Favourite"><Icon name="heart" size={13} fill /></span>{/if}
        {#if e.watched}<span class="seen" role="img" aria-label="Watched"><Icon name="check" size={14} /></span>{:else if e.watchedCount}<span class="part">{e.watchedCount}/{e.mediaCount}</span>{/if}</span>
      <span class="t">{type(e)}</span>
      <span class="t right">{e.kind === 'dir' ? '' : humanSize(e.size)}</span>
      <span class="t">{new Date(e.mtime).toLocaleString()}</span>
      <span class="t">{e.width && e.height ? `${e.width}×${e.height}` : ''}</span>
      <span class="t right">{e.durationMs ? duration(e.durationMs) : ''}</span>
      {#if inLibrary}<span class="t">{e.added ? new Date(e.added).toLocaleString() : ''}</span>
        <span class="t">{sfw.beside(e.path, e.location)}{e.offline ? ' · offline' : ''}</span>{/if}
    </div>
  {/snippet}
</Grid>

<style>
  .row { display: grid; align-items: center; height: 28px; padding: 0 12px; gap: 12px; font-variant-numeric: tabular-nums; font-size: 13px; }
  .row.offline { opacity: 0.45; }
  .h { background: transparent; border: 0; padding: 0; text-align: left; color: var(--muted); font-size: 12px; white-space: nowrap; }
  button.h:hover { color: var(--text); }
  .right { text-align: right; justify-self: end; }
  .arrow { margin-left: 4px; font-size: 9px; }
  .name { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .fav { color: var(--accent); }
  .seen { color: var(--ok); font-weight: 600; }
  .part { color: var(--muted); font-size: 11px; }
  .t { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
</style>
