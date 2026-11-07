<script lang="ts">
  import Breadcrumb from './Breadcrumb.svelte'
  let {
    path, error = $bindable(''), canBack, canForward, canUp,
    onBack, onForward, onUp, onGo, onToggleTree, onTogglePreview, onLogout, username,
    view, tileSize, onView, onSize,
  }: {
    path: string; error?: string; canBack: boolean; canForward: boolean; canUp: boolean
    onBack: () => void; onForward: () => void; onUp: () => void; onGo: (p: string) => void
    onToggleTree: () => void; onTogglePreview: () => void; onLogout: () => void; username: string
    view: 'grid' | 'details'; tileSize: number; onView: (v: 'grid' | 'details') => void; onSize: (n: number) => void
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
  <Breadcrumb {path} bind:error {onGo} />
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
  <button class="iconbtn" aria-label="Hover sound" title="Hover sound" disabled>
    <svg viewBox="0 0 16 16"><path d="M2 6h3l4-3v10l-4-3H2zM12 5.5a3.5 3.5 0 010 5" /></svg>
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
  .narrow { display: none; }
  @media (max-width: 767px) {
    .narrow { display: inline-grid; }
    .size { display: none; }
  }
</style>
