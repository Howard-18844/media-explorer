<script lang="ts">
  import { onMount, type Snippet } from 'svelte'
  import { setOverlay } from '../lib/overlay'

  // A dialog that is a sheet at the bottom of a phone. The body scrolls; the buttons stay.
  let { title, hint = '', width = 460, onClose, children, footer }: {
    title: string
    hint?: string
    width?: number
    onClose: () => void
    children: Snippet
    footer?: Snippet<[close: () => void]>
  } = $props()

  let dlg: HTMLDialogElement
  const opener = document.activeElement as HTMLElement | null
  const close = () => dlg.close()
  let gone = false // taken off the page: its late close event is nobody's business
  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('[data-first]')?.focus()
    return () => { gone = true; setOverlay(false); if (opener?.isConnected) opener.focus({ preventScroll: true }); if (dlg.open) dlg.close() }
  })
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} style="--w:{width}px" aria-labelledby="sheet-title" onclose={() => { if (!gone) onClose() }}
  onclick={(e) => { if (e.target === dlg) close() }}>
  <div class="sheet">
    <header><h2 id="sheet-title">{title}</h2>{#if hint}<p>{hint}</p>{/if}</header>
    <div class="body">{@render children()}</div>
    {#if footer}<footer>{@render footer(close)}</footer>{/if}
  </div>
</dialog>

<style>
  dialog {
    width: min(var(--w), calc(100vw - 32px)); max-height: calc(100dvh - 48px); padding: 0; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius-lg);
    background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); backdrop-filter: blur(2px); }
  .sheet { display: flex; flex-direction: column; max-height: calc(100dvh - 50px); }
  header { padding: 22px 24px 14px; }
  h2 { margin: 0; font: 600 18px/1.3 var(--font-display); }
  header p { margin: 4px 0 0; color: var(--muted); font-size: 13px; line-height: 1.45; }
  .body { flex: 1; min-height: 0; overflow: auto; padding: 2px 24px 20px; }
  footer { display: flex; align-items: center; justify-content: flex-end; gap: 10px; padding: 14px 24px; border-top: 1px solid var(--border); }
  @media (max-width: 639px) {
    dialog { width: 100vw; max-width: none; max-height: 92dvh; margin: auto 0 0; border-width: 1px 0 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0; }
    .sheet { max-height: 92dvh; }
    header { padding: 20px 18px 12px; }
    .body { padding: 2px 18px 18px; }
    footer { padding: 12px 18px calc(12px + env(safe-area-inset-bottom)); }
    footer :global(.btn) { flex: 1; justify-content: center; height: 44px; }
  }
</style>
