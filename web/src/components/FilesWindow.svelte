<script lang="ts">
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
    { v: 'deleted', label: 'Deleted files', icon: 'trash' },
    { v: 'dupes', label: 'Duplicates', icon: 'copies' },
    { v: 'changes', label: 'Recent changes', icon: 'undo' },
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
<dialog bind:this={dlg} aria-label="Clean up" onclose={() => { if (!gone) onClose() }} onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <div class="win">
    <nav>
      <h2>Clean up</h2>
      <div class="tabs" role="tablist" tabindex="-1" onkeydown={tabKey}>
        {#each TABS as t (t.v)}
          <button role="tab" id="ft-{t.v}" aria-controls="ft-pane" aria-selected={files.page === t.v} tabindex={files.page === t.v ? 0 : -1} onclick={() => (files.page = t.v)}><Icon name={t.icon} size={16} />{t.label}</button>
        {/each}
      </div>
    </nav>
    <button class="iconbtn close" aria-label="Close" onclick={() => dlg.close()}><Icon name="close" size={16} /></button>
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
  .win { position: relative; display: grid; grid-template-columns: 200px minmax(0, 1fr); height: 100%; }
  nav { display: flex; flex-direction: column; gap: 14px; padding: 20px 12px; background: var(--surface-2); border-right: 1px solid var(--border); }
  h2 { margin: 0 10px; font: 600 18px/1.2 var(--font-display); }
  .tabs { display: flex; flex-direction: column; gap: 2px; }
  [role='tab'] { display: flex; align-items: center; gap: 10px; min-height: 38px; padding: 0 10px; border: 0; border-radius: var(--radius-sm); background: none; color: var(--muted); font-size: 14px; font-weight: 600; text-align: left; white-space: nowrap; }
  [role='tab']:hover { background: var(--hover); color: var(--text); }
  [role='tab'][aria-selected='true'] { background: var(--selected); color: var(--text); }
  .close { position: absolute; top: 14px; right: 14px; width: 40px; height: 40px; z-index: 3; }
  .pane { min-width: 0; min-height: 0; display: flex; flex-direction: column; }
  @media (max-width: 639px) {
    dialog { width: 100vw; height: 100dvh; max-width: none; border: 0; border-radius: 0; }
    .win { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); }
    nav { gap: 10px; padding: 16px 12px 0; border-right: 0; border-bottom: 1px solid var(--border); }
    .tabs { flex-direction: row; overflow-x: auto; scrollbar-width: none; padding-bottom: 8px; }
    [role='tab'] { min-height: 40px; }
    [role='tab'] :global(.ic) { display: none; }
    .close { top: 6px; right: 8px; }
  }
</style>
