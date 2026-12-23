<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  // Previous and next among the files of the same sort.
  import Icon from './Icon.svelte'

  let { place, onStep }: { place: { index: number; count: number }; onStep: (by: number) => void } = $props()
</script>

{#if place.count > 1}
  <span>
    <button class="iconbtn" aria-label={t('Previous file')} title={t('Previous file')} disabled={place.index === 0} onclick={() => onStep(-1)}><Icon name="left" /></button>
    <span class="num">{place.index + 1} / {place.count}</span>
    <button class="iconbtn" aria-label={t('Next file')} title={t('Next file')} disabled={place.index === place.count - 1} onclick={() => onStep(1)}><Icon name="chevron" /></button>
  </span>
{/if}

<style>
  span { display: flex; align-items: center; gap: 2px; }
  .iconbtn { width: 40px; height: 40px; }
  .num { color: var(--muted); font-size: 13px; font-variant-numeric: tabular-nums; white-space: nowrap; padding: 0 4px; }
</style>
