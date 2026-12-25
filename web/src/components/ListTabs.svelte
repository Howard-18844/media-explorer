<script lang="ts">
  import { msg, t } from '../lib/i18n.svelte'
  import { BOOKMARKS, FAVORITES, HISTORY, PLAYLISTS, STATS } from '../lib/nav'
  import { canKeep, openKept } from '../lib/offline'
  import Segmented from './Segmented.svelte'
  // The lists of the tab My list.
  let { loc, onGo }: { loc: string; onGo: (loc: string) => void } = $props()
  const OPTS = [{ v: FAVORITES, label: msg('Favourites') }, { v: PLAYLISTS, label: msg('Playlists') }, { v: HISTORY, label: msg('History') }, { v: BOOKMARKS, label: msg('Bookmarks') }]
</script>

<div class="tabs">
  <Segmented options={OPTS} value={loc} label={t('My list')} onPick={onGo} links />
  <div class="more">
    <button type="button" class="btn kept" onclick={() => onGo(STATS)}>{t('Statistics')}</button>
    {#if canKeep}<button type="button" class="btn kept" onclick={openKept}>{t('On this phone')}</button>{/if}
  </div>
</div>

<style>
  .tabs { flex: none; display: flex; flex-direction: column; margin: 14px clamp(16px, 4vw, 40px) 4px; }
  .more { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 6px; }
  .kept { min-height: 40px; }
  @media (max-width: 767px) { .tabs { margin: 4px 14px 6px; } }
</style>
