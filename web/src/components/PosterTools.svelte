<script lang="ts">
  import { t } from '../lib/i18n.svelte'
  import { files } from '../lib/files.svelte'
  import { onDestroy } from 'svelte'
  import type { Pv } from '../lib/covers'
  import { actions } from '../lib/actions.svelte'
  import { player } from '../lib/player.svelte'
  import { sfw } from '../lib/sfw.svelte'
  import Icon from './Icon.svelte'

  // Over the cover on a work's page: the PV, small and silent in the cover's place, and the way to
  // change the cover. The pointer resting on the cover plays the PV; a finger uses the button.
  let { path, name, pv: given, onOpen }: {
    path: string
    name: string
    pv?: Pv
    onOpen: () => void // the PV, large and with sound
  } = $props()

  // In SFW mode the PV of an adult work is not there.
  const pv = $derived(given && !sfw.hides(given.entry?.path) && !sfw.hidesPic(given.url || given.sample) ? given : undefined)
  const still = typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches
  let on = $state(false)
  let playing = $state(false)
  let broken = $state(false) // it can't play as it is: only large, converted
  let byHand = false
  let timer: ReturnType<typeof setTimeout> | undefined
  const small = $derived(broken ? '' : pv?.url || pv?.sample || '')

  function start(hand: boolean) {
    clearTimeout(timer)
    byHand = hand
    playing = false
    on = true
  }
  function stop() {
    clearTimeout(timer)
    on = playing = false
  }
  function enter(e: PointerEvent) {
    // DLsite's sample is only fetched when asked for.
    if (e.pointerType !== 'mouse' || still || player.privacy || !pv?.url || broken || on) return
    timer = setTimeout(() => start(false), 500)
  }
  function leave() {
    clearTimeout(timer)
    if (on && !byHand) stop()
  }
  function press() {
    if (!small) onOpen()
    else if (on) stop()
    else start(true)
  }
  function open() {
    stop()
    onOpen()
  }
  function autoplay(v: HTMLVideoElement) {
    v.muted = true // the attribute alone does not count for a video made by script
    v.play().catch(() => {})
    return { destroy: () => { v.pause(); v.removeAttribute('src'); v.load() } } // frees the connection
  }
  // The player opened over the page: nothing plays behind it.
  $effect(() => { if (player.viewOpen || !pv) stop() })
  onDestroy(() => clearTimeout(timer))
</script>

<div class="tools" role="group" aria-label={t('Cover')} onpointerenter={enter} onpointerleave={leave}>
  {#if on && small}
    <!-- svelte-ignore a11y_media_has_caption -->
    <video class="covervid pv" class:playing src={small} muted loop playsinline disablepictureinpicture tabindex="-1" aria-hidden="true"
      use:autoplay onplaying={() => (playing = true)} onerror={() => { broken = true; stop() }}></video>
    <button class="large" tabindex="-1" aria-hidden="true" onclick={open}></button>
  {/if}
  {#if files.allowed}
    <button class="tool edit" aria-label={t('Cover and PV')} title={t('Cover and PV')} onclick={() => (actions.cover = { path, name })}><Icon name="edit" /></button>
  {/if}
  {#if pv}
    <div class="row">
      <button class="tool pill" aria-pressed={on} aria-label={on ? t('Stop the PV') : t('Play the PV')} onclick={press}>
        <Icon name={on ? 'pause' : 'play'} size={14} fill={!on} />PV
      </button>
      {#if on}<button class="tool" aria-label={t('Watch the PV large, with sound')} title={t('Large, with sound')} onclick={open}><Icon name="expand" /></button>{/if}
    </div>
  {/if}
</div>

<style>
  .tools { position: absolute; inset: 0; z-index: 1; border-radius: inherit; }
  .pv { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: 0; transition: opacity 0.25s var(--ease); background: #000; }
  .pv.playing { opacity: 1; }
  .large { position: absolute; inset: 0; border: 0; background: none; }
  .tool {
    position: relative; display: inline-flex; align-items: center; justify-content: center; gap: 5px; height: 30px; min-width: 30px; padding: 0;
    border: 0; border-radius: 999px; background: rgba(0, 0, 0, 0.66); color: #fff; font-size: 12px; font-weight: 600;
  }
  .tool:hover { background: rgba(0, 0, 0, 0.85); }
  .tool:focus-visible { outline-color: #fff; outline-offset: -4px; border-radius: 999px; }
  .tool::after { content: ''; position: absolute; inset: -5px; }
  .pill { padding: 0 11px 0 9px; }
  .row { position: absolute; left: 8px; right: 8px; bottom: 8px; display: flex; justify-content: space-between; pointer-events: none; }
  .row .tool { pointer-events: auto; }
  .edit { position: absolute; top: 8px; right: 8px; opacity: 0; transition: opacity 0.15s var(--ease), background-color 0.12s var(--ease); }
  .tools:hover .edit, .edit:focus-visible { opacity: 1; }
  @media (hover: none) { .edit { opacity: 1; } }
</style>
