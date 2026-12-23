<script lang="ts" generics="T extends string | number">
  import { t } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import { untrack } from 'svelte'
  import { player } from '../lib/player.svelte'

  // A small pop-up list for the player bar. A native <select> opens the phone's own picker, which
  // Android closes at once in fullscreen (the system bars come back and resize the page); this
  // one is part of the page, so it stays open and keeps the controls up while it is.
  let { label, title = label, value, options, onpick, disabled = false, class: cls = '', on = false }: {
    label: string
    title?: string
    value: T
    options: { value: T; label: string }[]
    onpick: (v: T) => void
    disabled?: boolean
    class?: string
    on?: boolean // highlighted (e.g. subtitles showing)
  } = $props()

  let open = $state(false)
  let root: HTMLDivElement | undefined = $state()
  let list: HTMLDivElement | undefined = $state()
  const shown = $derived(options.find((o) => o.value === value)?.label ?? '')
  const word = (s: string) => (s ? t(s) : '')

  function setOpen(v: boolean) {
    open = v
    player.menuOpen = v
    if (!v) player.poke()
  }
  function pick(v: T) {
    setOpen(false)
    root?.querySelector<HTMLButtonElement>('.mbtn')?.focus({ preventScroll: true })
    if (v !== value) onpick(v)
  }

  // Focus the chosen item on open; close on a press outside. Keys are caught on the window
  // before anything else sees them, wherever focus is while the menu is open.
  $effect(() => {
    const l = list
    if (!open || !l) return
    untrack(() => {
      const items = l.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]')
      const i = options.findIndex((o) => o.value === value)
      items[Math.max(0, i)]?.focus({ preventScroll: true })
    })
    const outside = (e: PointerEvent) => {
      if (root && !root.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside, true)
    window.addEventListener('keydown', onKey, true)
    return () => {
      document.removeEventListener('pointerdown', outside, true)
      window.removeEventListener('keydown', onKey, true)
    }
  })
  $effect(() => () => {
    if (open) player.menuOpen = false
  })
  $effect(() => {
    if (open && (disabled || !player.menuOpen)) setOpen(false) // or closed by the phone's Back
  })

  // Keys stay in the menu: the player's own shortcuts (arrows seek, Esc closes) must not fire.
  function onKey(e: KeyboardEvent) {
    if (!open) return
    const items = [...(list?.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]') ?? [])]
    const i = items.indexOf(document.activeElement as HTMLButtonElement)
    if (e.key === 'Escape') {
      setOpen(false)
      root?.querySelector<HTMLButtonElement>('.mbtn')?.focus({ preventScroll: true })
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      const n = items.length, down = e.key === 'ArrowDown'
      items[i < 0 ? (down ? 0 : n - 1) : (i + (down ? 1 : n - 1)) % n]?.focus()
    } else if (e.key === 'Home') items[0]?.focus()
    else if (e.key === 'End') items[items.length - 1]?.focus()
    else if (e.key === 'Tab') setOpen(false)
    else if (e.key === 'Enter' || e.key === ' ') {
      if (root?.contains(document.activeElement)) return // clicks the focused item
      e.preventDefault()
      e.stopPropagation()
      return
    } else {
      e.stopPropagation()
      return
    }
    e.preventDefault()
    e.stopPropagation()
  }
</script>

<div class="menu {cls}" bind:this={root}>
  <button class="mbtn" class:on class:open {title} aria-label="{label}: {word(shown)}" aria-haspopup="menu" aria-expanded={open} {disabled}
    onclick={() => setOpen(!open)}>
    <span class="cur">{word(shown)}</span>
    <svg viewBox="0 0 10 10" aria-hidden="true"><path d="M2 6.5L5 3.5l3 3" /></svg>
  </button>
  {#if open}
    <div class="list" role="menu" aria-label={label} bind:this={list}>
      {#each options as o (o.value)}
        <button role="menuitemradio" aria-checked={o.value === value} class:sel={o.value === value} onclick={() => pick(o.value)}>
          <span class="tick" aria-hidden="true">{#if o.value === value}<Icon name="check" size={14} />{/if}</span>{word(o.label)}
        </button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .menu { position: relative; flex: none; min-width: 0; }
  .mbtn {
    height: 30px; max-width: 100%; display: inline-flex; align-items: center; gap: 4px; padding: 0 6px 0 8px;
    background: transparent; border: 1px solid transparent; border-radius: var(--radius-sm); color: var(--muted); font-size: 13px; font-weight: 500;
  }
  .mbtn:hover:not(:disabled), .mbtn.open { color: var(--text); background: var(--hover); }
  .mbtn.on { color: var(--accent); }
  .mbtn:disabled { opacity: 0.5; }
  .cur { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .mbtn svg { transition: rotate 0.2s var(--ease-out); }
  .mbtn.open svg { rotate: 180deg; }
  .mbtn svg { width: 10px; height: 10px; flex: none; fill: none; stroke: currentColor; stroke-width: 1.5; stroke-linecap: round; stroke-linejoin: round; }
  .list {
    position: absolute; right: 0; bottom: calc(100% + 6px); z-index: 70; width: max-content; min-width: 100%; max-width: min(320px, 90vw);
    max-height: min(320px, 60vh); overflow-y: auto; padding: 4px; display: grid; transform-origin: 90% 100%; animation: me-open 0.18s var(--ease-out);
    --accent: #d8b57a; --accent-strong: #ebcf9f; --accent-fg: #1d1609; 
    background: #262624; color: #fff; border: 1px solid rgba(255, 255, 255, 0.12); border-radius: var(--radius); box-shadow: var(--shadow-lg);
  }
  .list button {
    display: flex; align-items: center; gap: 6px; width: 100%; padding: 8px 12px 8px 6px; border: 0; border-radius: var(--radius-sm);
    background: none; color: inherit; font-size: 13px; text-align: left; white-space: nowrap; overflow: hidden; text-overflow: ellipsis;
  }
  .list button:hover, .list button:focus-visible { background: rgba(255, 255, 255, 0.12); outline: none; }
  .list button.sel { color: var(--accent); font-weight: 600; }
  .tick { width: 14px; flex: none; text-align: center; }
  @media (pointer: coarse) {
    .list button { padding-top: 11px; padding-bottom: 11px; font-size: 15px; }
  }
</style>
