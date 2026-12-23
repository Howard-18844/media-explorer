<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  // The window a text or PDF file is read in: the whole height, on a phone the whole screen.
  import { onMount, type Snippet } from 'svelte'
  import { setOverlay } from '../lib/overlay'
  import Icon from './Icon.svelte'

  let { title, tip, onClose, onKey, tools, children }: {
    title: string
    tip?: string
    onClose: () => void
    onKey?: (e: KeyboardEvent) => void
    tools?: Snippet
    children: Snippet
  } = $props()
  let dlg: HTMLDialogElement
  const opener = document.activeElement as HTMLElement | null
  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    return () => { setOverlay(false); if (dlg.open) dlg.close() }
  })
</script>

<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-label={title} onkeydown={onKey} onclose={() => { opener?.focus?.({ preventScroll: true }); onClose() }}>
  <header>
    <h2 title={tip}>{title}</h2>
    <button class="iconbtn" aria-label={t('Close')} onclick={() => dlg.close()}><Icon name="close" /></button>
  </header>
  {#if tools}<div class="tools">{@render tools()}</div>{/if}
  {@render children()}
</dialog>

<style>
  dialog {
    width: min(900px, calc(100vw - 32px)); height: calc(100dvh - 32px); max-height: none; padding: 0; overflow: hidden;
    border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog[open] { display: flex; flex-direction: column; }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); }
  header { flex: none; display: flex; align-items: center; gap: 12px; padding: 14px 12px 8px 22px; }
  h2 { flex: 1; min-width: 0; margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 600 18px/1.25 var(--font-display); letter-spacing: -0.012em; }
  header .iconbtn { width: 40px; height: 40px; }
  .tools { flex: none; display: flex; flex-wrap: wrap; align-items: center; gap: 6px; padding: 0 22px 12px; border-bottom: 1px solid var(--border); }
  @media (max-width: 767px) {
    dialog { width: 100vw; max-width: none; height: 100dvh; margin: 0; border: 0; border-radius: 0; padding-bottom: env(safe-area-inset-bottom); }
  }
</style>
