<script lang="ts">
  import { jaLang } from '../lib/i18n.svelte'
  import { t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { files } from '../lib/files.svelte'
  import { nameOf, tipOf } from '../lib/sfw.svelte'
  import { humanSize } from './Details.svelte'
  import RowThumb from './RowThumb.svelte'
  import Sheet from './Sheet.svelte'

  let { entries, onClose }: { entries: Entry[]; onClose: () => void } = $props()
  const SHOWN = 5
  const one = $derived(entries.length === 1)
  const about = (e: Entry) => (e.kind === 'dir' ? (e.count === undefined ? t('Folder') : e.count ? t(e.count === 1 ? '{n} item inside' : '{n} items inside', { n: e.count }) : t('Empty folder')) : humanSize(e.size))
</script>

<Sheet title={one ? t('Delete this folder?') : t('Delete {n} items?', { n: entries.length.toLocaleString() })} {onClose}
  hint={t('They go to the Delete folder of their own drive. You can put them back until you empty it.')}>
  <ul>
    {#each entries.slice(0, SHOWN) as e (e.path)}
      <li><RowThumb entry={e} /><span class="w"><span class="t" lang={jaLang(nameOf(e))} title={tipOf(e)}>{nameOf(e)}</span><small>{about(e)}</small></span></li>
    {/each}
  </ul>
  {#if entries.length > SHOWN}<p>{t('and {n} more', { n: (entries.length - SHOWN).toLocaleString() })}</p>{/if}
  {#snippet foot(close)}
    <button class="btn" onclick={close}>{t('Cancel')}</button>
    <button class="btn primary" data-first onclick={() => { const l = entries; onClose(); void files.delete(l) }}>{t('Delete')}</button>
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
