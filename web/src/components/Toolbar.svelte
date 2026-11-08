<script lang="ts">
  import type { LibraryView } from '../lib/api'
  import Breadcrumb from './Breadcrumb.svelte'
  const LIB_VIEWS: { v: LibraryView; label: string }[] = [
    { v: 'items', label: 'Items' }, { v: 'folders', label: 'Folders' }, { v: 'files', label: 'All files' },
  ]
  let {
    path, error = $bindable(''), libName = '', libView = null, onLibView = () => {}, canBack, canForward, canUp,
    onBack, onForward, onUp, onGo, onToggleTree, onTogglePreview, onLogout, username,
    view, tileSize, onView, onSize, hoverSound, onToggleSound, onSettings,
  }: {
    path: string; error?: string; libName?: string; libView?: LibraryView | null; onLibView?: (v: LibraryView) => void
    canBack: boolean; canForward: boolean; canUp: boolean
    onBack: () => void; onForward: () => void; onUp: () => void; onGo: (p: string) => void
    onToggleTree: () => void; onTogglePreview: () => void; onLogout: () => void; username: string
    view: 'grid' | 'details'; tileSize: number; onView: (v: 'grid' | 'details') => void; onSize: (n: number) => void
    hoverSound: boolean; onToggleSound: () => void; onSettings: () => void
  } = $props()
</script>

<div class="toolbar">
  <button class="iconbtn narrow" aria-label="Toggle folders" onclick={onToggleTree}>
    <svg viewBox="0 0 16 16"><path d="M2 4h12M2 8h12M2 12h12" /></svg>
  </button>
  <button class="iconbtn" aria-label="Back" title="Back (Alt+Left)" disabled={!canBack} onclick={onBack}>
    <svg viewBox="0 0 16 16"><path d="M13 8H3M7 4L3 8l4 4" /></svg>
  </button>
  <button class="iconbtn" aria-label="Forward" title="Forward (Alt+Right)" disabled={!canForward} onclick={onForward}>
    <svg viewBox="0 0 16 16"><path d="M3 8h10M9 4l4 4-4 4" /></svg>
  </button>
  <button class="iconbtn" aria-label="Up" title="Up (Alt+Up)" disabled={!canUp} onclick={onUp}>
    <svg viewBox="0 0 16 16"><path d="M8 13V3M4 7l4-4 4 4" /></svg>
  </button>
  <Breadcrumb {path} bind:error {libName} {onGo} />
  {#if libView}
    <div class="libview" role="group" aria-label="Library view">
      {#each LIB_VIEWS as o (o.v)}
        <button aria-pressed={libView === o.v} onclick={() => onLibView(o.v)}>{o.label}</button>
      {/each}
    </div>
  {/if}
  <button class="iconbtn" aria-label={view === 'grid' ? 'Switch to details view' : 'Switch to grid view'}
    title={view === 'grid' ? 'Details view' : 'Grid view'} onclick={() => onView(view === 'grid' ? 'details' : 'grid')}>
    {#if view === 'grid'}
      <svg viewBox="0 0 16 16"><path d="M2 4h12M2 8h12M2 12h12" /></svg>
    {:else}
      <svg viewBox="0 0 16 16"><rect x="2" y="2" width="5" height="5" /><rect x="9" y="2" width="5" height="5" /><rect x="2" y="9" width="5" height="5" /><rect x="9" y="9" width="5" height="5" /></svg>
    {/if}
  </button>
  <input class="size" type="range" min="96" max="384" step="8" aria-label="Thumbnail size"
    value={tileSize} disabled={view !== 'grid'} oninput={(e) => onSize(Number(e.currentTarget.value))} />
  <button class="iconbtn" aria-label={hoverSound ? 'Hover sound on' : 'Hover sound off'}
    title={hoverSound ? 'Hover sound on' : 'Hover sound off'} onclick={onToggleSound}>
    {#if hoverSound}
      <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM11.5 5.5a3.5 3.5 0 010 5M13.5 3.5a6 6 0 010 9" /></svg>
    {:else}
      <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM11.5 6l3 4M14.5 6l-3 4" /></svg>
    {/if}
  </button>
  <button class="iconbtn" aria-label="Settings" title="Settings" onclick={onSettings}>
    <svg viewBox="0 0 16 16"><circle cx="8" cy="8" r="2.2" /><path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4" /></svg>
  </button>
  <button class="iconbtn narrow" aria-label="Toggle preview" onclick={onTogglePreview}>
    <svg viewBox="0 0 16 16"><rect x="2" y="3" width="12" height="10" /><path d="M10 3v10" /></svg>
  </button>
  <button class="iconbtn" aria-label="Sign out {username}" title="Sign out" onclick={onLogout}>
    <svg viewBox="0 0 16 16"><path d="M6 2H3v12h3M10 5l3 3-3 3M13 8H6" /></svg>
  </button>
</div>

<style>
  .toolbar { display: flex; align-items: center; gap: 4px; padding: 6px 8px; background: var(--surface); border-bottom: 1px solid var(--border); }
  .size { width: 90px; }
  .libview { display: flex; flex: none; border: 1px solid var(--border); border-radius: var(--radius-sm); overflow: hidden; }
  .libview button { background: transparent; border: 0; padding: 0 10px; height: 30px; font-size: 13px; white-space: nowrap; }
  .libview button + button { border-left: 1px solid var(--border); }
  .libview button:hover { background: var(--hover); }
  .libview button[aria-pressed='true'] { background: var(--selected); }
  .narrow { display: none; }
  @media (max-width: 767px) {
    .narrow { display: inline-grid; }
    .size { display: none; }
  }
</style>
