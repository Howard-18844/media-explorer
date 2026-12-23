<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import type { Entry } from '../lib/api'
  import { actions, canQueue } from '../lib/actions.svelte'
  import { files } from '../lib/files.svelte'
  import { humanSize } from './Details.svelte'
  import Icon from './Icon.svelte'

  // What can be done with the selected files, over the bottom of their list.
  let { entries, picking, all, onPick, onAll, onClose }: {
    entries: Entry[]
    picking: boolean
    all: boolean // everything is selected
    onPick: () => void
    onAll: () => void
    onClose: () => void
  } = $props()

  const size = $derived(entries.reduce((s, e) => s + (e.kind === 'dir' ? 0 : e.size), 0))
  const queue = $derived(entries.filter(canQueue))
  const none = $derived(entries.length === 0)
  const away = $derived(entries.length > 0 && entries.every((e) => e.offline))
</script>

<div class="sb" role="toolbar" aria-label={t('Selected files')}>
  <button class="x" aria-label={t('Clear the selection')} title={t('Clear the selection')} onclick={onClose}><Icon name="close" size={15} /></button>
  <span class="n" aria-live="polite">{none ? t('Tap what you want') : t('{n} selected', { n: entries.length.toLocaleString() })}{#if size}<small>{humanSize(size)}</small>{/if}</span>
  <span class="gap"></span>
  {#if !all && (picking || entries.length > 1)}<button class="a" onclick={onAll}><Icon name="rows" size={17} /><span>{t('All')}</span></button>{/if}
  {#if !picking}<button class="a touch" onclick={onPick}><Icon name="check" size={17} /><span>{t('Several')}</span></button>{/if}
  {#if queue.length}<button class="a playlist" onclick={() => (actions.addTo = queue)}><Icon name="plus" size={17} /><span>{t('Playlist')}</span></button>{/if}
  {#if files.allowed}
    <button class="a" disabled={none || away} title={away ? t('The drive is not connected') : t('Rename (F2)')} onclick={() => files.start('rename', entries)}><Icon name="edit" size={17} /><span>{t('Rename')}</span></button>
    <button class="a" disabled={none || away} title={away ? t('The drive is not connected') : t('Move up one level')} onclick={() => files.start('up', entries)}><Icon name="moveUp" size={17} /><span>{t('Move up')}</span></button>
    <button class="a" disabled={none || away} title={away ? t('The drive is not connected') : t('Move to the Delete folder (Del)')} onclick={() => files.start('delete', entries)}><Icon name="trash" size={17} /><span>{t('Delete')}</span></button>
  {/if}
</div>

<style>
  .sb {
    position: absolute; z-index: 20; left: 50%; bottom: 12px; translate: -50% 0; display: flex; align-items: center; gap: 2px; max-width: calc(100% - 24px); padding: 4px 6px;
    background: var(--surface-3); border: 1px solid var(--border-strong); border-radius: 999px; box-shadow: var(--shadow); animation: rise 0.2s var(--ease-out);
  }
  @keyframes rise { from { opacity: 0; transform: translateY(10px); } }
  .n { padding: 0 10px 0 4px; font-size: 13px; font-weight: 600; white-space: nowrap; font-variant-numeric: tabular-nums; }
  small { margin-left: 8px; font-size: 12px; font-weight: 400; color: var(--muted); }
  button { display: inline-flex; align-items: center; justify-content: center; gap: 8px; height: 40px; border: 0; border-radius: 999px; background: transparent; color: var(--text); font-size: 13px; font-weight: 500; white-space: nowrap; }
  button:hover:not(:disabled) { background: var(--hover); }
  button:active:not(:disabled) { background: var(--selected); }
  .x { flex: none; width: 40px; color: var(--muted); }
  .a { padding: 0 12px; }
  .a :global(.ic) { color: var(--muted); }
  .touch { display: none; }
  @media (pointer: coarse) { .touch { display: inline-flex; } }
  @media (max-width: 1240px) and (min-width: 768px) { .playlist { display: none; } }
  @media (max-width: 639px) {
    .sb { left: 0; right: 0; bottom: 0; translate: none; max-width: none; padding: 4px 6px 6px; gap: 0; border-width: 1px 0 0; border-radius: 0; box-shadow: none; }
    .n { display: grid; padding: 0 4px 0 0; line-height: 1.25; }
    small { margin: 0; }
    .gap { flex: 1; }
    .a { flex: 0 1 60px; flex-direction: column; gap: 3px; height: 48px; padding: 0 2px; border-radius: var(--radius-sm); font-size: 11px; }
    .playlist { display: none; }
  }
</style>
