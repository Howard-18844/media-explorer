<script lang="ts">
  import type { Snippet } from 'svelte'
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { overlayOpen } from '../lib/overlay'
  import Icon from './Icon.svelte'

  // What a button of the player bar opens: a panel above it, on a phone a sheet from the bottom.
  // `button` is the button itself, inside the same root, so pressing it again closes the panel.
  let { open = $bindable(false), title, onback, button, children }: {
    open?: boolean
    title: string
    onback?: () => void // shown while the panel is one level down
    button: Snippet<[() => void]>
    children: Snippet
  } = $props()
  let root: HTMLDivElement | undefined = $state()
  let body: HTMLDivElement | undefined = $state()

  function setOpen(v: boolean) {
    open = v
    player.menuOpen = v
    if (!v) player.poke()
  }
  function close() {
    setOpen(false)
    root?.querySelector<HTMLButtonElement>('button')?.focus({ preventScroll: true })
  }
  $effect(() => {
    if (!open) return
    // A dialog opened from here has the keys and presses to itself.
    const outside = (e: PointerEvent) => { if (!overlayOpen() && root && !root.contains(e.target as Node)) setOpen(false) }
    const key = (e: KeyboardEvent) => {
      if (overlayOpen()) return
      if (e.key === 'Escape') {
        if (onback) onback()
        else close()
        e.preventDefault()
      }
      e.stopPropagation() // the player's shortcuts stay quiet while this is open
    }
    document.addEventListener('pointerdown', outside, true)
    window.addEventListener('keydown', key, true)
    return () => {
      document.removeEventListener('pointerdown', outside, true)
      window.removeEventListener('keydown', key, true)
      player.menuOpen = false
    }
  })
  // Closed from elsewhere (the phone's Back).
  $effect(() => { if (open && !player.menuOpen) setOpen(false) })
  // Another level starts at its top.
  $effect(() => { void title; if (body) body.scrollTop = 0 })
</script>

<div class="root" bind:this={root}>
  {@render button(() => setOpen(!open))}
  {#if open}
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="scrim" onclick={close}></div>
    <div class="panel" role="dialog" aria-label={title} tabindex="-1">
      <header>
        {#if onback}<button class="iconbtn" aria-label={say('Back')} onclick={onback}><Icon name="left" /></button>{/if}
        <h2>{title}</h2>
        <button class="iconbtn" aria-label={say('Close')} onclick={close}><Icon name="close" /></button>
      </header>
      <div class="body" bind:this={body}>{@render children()}</div>
    </div>
  {/if}
</div>

<style>
  .root { position: relative; flex: none; }
  .scrim { display: none; }
  /* Like the bar's menus it is dark in both themes: it lies over the picture. */
  .panel {
    --accent: #d8b57a; --accent-strong: #ebcf9f; --accent-fg: #1d1609; --accent-soft: rgba(216, 181, 122, 0.15);
    --text: #fff; --muted: rgba(255, 255, 255, 0.68); --faint: rgba(255, 255, 255, 0.6); --surface: #262624; --surface-2: rgba(255, 255, 255, 0.06); --surface-3: rgba(255, 255, 255, 0.14);
    --border: rgba(255, 255, 255, 0.1); --border-strong: rgba(255, 255, 255, 0.24); --hover: rgba(255, 255, 255, 0.08); --selected: rgba(255, 255, 255, 0.14);
    position: absolute; right: 0; bottom: calc(100% + 10px); z-index: 70; width: 360px; max-height: min(600px, calc(100dvh - 150px));
    display: flex; flex-direction: column; background: var(--surface); color: var(--text); color-scheme: dark; border: 1px solid rgba(255, 255, 255, 0.12); border-radius: var(--radius-lg); box-shadow: var(--shadow-lg);
    transform-origin: 85% 100%; animation: me-open 0.2s var(--ease-out); outline: none;
  }
  header { flex: none; display: flex; align-items: center; gap: 4px; min-height: 52px; padding: 8px 10px 4px 20px; }
  header:has(.iconbtn:first-child) { padding-left: 10px; }
  h2 { flex: 1; margin: 0; font-size: 16px; font-weight: 600; letter-spacing: -0.01em; }
  .body { overflow-y: auto; overscroll-behavior: contain; padding: 0 20px 18px; min-height: 0; }
  @media (max-width: 767px) {
    .scrim { display: block; position: fixed; inset: 0; z-index: 69; background: rgba(0, 0, 0, 0.5); animation: me-fade 0.2s var(--ease); }
    .panel {
      position: fixed; left: 0; right: 0; bottom: 0; width: auto; max-height: min(86dvh, 720px); border-width: 1px 0 0; border-radius: var(--radius-lg) var(--radius-lg) 0 0;
      padding-bottom: var(--safe-bottom); animation: sheet-up 0.28s var(--ease-out);
    }
    header .iconbtn { width: 40px; height: 40px; }
  }
  /* A phone held sideways: beside the picture, over its whole height. */
  @media (max-height: 500px) {
    .panel { position: fixed; left: auto; right: max(8px, var(--safe-right)); top: 8px; bottom: 8px; width: 360px; max-height: none; border: 1px solid rgba(255, 255, 255, 0.12); border-radius: var(--radius-lg); }
  }
  @keyframes sheet-up { from { transform: translateY(100%); } }
  @media (prefers-reduced-motion: reduce) { .panel, .scrim { animation: none; } }
</style>
