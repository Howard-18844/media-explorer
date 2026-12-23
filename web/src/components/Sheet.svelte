<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount, type Snippet } from 'svelte'
  import { setOverlay } from '../lib/overlay'
  import Icon from './Icon.svelte'

  // A small window for a few choices: in the middle of the screen, on a phone a sheet at its bottom.
  let { title, hint = '', width = 480, tall = false, onClose, children, foot }: {
    title: string
    hint?: string
    width?: number
    tall?: boolean // holds a long list, so it keeps one height
    onClose: () => void
    children: Snippet
    foot?: Snippet<[() => void]>
  } = $props()
  let dlg: HTMLDialogElement
  const opener = document.activeElement as HTMLElement | null
  let gone = false // taken off the page: its late close event is nobody's business
  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    dlg.querySelector<HTMLElement>('[data-first]')?.focus()
    return () => { gone = true; setOverlay(false); if (opener?.isConnected) opener.focus({ preventScroll: true }); if (dlg.open) dlg.close() }
  })
  const close = () => dlg.close()
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} class:tall aria-label={title} style:--w="{width}px" onclose={() => { if (!gone) { opener?.focus?.({ preventScroll: true }); onClose() } }} onclick={(e) => { if (e.target === dlg) close() }}>
  <div class="win">
    <header><h2>{title}</h2><button class="iconbtn" aria-label={t('Close')} onclick={close}><Icon name="close" /></button></header>
    {#if hint}<p class="hint">{hint}</p>{/if}
    <div class="body">{@render children()}</div>
    {#if foot}<footer>{@render foot(close)}</footer>{/if}
  </div>
</dialog>

<style>
  dialog {
    width: min(var(--w), calc(100vw - 32px)); max-height: min(640px, calc(100dvh - 48px)); padding: 0; overflow: hidden;
    border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg);
  }
  .tall { height: min(640px, calc(100dvh - 48px)); }
  dialog::backdrop { background: rgba(0, 0, 0, 0.5); }
  .win { display: flex; flex-direction: column; max-height: inherit; height: 100%; }
  header { flex: none; display: flex; align-items: center; justify-content: space-between; padding: 14px 12px 8px 22px; }
  h2 { margin: 0; font: 600 18px/1.25 var(--font-display); letter-spacing: -0.012em; }
  header .iconbtn { width: 40px; height: 40px; }
  .hint { margin: 0; padding: 0 22px 12px; color: var(--muted); font-size: 13px; line-height: 1.45; }
  .body { flex: 1; min-height: 0; display: flex; flex-direction: column; overflow: hidden auto; padding: 0 22px 18px; }
  footer { flex: none; display: flex; justify-content: flex-end; gap: 8px; padding: 12px 22px 16px; border-top: 1px solid var(--border); }
  @media (max-width: 767px) {
    dialog { width: 100vw; max-width: none; margin: auto 0 0; max-height: 86dvh; border-width: 1px 0 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0; padding-bottom: env(safe-area-inset-bottom); }
    .tall { height: 86dvh; }
    dialog[open] { animation: up 0.28s var(--ease-out); }
    footer :global(.btn) { flex: 1; justify-content: center; height: 44px; }
  }
  @keyframes up { from { transform: translateY(100%); } }
</style>
