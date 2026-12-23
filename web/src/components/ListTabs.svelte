<script lang="ts">
  import { msg, t } from '../lib/i18n.svelte'
  import { FAVORITES, HISTORY, PLAYLISTS } from '../lib/nav'
  import { canKeep, openKept } from '../lib/offline'
  import Segmented from './Segmented.svelte'
  // The three lists of the tab My list.
  let { loc, onGo }: { loc: string; onGo: (loc: string) => void } = $props()
  const OPTS = [{ v: FAVORITES, label: msg('Favourites') }, { v: PLAYLISTS, label: msg('Playlists') }, { v: HISTORY, label: msg('History') }]
</script>

<div class="tabs">
  <Segmented options={OPTS} value={loc} label={t('My list')} onPick={onGo} links />
  {#if canKeep}<button class="btn kept" onclick={openKept}>{t('On this phone')}</button>{/if}
</div>

<style>
  .tabs { flex: none; display: flex; flex-direction: column; margin: 14px clamp(16px, 4vw, 40px) 4px; }
  .kept { align-self: flex-start; min-height: 40px; margin-top: 6px; }
  @media (max-width: 767px) { .tabs { margin: 4px 14px 6px; } }
</style>
