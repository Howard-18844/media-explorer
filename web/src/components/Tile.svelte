<script lang="ts">
  import { onDestroy } from 'svelte'
  import type { Entry } from '../lib/api'
  import ThumbImg from './ThumbImg.svelte'
  import HoverMedia from './HoverMedia.svelte'
  import KindIcon from './KindIcon.svelte'

  let { entry, size, hovering, hoverSound, hoverVolume, onEnter, onLeave, onTouchStart, onTouchEnd }: {
    entry: Entry
    size: number
    hovering: boolean
    hoverSound: boolean
    hoverVolume: number
    onEnter: (id: number) => void
    onLeave: (id: number) => void
    onTouchStart: (id: number) => void
    onTouchEnd: (id: number) => void
  } = $props()

  const v = $derived(size <= 200 ? 256 : 512)
  const isItem = $derived(entry.kind === 'dir' && !!entry.item)
  const hoverable = $derived(!entry.broken && (!!entry.item?.hover || (entry.kind === 'video' && !entry.item && !!entry.thumb)))
  const iconSize = $derived(Math.round(size * 0.4))
  // An item folder without a usable tile shows the icon of its main files.
  const itemKind = $derived(entry.item?.mainKind ?? 'audio')

  let frac = $state(0)
  let frame: HTMLDivElement | undefined = $state()
  let pressTimer: ReturnType<typeof setTimeout> | undefined
  let touching = false

  function move(e: PointerEvent) {
    if (!frame) return
    const r = frame.getBoundingClientRect()
    frac = r.width ? Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) : 0
  }
  function enter(e: PointerEvent) {
    if (e.pointerType === 'touch' || !hoverable) return
    move(e)
    onEnter(entry.id)
  }
  function leave(e: PointerEvent) {
    if (e.pointerType === 'touch') return
    onLeave(entry.id)
  }
  function down(e: PointerEvent) {
    if (e.pointerType !== 'touch' || !hoverable) return
    touching = true
    move(e)
    clearTimeout(pressTimer)
    pressTimer = setTimeout(() => onTouchStart(entry.id), 500)
  }
  function up(e: PointerEvent) {
    if (e.pointerType !== 'touch') return
    clearTimeout(pressTimer)
    onTouchEnd(entry.id)
    // Keep suppressing the long-press context menu that fires right after lifting.
    setTimeout(() => (touching = false), 400)
  }
  function ctx(e: MouseEvent) {
    // Long-press on touch: the preview owns the gesture, so no context menu.
    if (touching && (hovering || pressTimer)) { e.preventDefault(); e.stopPropagation() }
  }

  onDestroy(() => {
    clearTimeout(pressTimer)
    onLeave(entry.id)
  })
</script>

<div class="tile" role="presentation" onpointerenter={enter} onpointerleave={leave} onpointermove={move}
  onpointerdown={down} onpointerup={up} onpointercancel={up} oncontextmenu={ctx}>
  <div class="thumb" style="height:{size}px" bind:this={frame}>
    {#if entry.kind !== 'dir' && entry.broken}
      <div class="broken" title={entry.broken}><span aria-hidden="true">⚠</span></div>
    {:else if isItem}
      {#if entry.item!.tile}
        <ThumbImg url={entry.item!.tile + '&v=' + v} kind={itemKind} {iconSize} />
      {:else}
        <KindIcon kind={itemKind} size={iconSize} />
      {/if}
    {:else if entry.kind === 'dir'}
      {#if entry.mosaic?.length}
        <div class="mosaic">
          {#each entry.mosaic.slice(0, 4) as id (id)}
            <div class="mcell"><ThumbImg url={'/api/thumb/' + id + '?v=256'} quiet={false} /></div>
          {/each}
        </div>
      {:else}
        <KindIcon kind="dir" size={iconSize} />
      {/if}
    {:else if entry.thumb && (entry.kind === 'image' || entry.kind === 'video')}
      <ThumbImg url={entry.thumb + '&v=' + v} kind={entry.kind} {iconSize} />
    {:else}
      <KindIcon kind={entry.kind} size={iconSize} />
    {/if}
    {#if hovering && hoverable}
      <HoverMedia {entry} {frac} {hoverSound} {hoverVolume} />
    {/if}
    {#if isItem}
      <span class="badge" aria-hidden="true"><KindIcon kind="dir" size={16} /></span>
    {/if}
  </div>
  <div class="label" title={entry.name}>{entry.name}</div>
</div>

<style>
  .tile { height: 100%; display: flex; flex-direction: column; -webkit-touch-callout: none; }
  .thumb { flex: none; position: relative; display: flex; align-items: center; justify-content: center; overflow: hidden; width: 100%; border-radius: var(--radius-sm); }
  .mosaic { width: 100%; height: 100%; display: grid; grid-template: 1fr 1fr / 1fr 1fr; gap: 2px; background: var(--border); }
  .mcell { overflow: hidden; min-width: 0; min-height: 0; background: var(--surface); display: grid; }
  .broken { display: grid; place-items: center; width: 100%; height: 100%; font-size: 32px; color: var(--danger); }
  .badge { position: absolute; left: 4px; bottom: 4px; display: grid; background: rgba(0, 0, 0, 0.55); border-radius: 4px; padding: 2px; pointer-events: none; }
  .label {
    padding: 4px 4px 0; font-size: 12px; line-height: 16px; text-align: center; word-break: break-word;
    display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden;
  }
</style>
