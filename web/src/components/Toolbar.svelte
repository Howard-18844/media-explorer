<script lang="ts">
  import { msg, t as tx } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import type { LibraryView } from '../lib/api'
  import Breadcrumb from './Breadcrumb.svelte'
  import { translations } from '../lib/translate.svelte'
  import SfwButton from './SfwButton.svelte'
  import TopMore from './TopMore.svelte'
  import { uploads } from '../lib/uploads.svelte'
  const LIB_VIEWS: { v: LibraryView; label: string }[] = [
    { v: 'items', label: msg('Items') }, { v: 'folders', label: msg('Folders') }, { v: 'files', label: msg('All files') },
  ]
  let {
    path, error = $bindable(''), libName = '', libView = null, onLibView = () => {}, canBack, canForward, canUp,
    onBack, onForward, onUp, onGo, onTogglePreview,
    view, tileSize, onView, onSize, hoverSound, onToggleSound, onSettings, search = '', onSearch = () => {}, onSearchClear = () => {},
    filtersOpen = false, onFilters = () => {}, start = false, listing = false,
  }: {
    path: string; error?: string; libName?: string; libView?: LibraryView | null; onLibView?: (v: LibraryView) => void
    canBack: boolean; canForward: boolean; canUp: boolean
    onBack: () => void; onForward: () => void; onUp: () => void; onGo: (p: string) => void
    onTogglePreview: () => void
    view: 'grid' | 'details'; tileSize: number; onView: (v: 'grid' | 'details') => void; onSize: (n: number) => void
    hoverSound: boolean; onToggleSound: () => void; onSettings: () => void
    search?: string; onSearch?: (q: string) => void; onSearchClear?: () => void
    filtersOpen?: boolean; onFilters?: () => void
    start?: boolean // where a tab starts: a phone has no Back button there
    listing?: boolean // files are shown, as a grid or a list
  } = $props()
  let searchEl: HTMLInputElement | undefined = $state()
  export function focusSearch() { searchEl?.focus() }
  // Ctrl+F or "/" focuses search (outside text fields).
  function winKey(e: KeyboardEvent) {
    const t = e.target as HTMLElement | null
    const typing = !!t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.tagName === 'SELECT' || t.isContentEditable)
    if (((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'f') || (e.key === '/' && !typing)) {
      if (t?.closest?.('dialog,[role=dialog]')) return
      e.preventDefault()
      searchEl?.focus()
      searchEl?.select()
    }
  }
  function searchKey(e: KeyboardEvent) {
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      onSearchClear()
      searchEl?.blur()
    }
  }
</script>

<svelte:window onkeydown={winKey} />

<div class="toolbar" class:start class:searching={filtersOpen}>
  <button class="iconbtn back" aria-label={tx('Back')} title={tx('Back (Alt+Left)')} disabled={!canBack} onclick={onBack}>
    <svg viewBox="0 0 16 16"><path d="M13 8H3M7 4L3 8l4 4" /></svg>
  </button>
  <button class="iconbtn" aria-label={tx('Forward')} title={tx('Forward (Alt+Right)')} disabled={!canForward} onclick={onForward}>
    <svg viewBox="0 0 16 16"><path d="M3 8h10M9 4l4 4-4 4" /></svg>
  </button>
  <button class="iconbtn" aria-label={tx('Up')} title={tx('Up (Alt+Up)')} disabled={!canUp} onclick={onUp}>
    <svg viewBox="0 0 16 16"><path d="M8 13V3M4 7l4-4 4 4" /></svg>
  </button>
  <Breadcrumb {path} bind:error {libName} {onGo} />
  <div class="search" role="search">
    <svg viewBox="0 0 16 16" aria-hidden="true"><circle cx="7" cy="7" r="4.5" /><path d="M10.5 10.5L14 14" /></svg>
    <input bind:this={searchEl} type="search" placeholder={tx('Search')} aria-label={tx('Search')} value={search}
      oninput={(e) => onSearch(e.currentTarget.value)} onkeydown={searchKey} spellcheck="false" autocomplete="off" />
    {#if search}<button class="clear" aria-label={tx('Clear search')} onclick={() => { onSearchClear(); searchEl?.focus() }}><Icon name="close" size={12} /></button>{/if}
  </div>
  <button class="iconbtn" aria-label={tx('Search filters')} title={tx('Search by tag, voice actor, circle…')} aria-pressed={filtersOpen} onclick={onFilters}>
    <svg viewBox="0 0 16 16"><path d="M2 3.5h12L9.5 9v4l-3-1.5V9z" /></svg>
  </button>
  <button class="iconbtn tl" class:warn={translations.on && !!translations.problem} aria-pressed={translations.on}
    aria-label={translations.on ? tx('Show names as they are') : tx('Show Japanese names in Chinese')}
    title={translations.on ? (translations.problem ? tx('Translating: ') + translations.problem : tx('Showing Japanese names in traditional Chinese. Click to show them as they are.')) : tx('Show Japanese names in traditional Chinese (nothing is renamed)')}
    onclick={() => translations.toggle()}>訳</button>
  <SfwButton />
  {#if uploads.target}<button class="iconbtn" aria-label={tx('Upload files')} title={tx('Upload files')} onclick={() => uploads.pick()}><Icon name="upload" size={17} /></button>{/if}
  {#if libView}
    <div class="libview" role="group" aria-label={tx('Library view')}>
      {#each LIB_VIEWS as o (o.v)}
        <button aria-pressed={libView === o.v} onclick={() => onLibView(o.v)}>{tx(o.label)}</button>
      {/each}
    </div>
  {/if}
  {#if listing}
  <button class="iconbtn" aria-label={view === 'grid' ? tx('Switch to details view') : tx('Switch to grid view')}
    title={view === 'grid' ? tx('Details view') : tx('Grid view')} onclick={() => onView(view === 'grid' ? 'details' : 'grid')}>
    {#if view === 'grid'}
      <svg viewBox="0 0 16 16"><path d="M2 4h12M2 8h12M2 12h12" /></svg>
    {:else}
      <svg viewBox="0 0 16 16"><rect x="2" y="2" width="5" height="5" /><rect x="9" y="2" width="5" height="5" /><rect x="2" y="9" width="5" height="5" /><rect x="9" y="9" width="5" height="5" /></svg>
    {/if}
  </button>
  <input class="size" type="range" min="96" max="384" step="8" aria-label={tx('Thumbnail size')}
    value={tileSize} style="--pct:{((tileSize - 96) / 288) * 100}%" disabled={view !== 'grid'} oninput={(e) => onSize(Number(e.currentTarget.value))} />
  <button class="iconbtn" aria-label={hoverSound ? tx('Hover sound on') : tx('Hover sound off')}
    title={hoverSound ? tx('Hover sound on') : tx('Hover sound off')} onclick={onToggleSound}>
    {#if hoverSound}
      <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM11.5 5.5a3.5 3.5 0 010 5M13.5 3.5a6 6 0 010 9" /></svg>
    {:else}
      <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM11.5 6l3 4M14.5 6l-3 4" /></svg>
    {/if}
  </button>
  {/if}
  <TopMore {view} {listing} {onView} onPreview={onTogglePreview} />
  <button class="iconbtn gear" aria-label={tx('Settings')} title={tx('Settings')} onclick={onSettings}>
    <svg viewBox="0 0 16 16"><path stroke-linejoin="round" d="M12.68 6.55L14.5 6.88v2.24l-1.82.33-.35.84 1.06 1.52-1.58 1.58-1.52-1.06-.84.35-.33 1.82H6.88l-.33-1.82-.84-.35-1.52 1.06-1.58-1.58 1.06-1.52-.35-.84-1.82-.33V6.88l1.82-.33.35-.84-1.06-1.52 1.58-1.58 1.52 1.06.84-.35.33-1.82h2.24l.33 1.82.84.35 1.52-1.06 1.58 1.58-1.06 1.52z" /><circle cx="8" cy="8" r="2" /></svg>
  </button>
</div>

<style>
  .toolbar { display: flex; align-items: center; gap: 4px; height: 56px; padding: 0 12px; }
  .search { position: relative; flex: 0 1 340px; min-width: 140px; display: flex; align-items: center; margin: 0 8px; }
  .search svg { position: absolute; left: 11px; width: 15px; height: 15px; fill: none; stroke: var(--muted); stroke-width: 1.7; stroke-linecap: round; pointer-events: none; }
  .search input {
    width: 100%; height: 36px; padding: 0 30px 0 36px; border-radius: 999px; border: 1px solid transparent;
    background: var(--surface-3); color: var(--text);
  }
  .search input::-webkit-search-cancel-button { display: none; }
  .search input::placeholder { color: var(--muted); }
  .search input:hover { border-color: var(--border-strong); }
  .search input:focus { outline: none; border-color: var(--accent); box-shadow: 0 0 0 3px var(--accent-soft); }
  .clear { display: grid; place-items: center; padding: 0; position: absolute; right: 6px; width: 22px; height: 22px; border-radius: 50%; border: 0; background: var(--hover); color: var(--muted); line-height: 1; }
  .clear:hover { color: var(--text); }
  .size { width: 90px; }
  .libview { display: flex; flex: none; padding: 3px; gap: 2px; border-radius: 999px; background: var(--surface-3); }
  .libview button { background: transparent; border: 0; padding: 0 12px; height: 28px; border-radius: 999px; font-size: 13px; font-weight: 500; color: var(--muted); white-space: nowrap; }
  .libview button:hover { background: var(--hover); }
  .libview button[aria-pressed='true'] { background: var(--bg); color: var(--text); box-shadow: var(--shadow-sm); }
  .tl { font-size: 15px; font-weight: 500; color: var(--muted); }
  .tl[aria-pressed='true'] { background: var(--accent-soft); color: var(--accent-strong); }
  .tl.warn { box-shadow: inset 0 -2px 0 var(--danger); }
  /* A phone's top bar is Back, the title, More and Settings; in the tab Search the box instead of the title. */
  @media (max-width: 767px) {
    .toolbar > .iconbtn:not(.gear, .back), .size, .search, .start .back, .searching .back { display: none; }
    .toolbar { gap: 0; padding: 4px 6px; flex-wrap: wrap; height: auto; min-height: 52px; }
    .start { padding-left: 12px; }
    .back, .gear { width: 44px; height: 44px; }
    .searching .search { display: flex; flex: 1; margin: 0 4px 0 2px; }
    .search input { height: 42px; font-size: 16px; }
    .clear { width: 36px; height: 36px; right: 3px; background: none; }
    .searching > :global(.wrap) { display: none; }
    .libview { order: 12; flex: 1 0 100%; margin: 4px 0 2px; }
    .libview button { flex: 1; height: 38px; }
  }
</style>
