<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { files } from '../lib/files.svelte'
  import DeleteDialog from './DeleteDialog.svelte'
  import FilesWindow from './FilesWindow.svelte'
  import NamesDialog from './NamesDialog.svelte'
  import RenameDialog from './RenameDialog.svelte'
  import UndoToast from './UndoToast.svelte'
  import UpDialog from './UpDialog.svelte'

  // Every window of the file actions; anything on the page opens them through lib/files.svelte.ts.
  const close = () => (files.ask = null)
</script>

{#if files.page}<FilesWindow onClose={() => (files.page = null)} />{/if}
{#if files.ask}
  {@const a = files.ask}
  {#if a.what === 'rename'}<RenameDialog entry={a.entries[0]} onClose={close} />
  {:else if a.what === 'names'}<NamesDialog entries={a.entries} onClose={close} />
  {:else if a.what === 'up'}<UpDialog entries={a.entries} onClose={close} />
  {:else}<DeleteDialog entries={a.entries} onClose={close} />{/if}
{/if}
{#if files.working}
  <div class="work" role="status"><span class="spin" aria-hidden="true"></span>{t('Working on it')}{#if files.working.total > 1}<span class="n">{t('{n} of {total}', { n: files.working.count.toLocaleString(), total: files.working.total.toLocaleString() })}</span>{/if}</div>
{/if}
{#if files.said && !files.page && !files.working}{#key files.said.seq}<UndoToast said={files.said} />{/key}{/if}

<style>
  .work {
    position: fixed; z-index: 66; left: 50%; bottom: calc(var(--bar-h) + 14px); translate: -50% 0; display: flex; align-items: center; gap: 10px; min-height: 48px; padding: 0 18px; white-space: nowrap;
    border-radius: var(--radius); background: var(--text); color: var(--bg); font-size: 13px; font-weight: 500; box-shadow: var(--shadow); animation: me-open 0.24s var(--ease-out);
  }
  .n { opacity: 0.75; font-weight: 400; font-variant-numeric: tabular-nums; }
  .spin { width: 14px; height: 14px; border: 2px solid currentColor; border-right-color: transparent; border-radius: 50%; animation: spin 0.8s linear infinite; }
  @keyframes spin { to { rotate: 1turn; } }
  :global(.app:has(.sb)) .work { bottom: calc(var(--bar-h) + 78px); }
  @media (max-width: 767px) { .work, :global(.app:has(.sb)) .work { bottom: calc(168px + env(safe-area-inset-bottom)); } }
</style>
