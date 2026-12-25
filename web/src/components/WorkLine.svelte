<script lang="ts">
  import type { Entry } from '../lib/api'
  import { cardFor } from '../lib/sfw.svelte'
  import { tagName } from '../lib/tagWords.svelte'
  import { hue } from '../lib/works'
  import Icon from './Icon.svelte'

  // Voices and tags of a work on one line, for under its name in a list. The voices keep a place of
  // the same width in every row, so that the tags start below each other.
  let { entry }: { entry: Entry } = $props()
  const card = $derived(cardFor(entry))
</script>

<span class="line">
  <span class="cast">{#if card.cast.length}<Icon name="mic" size={12} /><span title={card.cast.join(', ')}>{card.cast.join(', ')}</span>{/if}</span>
  <span class="pills">{#each entry.tags ?? [] as t (t)}<span class="mine">{tagName(t)}</span>{/each}{#each card.tags as t (t)}<span class="tinted" style="--h:{hue(t)}">{tagName(t)}</span>{/each}</span>
</span>

<style>
  .line { display: flex; align-items: center; gap: 10px; height: 20px; min-width: 0; }
  .cast { flex: none; width: clamp(84px, 24%, 150px); display: flex; align-items: center; gap: 4px; color: var(--muted); font-size: 12px; }
  .cast span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  /* What does not fit wraps out of sight. */
  .pills { flex: 1; min-width: 0; display: flex; flex-wrap: wrap; gap: 4px; height: 18px; overflow: hidden; }
  .pills span { max-width: 100%; padding: 0 7px; border-radius: 999px; font-size: 11px; line-height: 18px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .mine { box-shadow: inset 0 0 0 1px var(--border-strong); color: var(--text); font-weight: 500; }
</style>
