<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { actions } from '../lib/actions.svelte'
  // The user's own rating; the same star again takes it away.
  let { entry, say = t }: { entry: Entry; say?: (s: string) => string } = $props()
  const n = $derived(entry.stars ?? 0)
</script>

<div class="stars" role="group" aria-label="{say('Your rating')}: {n ? n + ' / 5' : say('none')}">
  {#each [1, 2, 3, 4, 5] as i (i)}
    <button class:on={i <= n} aria-pressed={i === n} aria-label={i === n ? `${i} / 5. ${say('Remove the rating')}` : `${i} / 5`}
      title={i === n ? say('Remove the rating') : `${i} / 5`} onclick={() => actions.rate(entry, i === n ? 0 : i)}>
      <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M8 2l1.8 3.8 4.2.5-3.1 2.9.8 4.1L8 11.3l-3.7 2 .8-4.1L2 6.3l4.2-.5z" /></svg>
    </button>
  {/each}
</div>

<style>
  svg { transition: scale 0.35s var(--ease-out), fill 0.2s; }
  button:active svg { scale: 0.7; transition-duration: 0.06s; }
  .stars { display: inline-flex; align-items: center; }
  button { width: 32px; height: 36px; padding: 0; display: grid; place-items: center; border: 0; background: transparent; color: var(--faint); }
  button svg { width: 18px; height: 18px; fill: none; stroke: currentColor; stroke-width: 1.4; stroke-linejoin: round; }
  button.on { color: var(--accent); }
  button.on svg { fill: currentColor; }
  button:hover { color: var(--accent-strong); }
</style>
