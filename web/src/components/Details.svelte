<script lang="ts" module>
  import { locale } from '../lib/i18n.svelte'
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
  const DAY = $derived(new Intl.DateTimeFormat(locale(), { year: 'numeric', month: '2-digit', day: '2-digit' }))
  const TIME = $derived(new Intl.DateTimeFormat(locale(), { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }))
  const FULL = $derived(new Intl.DateTimeFormat(locale(), { dateStyle: 'full', timeStyle: 'short' }))
</script>

<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import Icon from './Icon.svelte'
  import { nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import type { Entry } from '../lib/api'
  import type { Sel } from '../lib/selection'
  import type { SortBy } from '../lib/sort'
  import { COL_GAP, detailColumns, gridColumns, ROW_PAD, type ListKind } from '../lib/columns'
  import Grid from './Grid.svelte'
  import RowThumb from './RowThumb.svelte'
  import WorkLine from './WorkLine.svelte'

  let {
    items, full = false, sel = $bindable(), list = 'folder', picking = false, tail = 0, sortBy, order, onSort, onOpen, onContext,
  }: {
    items: Entry[]
    full?: boolean // a line for the voices and tags of works
    list?: ListKind
    picking?: boolean // taps add to the selection
    tail?: number
    sel: Sel
    sortBy: SortBy
    order: 'asc' | 'desc'
    onSort: (by: SortBy) => void
    onOpen: (e: Entry, forceFolder: boolean) => void
    onContext: (x: number, y: number, e: Entry) => void
  } = $props()

  let box: HTMLDivElement
  let width = $state(720)
  onMount(() => {
    const measure = () => (width = box.clientWidth)
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(box)
    return () => ro.disconnect()
  })
  // On a phone a row has two lines instead of columns.
  const slim = $derived(width < 560)
  // Columns nothing here has a value for leave their place to the names.
  const sized = $derived(items.some((e) => e.kind !== 'dir'))
  const pictured = $derived(items.some((e) => e.width && e.height))
  const cols = $derived(detailColumns(list, width - 10).filter((c) => (c.id !== 'size' || sized) && (c.id !== 'resolution' || pictured))) // 10: the scrollbar
  const template = $derived(gridColumns(cols))

  let grid: Grid | undefined = $state()
  export function reveal(i: number) { grid?.reveal(i) }
  export function getScroll(): number { return grid?.getScroll() ?? 0 }
  export function setScroll(y: number) { grid?.setScroll(y) }

  const KINDS = $derived({ dir: t('Folder'), video: t('Video'), audio: t('Audio'), image: t('Picture'), subtitle: t('Subtitles'), other: t('File') })
  function type(e: Entry): string {
    if (e.kind === 'dir') return KINDS.dir
    const at = e.name.lastIndexOf('.')
    const ext = at > 0 ? e.name.slice(at + 1) : ''
    return ext && ext.length <= 5 ? ext.toUpperCase() : KINDS[e.kind]
  }
  const words = (e: Entry) =>
    [
      type(e), e.durationMs ? duration(e.durationMs) : '', e.kind === 'dir' ? '' : humanSize(e.size), e.mtime ? DAY.format(e.mtime) : '',
      list === 'below' || list === 'library' ? sfw.beside(e.path, e.location) : '',
    ].filter(Boolean).join(' · ')
  // The button opens the menu a mouse gets with its other button.
  function more(e: MouseEvent) {
    e.currentTarget!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: e.clientX, clientY: e.clientY }))
  }
</script>

{#snippet name(e: Entry)}
  <span class="words">
    <span class="t main" lang={jaLang(nameOf(e))} title={tipOf(e)}>{nameOf(e)}</span>
    {#if e.favorite}<span class="fav" role="img" aria-label={t('Favourite')}><Icon name="heart" size={13} fill /></span>{/if}
    {#if e.watched}<span class="seen" role="img" aria-label={t('Watched')}><Icon name="check" size={14} /></span>{:else if e.watchedCount}<span class="part">{e.watchedCount}/{e.mediaCount}</span>{/if}
  </span>
{/snippet}

<div class="fill" bind:this={box}>
  <Grid bind:this={grid} {items} bind:sel {picking} {tail} rowsMode rowH={(slim ? 60 : 48) + (full ? 20 : 0)} headerH={slim ? 0 : 32} label={t('Files')} {onOpen} {onContext} header={slim ? undefined : head}>
    {#snippet cell({ entry: e })}
      {#if slim}
        <div class="row slim" class:offline={e.offline}>
          <RowThumb entry={e} />
          <span class="two">{@render name(e)}<span class="t sub">{words(e)}{e.offline ? t(' · offline') : ''}</span>{#if full && e.work}<WorkLine entry={e} />{/if}</span>
          <button class="more" aria-label={t('More for {name}', { name: nameOf(e) })} tabindex="-1" onpointerdown={(ev) => ev.stopPropagation()}
            ondblclick={(ev) => ev.stopPropagation()} onclick={more}><Icon name="dots" size={18} /></button>
        </div>
      {:else}
        <div class="row" class:offline={e.offline} style="grid-template-columns:{template}; column-gap:{COL_GAP}px; padding:0 {ROW_PAD}px">
          {#each cols as c (c.id)}
            {#if c.id === 'name'}<span class="name"><RowThumb entry={e} />{#if list === 'below'}<span class="two">{@render name(e)}{#if e.location}<span class="t sub" title={sfw.beside(e.path, e.location)}>{sfw.beside(e.path, e.location)}</span>{/if}{#if full && e.work}<WorkLine entry={e} />{/if}</span>{:else if full && e.work}<span class="two">{@render name(e)}<WorkLine entry={e} /></span>{:else}{@render name(e)}{/if}</span>
            {:else if c.id === 'kind'}<span class="t dim">{type(e)}</span>
            {:else if c.id === 'duration'}<span class="t right">{e.durationMs ? duration(e.durationMs) : ''}</span>
            {:else if c.id === 'size'}<span class="t right dim">{e.kind === 'dir' ? '' : humanSize(e.size)}</span>
            {:else if c.id === 'mtime' || c.id === 'added'}
              {@const at = c.id === 'mtime' ? e.mtime : e.added}
              <span class="t dim" title={at ? FULL.format(at) : ''}>{at ? DAY.format(at) : ''}{#if at}<small>{TIME.format(at)}</small>{/if}</span>
            {:else if c.id === 'resolution'}<span class="t dim">{e.width && e.height ? `${e.width}×${e.height}` : ''}</span>
            {:else}<span class="t dim">{sfw.beside(e.path, e.location)}{e.offline ? t(' · offline') : ''}</span>{/if}
          {/each}
        </div>
      {/if}
    {/snippet}
  </Grid>
</div>

{#snippet head()}
  <div class="row hrow" style="grid-template-columns:{template}; column-gap:{COL_GAP}px; padding:0 {ROW_PAD}px">
    {#each cols as c (c.id)}
      {#if c.by}
        {@const by = c.by}
        <button class="h" class:right={c.right} class:on={sortBy === by} onclick={() => onSort(by)} aria-label={t('Sort by {name}', { name: t(c.label) })}>
          {t(c.label)}{#if sortBy === by}<span class="arrow" class:up={order === 'asc'}><Icon name="chevron" size={10} /></span>{/if}
        </button>
      {:else}
        <span class="h">{t(c.label)}</span>
      {/if}
    {/each}
  </div>
{/snippet}

<style>
  .fill { flex: 1; min-height: 0; display: flex; flex-direction: column; }
  .row { display: grid; align-items: center; height: 100%; font-variant-numeric: tabular-nums; font-size: 13px; }
  .row.offline { opacity: 0.45; }
  .hrow { height: 32px; }
  .h { display: inline-flex; align-items: center; gap: 4px; min-width: 0; background: transparent; border: 0; padding: 4px 0; text-align: left; color: var(--muted); font-size: 12px; font-weight: 500; white-space: nowrap; }
  button.h:hover, .h.on { color: var(--text); }
  .right { justify-self: end; text-align: right; }
  .arrow { display: block; transform: rotate(90deg); }
  .arrow.up { transform: rotate(-90deg); }
  .name { display: flex; align-items: center; gap: 12px; min-width: 0; }
  .words { display: flex; align-items: center; gap: 8px; min-width: 0; }
  .main { font-size: 14px; }
  .dim { color: var(--muted); }
  small { margin-left: 6px; font-size: 12px; color: var(--faint); }
  .fav { color: var(--accent); }
  .seen { color: var(--ok); }
  .part { flex: none; color: var(--muted); font-size: 11px; }
  .t { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
  .slim { display: flex; gap: 12px; padding: 0 4px 0 12px; }
  .two { flex: 1; min-width: 0; display: grid; gap: 1px; }
  .sub { color: var(--muted); font-size: 12px; }
  .more { flex: none; display: grid; place-items: center; width: 40px; height: 40px; padding: 0; border: 0; border-radius: 999px; background: transparent; color: var(--muted); }
</style>
