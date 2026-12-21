<script lang="ts">
  import Icon from './Icon.svelte'
  import { hue, type Card } from '../lib/works'
  // Circle, voices and a few tags of a work, a line each, for under its title. Every line keeps to
  // one row: the grid gives all cards the same height (WORDS_H).
  let { card, own = [], why = '' }: {
    card: Card
    own?: string[] // the user's own tags
    why?: string // said in place of the tags: why this work is offered
  } = $props()
</script>

{#if card.maker}<div class="l">{card.maker}</div>{/if}
{#if card.cast.length}<div class="l cast"><Icon name="mic" size={12} /><span>{card.cast.join(', ')}</span></div>{/if}
{#if why}<div class="l why">{why}</div>
{:else if own.length || card.tags.length}
  <div class="pills">
    {#each own as t (t)}<span class="mine">{t}</span>{/each}
    {#each card.tags as t (t)}<span class="tinted" style="--h:{hue(t)}">{t}</span>{/each}
  </div>
{/if}

<style>
  .l { flex: none; padding: 0 2px; margin-top: 2px; color: var(--muted); font-size: 12px; line-height: 16px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .cast { display: flex; align-items: center; gap: 4px; }
  .cast span { overflow: hidden; text-overflow: ellipsis; }
  .why { color: var(--faint); }
  /* What does not fit in the row wraps out of sight. */
  .pills { flex: none; display: flex; flex-wrap: wrap; gap: 4px; height: 18px; margin-top: 6px; padding: 0 1px; overflow: hidden; }
  .pills span { max-width: 100%; padding: 0 7px; border-radius: 999px; font-size: 11px; line-height: 18px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .mine { box-shadow: inset 0 0 0 1px var(--border-strong); color: var(--text); font-weight: 500; }
</style>
