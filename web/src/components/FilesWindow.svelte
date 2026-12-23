<script lang="ts">
  import { msg, t as tx } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { files, type Page } from '../lib/files.svelte'
  import { setOverlay } from '../lib/overlay'
  import ChangesList from './ChangesList.svelte'
  import DeletedList from './DeletedList.svelte'
  import DupesList from './DupesList.svelte'
  import Icon, { type IconName } from './Icon.svelte'
  import UndoToast from './UndoToast.svelte'

  // Deleted files, copies and what was changed lately, in one window.
  let { onClose }: { onClose: () => void } = $props()
  const TABS: { v: Page; label: string; icon: IconName }[] = [
    { v: 'deleted', label: msg('Deleted files'), icon: 'trash' },
    { v: 'dupes', label: msg('Duplicates'), icon: 'copies' },
    { v: 'changes', label: msg('Recent changes'), icon: 'undo' },
  ]
  let dlg: HTMLDialogElement
  let gone = false
  const opener = document.activeElement as HTMLElement | null
  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('[role=tab][aria-selected=true]')?.focus()
    return () => { gone = true; setOverlay(false); if (opener?.isConnected) opener.focus({ preventScroll: true }); if (dlg.open) dlg.close() }
  })
  function tabKey(e: KeyboardEvent) {
    const i = TABS.findIndex((t) => t.v === files.page)
    const step = e.key === 'ArrowDown' || e.key === 'ArrowRight' ? 1 : e.key === 'ArrowUp' || e.key === 'ArrowLeft' ? -1 : 0
    if (!step) return
    e.preventDefault()
    files.page = TABS[(i + step + TABS.length) % TABS.length].v
    queueMicrotask(() => dlg.querySelector<HTMLElement>('[role=tab][aria-selected=true]')?.focus())
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-label={tx('Clean up')} onclose={() => { if (!gone) onClose() }} onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <div class="win">
    <header class="top"><h2>{tx('Clean up')}</h2><button class="iconbtn" aria-label={tx('Close')} onclick={() => dlg.close()}><Icon name="close" /></button></header>
    <div class="tabs" role="tablist" tabindex="-1" onkeydown={tabKey}>
      {#each TABS as t (t.v)}
        <button role="tab" id="ft-{t.v}" aria-controls="ft-pane" aria-selected={files.page === t.v} tabindex={files.page === t.v ? 0 : -1} onclick={() => (files.page = t.v)}><Icon name={t.icon} size={16} />{tx(t.label)}</button>
      {/each}
    </div>
    <div class="pane" id="ft-pane" role="tabpanel" aria-labelledby="ft-{files.page}">
      {#if files.page === 'deleted'}<DeletedList />{:else if files.page === 'dupes'}<DupesList />{:else}<ChangesList />{/if}
    </div>
  </div>
  {#if files.said}{#key files.said.seq}<UndoToast said={files.said} />{/key}{/if}
</dialog>

<style>
  dialog {
    width: min(980px, calc(100vw - 32px)); height: min(760px, calc(100dvh - 32px)); max-height: none; padding: 0; overflow: hidden;
    border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); backdrop-filter: blur(2px); }
  .win { display: flex; flex-direction: column; height: 100%; }
  .top { flex: none; display: flex; align-items: center; justify-content: space-between; padding: 14px 12px 8px 22px; }
  h2 { margin: 0; font: 600 18px/1.25 var(--font-display); letter-spacing: -0.012em; }
  .top .iconbtn { width: 40px; height: 40px; }
  .tabs { flex: none; display: flex; gap: 2px; padding: 0 12px 8px; overflow-x: auto; scrollbar-width: none; border-bottom: 1px solid var(--border); }
  [role='tab'] { display: flex; align-items: center; gap: 10px; min-height: 38px; padding: 0 10px; border: 0; border-radius: var(--radius-sm); background: none; color: var(--muted); font-size: 14px; font-weight: 600; text-align: left; white-space: nowrap; }
  [role='tab']:hover { background: var(--hover); color: var(--text); }
  [role='tab'][aria-selected='true'] { background: var(--selected); color: var(--text); }
  .pane { flex: 1; min-width: 0; min-height: 0; display: flex; flex-direction: column; }
  /* The pages' own headings and paddings follow the sheet's: the tab already names the page. */
  .pane :global(> header) { padding: 12px 22px; min-height: 0; }
  .pane :global(> header h3) { display: none; }
  .pane :global(> .run) { padding-left: 22px; padding-right: 22px; }
  .pane :global(> .list) { padding: 0 22px 18px; }
  .pane :global(> footer) { padding: 12px 22px 16px; }
  @media (max-width: 639px) {
    dialog { width: 100vw; height: 100dvh; max-width: none; border: 0; border-radius: 0; }
    [role='tab'] { min-height: 40px; }
    [role='tab'] :global(.ic) { display: none; }
    .pane :global(> footer) { padding-bottom: calc(16px + env(safe-area-inset-bottom)); }
    .pane :global(> footer .btn) { height: 44px; }
  }
</style>
