<script lang="ts">
  import type { Entry } from '../lib/api'
  import { files } from '../lib/files.svelte'
  import { nameOf, tipOf } from '../lib/sfw.svelte'
  import { humanSize } from './Details.svelte'
  import RowThumb from './RowThumb.svelte'
  import Sheet from './Sheet.svelte'

  let { entries, onClose }: { entries: Entry[]; onClose: () => void } = $props()
  const SHOWN = 5
  const one = $derived(entries.length === 1)
  const about = (e: Entry) => (e.kind === 'dir' ? (e.count === undefined ? 'Folder' : e.count ? `${e.count} ${e.count === 1 ? 'item' : 'items'} inside` : 'Empty folder') : humanSize(e.size))
</script>

<Sheet title={one ? 'Delete this folder?' : `Delete ${entries.length.toLocaleString()} items?`} {onClose}
  hint="They go to the Delete folder of their own drive. You can put them back until you empty it.">
  <ul>
    {#each entries.slice(0, SHOWN) as e (e.path)}
      <li><RowThumb entry={e} /><span class="w"><span class="t" title={tipOf(e)}>{nameOf(e)}</span><small>{about(e)}</small></span></li>
    {/each}
  </ul>
  {#if entries.length > SHOWN}<p>and {(entries.length - SHOWN).toLocaleString()} more</p>{/if}
  {#snippet footer(close)}
    <button class="btn" onclick={close}>Cancel</button>
    <button class="btn primary" data-first onclick={() => { const l = entries; onClose(); void files.delete(l) }}>Delete</button>
  {/snippet}
</Sheet>

<style>
  ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 10px; }
  li { display: flex; align-items: center; gap: 12px; min-width: 0; }
  .w { display: grid; min-width: 0; }
  .t { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small, p { color: var(--muted); font-size: 12px; font-variant-numeric: tabular-nums; }
  p { margin: 12px 0 0 60px; }
</style>
