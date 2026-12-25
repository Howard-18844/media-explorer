<script lang="ts">
  import { onDestroy } from 'svelte'
  import type { Entry } from '../lib/api'
  import { tracker, parseAsset, smaller } from '../lib/thumbs'
  import { positionOf } from '../lib/covers'
  import KindIcon from './KindIcon.svelte'
  import { sfw } from '../lib/sfw.svelte'

  // An <img> that understands the thumbnail endpoints: 202 -> shimmer until the SSE "thumb" event
  // (then re-request with a fresh URL); 404/other -> generic kind icon.
  let { url, kind, iconSize = 40, quiet = false, fade = false, probe = false, onload, onfail }: {
    url: string
    kind?: Entry['kind']
    iconSize?: number
    quiet?: boolean // no shimmer / no icon: renders nothing until the image is usable
    fade?: boolean // fade in once loaded (hover crossfade)
    probe?: boolean // invisible loader only (sprite sheet shown as a background elsewhere)
    onload?: () => void
    onfail?: () => void // the image is unavailable (404 or other error), not merely pending
  } = $props()

  // Hidden in SFW mode: blurred by its size, or a large one would still show what it is.
  const hidden = $derived(sfw.hidesPic(url))
  let img: HTMLImageElement | undefined = $state()
  const veil = $derived(hidden && img ? Math.max(36, img.clientWidth * 0.18) + 'px' : undefined)

  let n = $state(0)
  let phase = $state<'ok' | 'pending' | 'fail'>('ok')
  let loaded = $state(false)
  let tries = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  let alive = true
  let unwant: (() => void) | undefined
  let lastUrl = ''
  const asset = $derived(parseAsset(url))
  const src = $derived(n ? url + (url.includes('?') ? '&' : '?') + 'r=' + n : url)

  $effect(() => {
    if (url === lastUrl) return
    lastUrl = url
    n = 0; phase = 'ok'; loaded = false; late = false; tries = 0
    clearTimeout(timer)
    unwant?.()
    unwant = undefined
  })

  // One that has to come over the network fades in; one at hand is simply there.
  let late = $state(false)
  // While a large one is made, the small one of the tile stands in, if it is there.
  const stand = $derived(phase === 'pending' && !probe ? smaller(url) : '')
  let noStand = $state('')
  function arriving(img: HTMLImageElement) {
    const t = setTimeout(() => { if (!img.complete) late = true }, 50)
    return { destroy: () => clearTimeout(t) }
  }

  function retry() {
    if (!alive) return
    n++
    phase = 'ok'
  }

  async function failed() {
    const u = src
    let status = 0
    try { status = (await fetch(u)).status } catch { /* network error */ }
    if (!alive || u !== src) return
    if (status === 202 && asset) {
      phase = 'pending'
      unwant?.()
      unwant = tracker.want(asset.id, asset.v, retry)
      // Safety net for a missed SSE event (reconnect gap): poll again a few times.
      if (tries++ < 3) {
        clearTimeout(timer)
        timer = setTimeout(() => { if (phase === 'pending') retry() }, 15000)
      }
    } else if (status === 200 && tries++ < 2) {
      retry() // became ready between the failed load and the probe
    } else {
      phase = 'fail'
      onfail?.()
    }
  }

  onDestroy(() => {
    alive = false
    clearTimeout(timer)
    unwant?.()
  })
</script>

{#if phase === 'ok'}
  <img class:fade={fade || late} class:loaded class:probe class:veil={hidden} style:--veil={veil} bind:this={img} {src} alt="" style:object-position={positionOf(url) || null} draggable="false" decoding="async" use:arriving
    onload={() => { loaded = true; onload?.() }} onerror={failed} />
{:else if stand && noStand !== stand}
  <img class:veil={hidden} style:--veil={veil} bind:this={img} src={stand} alt="" style:object-position={positionOf(url) || null} draggable="false" decoding="async" onerror={() => (noStand = stand)} />
{:else if !quiet && phase === 'pending'}
  <div class="shimmer" aria-hidden="true"></div>
{:else if !quiet && kind}
  <KindIcon {kind} size={iconSize} />
{/if}

<style>
  img { width: 100%; height: 100%; object-fit: cover; display: block; pointer-events: none; }
  img.probe { position: absolute; width: 1px; height: 1px; opacity: 0; }
  /* SFW mode: nothing but its colours is left. */
  img.veil { filter: blur(var(--veil, 36px)) !important; transform: scale(1.5) !important; }
  img.fade { opacity: 0; transition: opacity 0.25s; }
  img.fade.loaded { opacity: 1; }
  .shimmer {
    width: 100%; height: 100%;
    background: var(--selected); animation: shimmer 0.9s ease-in-out infinite alternate; /* opacity only: nothing is painted again */
  }
  @keyframes shimmer { from { opacity: 0.45 } }
  @media (prefers-reduced-motion: reduce) { .shimmer { animation: none } }
</style>
