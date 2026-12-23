<script lang="ts">
  import { onMount } from 'svelte'
  import type { Entry } from '../lib/api'
  import { sound } from '../lib/sound'
  import ThumbImg from './ThumbImg.svelte'
  import { sfw } from '../lib/sfw.svelte'

  // Overlay shown over a tile's frame while hovering: cover video, cover image, or sprite scrub.
  let { entry, frac, hoverSound, hoverVolume }: {
    entry: Entry
    frac: number // 0..1 mouse X within the tile frame (sprite scrub)
    hoverSound: boolean
    hoverVolume: number
  } = $props()

  const hover = $derived(sfw.hidesPic(entry.item?.hover?.url) ? undefined : entry.item?.hover)
  const spriteUrl = $derived(!entry.item && entry.thumb && !sfw.hidesPic(entry.thumb) ? entry.thumb.replace('/api/thumb/', '/api/sprite/') : '')
  const frame = $derived(Math.max(0, Math.min(9, Math.floor(frac * 10))))

  let host: HTMLDivElement | undefined = $state()
  let playing = $state(false)
  let spriteReady = $state(false)

  onMount(() => {
    const h = entry.item?.hover
    if (h?.kind !== 'video' || !host || sfw.hidesPic(h.url)) return
    const v = document.createElement('video')
    v.loop = true
    v.playsInline = true
    v.preload = 'none'
    v.muted = !sound.shouldUnmute({ hoverSound })
    v.volume = Math.max(0, Math.min(1, hoverVolume))
    v.addEventListener('playing', () => { playing = true })
    v.src = h.url
    host.appendChild(v)
    v.play()?.catch((err: unknown) => {
      if ((err as DOMException)?.name === 'NotAllowedError' && !v.muted) {
        v.muted = true
        v.play()?.catch(() => {})
      }
    })
    return () => {
      v.pause()
      v.removeAttribute('src')
      v.load() // frees the connection
      v.remove()
    }
  })
</script>

<div class="hm" aria-hidden="true">
  {#if hover?.kind === 'video'}
    <div class="vid" class:playing bind:this={host}></div>
  {:else if hover?.kind === 'image'}
    <ThumbImg url={hover.url} quiet fade />
  {:else if spriteUrl}
    <ThumbImg url={spriteUrl} quiet probe onload={() => (spriteReady = true)} />
    {#if spriteReady}
      <div class="sprite" style="background-image:url({spriteUrl}); background-position-x:{(frame / 9) * 100}%"></div>
    {/if}
  {/if}
</div>

<style>
  .hm { position: absolute; inset: 0; pointer-events: none; overflow: hidden; }
  .vid { position: absolute; inset: 0; opacity: 0; transition: opacity 0.2s; }
  .vid.playing { opacity: 1; }
  .vid :global(video) { width: 100%; height: 100%; object-fit: cover; display: block; }
  .sprite { position: absolute; inset: 0; background-size: 1000% 100%; background-repeat: no-repeat; }
  .hm :global(img:not(.probe)) { position: absolute; inset: 0; }
</style>
