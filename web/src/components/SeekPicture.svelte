<script lang="ts">
  import { sfw } from '../lib/sfw.svelte'
  import { fmtTime } from '../lib/time'
  import { bubbleLeft, frameAt, frameCount, knobX, sheetRows, tileStyle } from '../lib/seekSheet'
  import ThumbImg from './ThumbImg.svelte'

  // The bubble over the seek bar: the scene at a time, and the time. It lies in the box of the
  // slider. One per video: the caller makes a new one for another file.
  let { id, k, durationMs, time, show, playing }: {
    id: number
    k: string // the file's version, from its thumbnail's address
    durationMs: number
    time: number // seconds
    show: boolean
    playing: boolean
  } = $props()

  type Sheet = { url: string; w: number; h: number }
  const query = $derived(k ? '?k=' + encodeURIComponent(k) : '')
  const sheetUrl = $derived(`/api/seek/${id}${query}`)
  const spriteUrl = $derived(`/api/sprite/${id}${query}`)
  const frames = $derived(frameCount(durationMs))

  // The full sheet is asked for once the video plays. The ten frames of the hover sprite stand in
  // until it is made, and cost ten seeks: only asked for when a bubble is wanted.
  let askSheet = $state(false)
  let askSprite = $state(false)
  let sheet = $state<Sheet>()
  let sprite = $state<Sheet>()
  $effect(() => {
    if (playing || show) askSheet = true
    if (show && !sheet) askSprite = true
  })

  // The size of one picture, from that of the whole sheet.
  function measure(host: HTMLElement | undefined, url: string, n: number): Sheet | undefined {
    const img = host?.querySelector('img')
    if (!img?.naturalWidth) return undefined
    return { url, w: img.naturalWidth / Math.min(10, n), h: img.naturalHeight / sheetRows(n) }
  }
  let sheetHost: HTMLElement | undefined = $state()
  let spriteHost: HTMLElement | undefined = $state()

  // Fading out, it keeps what it showed.
  let at = $state(0)
  $effect.pre(() => { if (show) at = time })
  const frac = $derived(durationMs > 0 ? (at * 1000) / durationMs : 0)
  const picture = $derived.by(() => {
    const [s, n] = sheet ? [sheet, frames] : [sprite, 10]
    if (!s || sfw.hidesPic(s.url)) return undefined
    return { ...s, ...tileStyle(frameAt(frac, n), n), shape: s.w / s.h }
  })

  let line: HTMLElement | undefined = $state()
  let box = $state(0)
  let left = $state(0)
  $effect(() => {
    if (!show || !line || !box) return
    const r = line.getBoundingClientRect()
    left = bubbleLeft(r.left + knobX(frac, r.width), box, document.documentElement.clientWidth) - r.left
  })
</script>

<div class="seekpic" bind:this={line} aria-hidden="true">
  {#if askSheet && !sfw.hidesPic(sheetUrl)}
    <span bind:this={sheetHost}><ThumbImg url={sheetUrl} quiet probe onload={() => (sheet = measure(sheetHost, sheetUrl, frames))} /></span>
  {/if}
  {#if askSprite && !sheet && !sfw.hidesPic(spriteUrl)}
    <span bind:this={spriteHost}><ThumbImg url={spriteUrl} quiet probe onload={() => (sprite = measure(spriteHost, spriteUrl, 10))} /></span>
  {/if}
  <div class="bubble" class:on={show} style:left="{left}px" bind:offsetWidth={box}>
    {#if picture}
      <div class="pic" style:--shape={picture.shape} style:background-image="url({picture.url})"
        style:background-size={picture.size} style:background-position={picture.position}></div>
    {/if}
    <span>{fmtTime(at * 1000)}</span>
  </div>
</div>

<style>
  .seekpic { position: absolute; inset: 0; pointer-events: none; }
  .bubble {
    --pw: 200px; --ph: 160px;
    position: absolute; bottom: calc(100% + 10px); width: max-content; display: grid; justify-items: center; gap: 4px;
    padding: 4px; border-radius: var(--radius); background: var(--surface-3); box-shadow: var(--shadow), var(--edge);
    font-size: 12px; color: var(--text); font-variant-numeric: tabular-nums;
    opacity: 0; visibility: hidden; transition: opacity 0.2s var(--ease), visibility 0s 0.2s;
  }
  .bubble.on { opacity: 1; visibility: visible; transition: opacity 0.12s var(--ease); }
  /* The bar's own panel colour is see-through in fullscreen. */
  :global(.app.fs) .bubble { background: #262624; }
  /* A tall picture is bounded by its height. */
  .pic { width: min(var(--pw), calc(var(--ph) * var(--shape))); aspect-ratio: var(--shape); border-radius: var(--radius-sm); }
  span:last-child { padding: 0 6px; }
  @media (max-width: 767px), (max-height: 500px) { .bubble { --pw: 160px; --ph: 120px; } }
  @media (prefers-reduced-motion: reduce) { .bubble, .bubble.on { transition: none; } }
</style>
