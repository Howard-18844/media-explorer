<script lang="ts">
  import { FAVORITES, HISTORY, PLAYLISTS } from '../lib/nav'
  import { canKeep, openKept } from '../lib/offline'
  // The three lists of the tab My list.
  let { loc, onGo }: { loc: string; onGo: (loc: string) => void } = $props()
  const OPTS = [{ v: FAVORITES, label: 'Favourites' }, { v: PLAYLISTS, label: 'Playlists' }, { v: HISTORY, label: 'History' }]
</script>

<div class="seg" role="group" aria-label="My list">
  {#each OPTS as o (o.v)}<button aria-pressed={loc === o.v} data-go={o.v} onclick={() => { if (loc !== o.v) onGo(o.v) }}>{o.label}</button>{/each}
  {#if canKeep}<button onclick={openKept}>On this phone</button>{/if}
</div>

<style>
  .seg { flex: none; align-self: flex-start; display: flex; gap: 2px; margin: 14px clamp(16px, 4vw, 40px) 4px; padding: 3px; border-radius: 999px; background: var(--surface-3); }
  button { height: 30px; padding: 0 16px; border: 0; border-radius: 999px; background: none; color: var(--muted); font-size: 13px; font-weight: 500; white-space: nowrap; }
  button:hover { background: var(--hover); }
  button[aria-pressed='true'] { background: var(--bg); color: var(--text); box-shadow: var(--shadow-sm); }
  @media (max-width: 767px) {
    .seg { align-self: stretch; margin: 4px 14px 6px; }
    button { flex: 1; height: 38px; padding: 0; font-size: 14px; }
  }
</style>
