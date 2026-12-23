<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  // The text and PDF files of a folder page, under its tracks.
  import type { Entry } from '../lib/api'
  import { docs, isDoc } from '../lib/docs.svelte'
  import { nameOf, tipOf } from '../lib/sfw.svelte'
  import Icon from './Icon.svelte'

  let { list }: { list: Entry[] } = $props()
  const shown = $derived(list.filter(isDoc))
</script>

{#if shown.length}
  <details>
    <summary><span class="chev"><Icon name="chevron" size={14} /></span>{t('Text and documents')} <span class="n">{shown.length}</span></summary>
    <ul>
      {#each shown as e (e.path)}
        <li><button disabled={!!e.offline} title={tipOf(e)} onclick={() => docs.show(e, shown)}>{nameOf(e)}</button></li>
      {/each}
    </ul>
  </details>
{/if}

<style>
  details { margin-top: 16px; }
  summary { display: flex; align-items: center; gap: 10px; min-height: 44px; cursor: pointer; font-weight: 600; list-style: none; }
  summary::-webkit-details-marker { display: none; }
  .chev { display: grid; place-items: center; width: 28px; color: var(--muted); }
  .chev :global(.ic) { transition: transform 0.2s var(--ease-out); }
  details[open] .chev :global(.ic) { transform: rotate(90deg); }
  .n { color: var(--muted); font-weight: 400; font-size: 13px; }
  ul { list-style: none; margin: 0; padding: 0; border-top: 1px solid var(--border); }
  li { border-bottom: 1px solid var(--border); }
  button { display: block; width: 100%; min-height: 44px; padding: 8px 8px 8px 38px; border: 0; background: transparent; color: inherit; text-align: left; overflow-wrap: anywhere; }
  button:hover { background: var(--hover); }
</style>
