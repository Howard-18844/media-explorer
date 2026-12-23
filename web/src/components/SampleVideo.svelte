<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { onMount } from 'svelte'
  import { setOverlay } from '../lib/overlay'
  import Icon from './Icon.svelte'

  // DLsite's sample video of a work, large and with sound. It is not one of our files, so the
  // player can't queue it.
  let { src, name, onClose }: { src: string; name: string; onClose: () => void } = $props()
  let dlg: HTMLDialogElement
  let failed = $state(false)
  const opener = document.activeElement as HTMLElement | null
  onMount(() => {
    setOverlay(true)
    dlg.showModal()
    return () => { setOverlay(false); if (dlg.open) dlg.close() }
  })
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog bind:this={dlg} aria-label={t('Sample video')} onclose={() => { opener?.focus?.(); onClose() }} onclick={(e) => { if (e.target === dlg) dlg.close() }}>
  <div class="head"><p title={name}>{name}</p><button class="iconbtn" aria-label={t('Close')} onclick={() => dlg.close()}><Icon name="close" /></button></div>
  {#if failed}<p class="note" role="alert">{t('DLsite did not send the video. Try again later.')}</p>
  {:else}
    <!-- svelte-ignore a11y_media_has_caption -->
    <video {src} controls autoplay playsinline onerror={() => (failed = true)}></video>
  {/if}
</dialog>

<style>
  dialog { width: min(960px, calc(100vw - 24px)); padding: 0; overflow: hidden; border: 1px solid var(--border); border-radius: var(--radius-lg); background: var(--surface); color: var(--text); box-shadow: var(--shadow-lg); }
  dialog::backdrop { background: rgba(0, 0, 0, 0.6); }
  .head { display: flex; align-items: center; justify-content: space-between; gap: 12px; padding: 8px 8px 8px 18px; }
  .head p { margin: 0; font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  video { display: block; width: 100%; aspect-ratio: 16 / 9; max-height: calc(100dvh - 90px); background: #000; }
  .note { margin: 0; padding: 40px 18px 56px; text-align: center; color: var(--muted); }
</style>
