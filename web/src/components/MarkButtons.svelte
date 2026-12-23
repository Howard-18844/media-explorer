<script lang="ts" module>
  import type { Entry } from '../lib/api'
  export type Mark = 'watched' | 'favorite'
  export type OnMark = (kind: Mark, entries: Entry[], on: boolean) => void
</script>

<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  // The watched and favourite toggles of one entry.
  let { entry, onMark, compact = false, say = (s) => s }: { entry: Entry; onMark: OnMark; compact?: boolean; say?: (s: string) => string } = $props()
  const canWatch = $derived(entry.kind === 'dir' || entry.kind === 'video' || entry.kind === 'audio')
  const partly = $derived(entry.kind === 'dir' && !entry.watched && !!entry.watchedCount)
</script>

<div class="marks" class:compact>
  {#if canWatch}
    <button class="m" aria-pressed={!!entry.watched} title={say(entry.watched ? 'Mark as not watched' : 'Mark as watched')}
      aria-label={say(entry.watched ? 'Watched. Mark as not watched' : 'Mark as watched')} onclick={() => onMark('watched', [entry], !entry.watched)}>
      <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3 8.5l3.2 3.2L13 4.8" /></svg>
      {#if !compact}<span>{entry.watched ? t('Watched') : partly ? t('Watched {n}/{total}', { n: entry.watchedCount ?? 0, total: entry.mediaCount ?? 0 }) : t('Mark watched')}</span>{/if}
    </button>
  {/if}
  <button class="m fav" aria-pressed={!!entry.favorite} title={say(entry.favorite ? 'Remove from favourites' : 'Add to favourites')}
    aria-label={say(entry.favorite ? 'Favourite. Remove from favourites' : 'Add to favourites')} onclick={() => onMark('favorite', [entry], !entry.favorite)}>
    <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 13.5S2.5 10.2 2.5 6.3A2.8 2.8 0 018 5a2.8 2.8 0 015.5 1.3C13.5 10.2 8 13.5 8 13.5z" /></svg>
    {#if !compact}<span>{t('Favourite')}</span>{/if}
  </button>
</div>

<style>
  .m svg { transition: scale 0.35s var(--ease-out), fill 0.2s; }
  .m:active svg { scale: 0.7; transition-duration: 0.06s; }
  .marks { display: flex; flex-wrap: wrap; gap: 8px; }
  .m {
    display: inline-flex; align-items: center; gap: 8px; height: 36px; padding: 0 14px; border-radius: 999px; font-weight: 600;
    border: 1px solid var(--border-strong); background: transparent; color: inherit;
  }
  .m:hover { background: var(--hover); }
  .m svg { width: 16px; height: 16px; fill: none; stroke: currentColor; stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; }
  .m[aria-pressed='true'] { border-color: transparent; background: color-mix(in srgb, var(--ok) 20%, transparent); color: var(--ok); }
  .m.fav[aria-pressed='true'] { background: color-mix(in srgb, var(--danger) 20%, transparent); color: var(--danger); }
  .m.fav[aria-pressed='true'] svg { fill: currentColor; }
  .compact { flex-wrap: nowrap; gap: 2px; }
  .compact .m { width: 36px; padding: 0; justify-content: center; border-color: transparent; }
  .compact .m[aria-pressed='true'] { background: transparent; }
</style>
