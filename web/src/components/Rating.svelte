<script lang="ts">
  import Icon from './Icon.svelte'
  // The stars buyers gave, with the average and how many did.
  let { rating, votes = 0 }: { rating: number; votes?: number } = $props()
  const count = $derived(votes ? votes.toLocaleString('en') : '')
</script>

<span class="rating" title="DLsite: {rating.toFixed(2)} of 5{count ? ` from ${count} ratings` : ''}">
  <span class="five" aria-hidden="true">
    {#each [0, 1, 2, 3, 4] as i (i)}
      <span class="one"><Icon name="star" size={14} /><span class="lit" style="width:{Math.max(0, Math.min(1, rating - i)) * 100}%"><Icon name="star" size={14} fill /></span></span>
    {/each}
  </span>
  <span class="say">Rated </span><b>{rating.toFixed(votes ? 2 : 1)}</b>{#if count}<span>({count})<span class="say"> ratings</span></span>{/if}
</span>

<style>
  .rating { display: inline-flex; align-items: center; gap: 6px; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .five { display: inline-flex; gap: 1px; color: var(--faint); }
  .one { position: relative; }
  .lit { position: absolute; inset: 0 auto 0 0; overflow: hidden; color: var(--accent); }
  b { color: var(--text); font-weight: 600; }
  .say { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
</style>
