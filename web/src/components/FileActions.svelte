<script lang="ts">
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
{#if files.said && !files.page}{#key files.said.seq}<UndoToast said={files.said} />{/key}{/if}
