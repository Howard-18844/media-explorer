<script lang="ts">
  import { onMount } from 'svelte'
  import { createHover } from '../lib/hover'
  import { player } from '../lib/player.svelte'
  import { sfw } from '../lib/sfw.svelte'
  import { rowPicture } from '../lib/works'
  import type { Episode } from '../lib/series'
  import ThumbImg from './ThumbImg.svelte'
  import KindIcon from './KindIcon.svelte'

  // The picture of one episode: still at once, then its PV, or the middle of its video, small,
  // silent and looping. There is one of these at a time, so never two play. Key it by episode.
  let { episode }: { episode: Episode } = $props()

  const still = $derived(episode.entry.item?.tile || rowPicture(episode.entry, ''))
  let video: HTMLVideoElement | undefined = $state()
  let src = $state('')
  let playing = $state(false)
  let from = 0 // where the loop starts

  onMount(() => {
    const hover = episode.entry.item?.hover
    const clip = episode.pv || (hover?.kind === 'video' ? hover.url : '')
    const url = clip || episode.preview
    if (!url || sfw.hides(episode.entry.path) || matchMedia('(prefers-reduced-motion: reduce)').matches) return
    const wait = createHover({ delayMs: 600, start: () => (src = url), stop: () => (src = '') })
    wait.enter(0)
    return () => wait.leave(0)
  })
  // Playing something else ends the preview.
  const busy = $derived(player.active && !player.paused)
  const shown = $derived(busy ? '' : src)
  $effect(() => {
    if (!shown) playing = false
    const v = video
    return () => { v?.pause(); v?.removeAttribute('src'); v?.load() }
  })
  function begin() {
    const v = video!
    from = shown === episode.preview && Number.isFinite(v.duration) ? v.duration / 2 : 0
    v.currentTime = from
    v.play()?.catch(() => {})
  }
  const again = () => { if (video) { video.currentTime = from; video.play()?.catch(() => {}) } }
</script>

<div class="pic">
  {#if still && !sfw.hidesPic(still)}<ThumbImg url={still} kind="dir" />{:else}<KindIcon kind="dir" size={40} />{/if}
  {#if shown}
    <video bind:this={video} src={shown} muted playsinline preload="auto" class:playing onloadedmetadata={begin} onplaying={() => (playing = true)}
      onended={again} ontimeupdate={() => { if (video && video.currentTime > from + 20) again() }} aria-hidden="true"></video>
  {/if}
</div>

<style>
  .pic { position: relative; aspect-ratio: 16 / 9; display: grid; place-items: center; overflow: hidden; border-radius: var(--radius); background: var(--surface-3); }
  .pic :global(img), video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }
  video { opacity: 0; transition: opacity 0.2s; }
  video.playing { opacity: 1; }
</style>
