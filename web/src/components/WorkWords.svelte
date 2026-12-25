<script lang="ts">
  import Icon from './Icon.svelte'
  import { tagName } from '../lib/tagWords.svelte'
  import { hue, type Card } from '../lib/works'
  // Voices, circle and tags of a work, for under its title. The voices keep their row also when
  // nobody is known, so that the rows of cards beside each other line up. The tags take `rows` rows;
  // the grid gives all cards the same height (labelH in Browser).
  let { card, own = [], why = '', rows = 1 }: {
    card: Card
    own?: string[] // the user's own tags
    why?: string // said in place of the tags: why this work is offered
    rows?: number
  } = $props()
</script>

<div class="l cast">{#if card.cast.length}<Icon name="mic" size={12} /><span title={card.cast.join(', ')}>{card.cast.join(', ')}</span>{/if}</div>
{#if card.maker}<div class="l">{card.maker}</div>{/if}
{#if why}<div class="l why">{why}</div>
{:else if own.length || card.tags.length}
  <div class="pills" style="--rows:{rows}">
    {#each own as t (t)}<span class="mine">{tagName(t)}</span>{/each}
    {#each card.tags as t (t)}<span class="tinted" style="--h:{hue(t)}">{tagName(t)}</span>{/each}
  </div>
{/if}

<style>
  .l { flex: none; padding: 0 4px; margin-top: 2px; color: var(--muted); font-size: 12px; line-height: 16px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .cast { display: flex; align-items: center; gap: 4px; height: 16px; color: var(--text); }
  .cast span { overflow: hidden; text-overflow: ellipsis; }
  .why { color: var(--faint); }
  /* What does not fit in the row wraps out of sight. */
  .pills { flex: none; display: flex; flex-wrap: wrap; align-content: flex-start; gap: 4px; height: calc(var(--rows) * 22px - 4px); margin-top: 6px; padding: 0 4px; overflow: hidden; }
  .pills span { max-width: 100%; padding: 0 7px; border-radius: 999px; font-size: 11px; line-height: 18px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .mine { box-shadow: inset 0 0 0 1px var(--border-strong); color: var(--text); font-weight: 500; }
</style>
