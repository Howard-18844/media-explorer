<script lang="ts">
  import { onDestroy } from 'svelte'
  import type { Entry } from '../lib/api'
  import ThumbImg from './ThumbImg.svelte'
  import HoverMedia from './HoverMedia.svelte'
  import KindIcon from './KindIcon.svelte'
  import { tileBadges } from '../lib/library'
  import { fraction, resumeAt } from '../lib/progress'
  import { player } from '../lib/player.svelte'

  let { entry, size, inLibrary = false, hovering, hoverSound, hoverVolume, onEnter, onLeave, onTouchStart, onTouchEnd }: {
    entry: Entry
    inLibrary?: boolean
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
  const badges = $derived(tileBadges(entry, inLibrary))
  const hoverable = $derived(!entry.broken && !entry.offline && (!!entry.item?.hover || (entry.kind === 'video' && !entry.item && !!entry.thumb)))
  const iconSize = $derived(Math.round(size * 0.4))
  // An item folder without a usable tile shows the icon of its main files.
  const itemKind = $derived(entry.item?.mainKind ?? 'audio')
  const prog = $derived(entry.kind === 'video' || entry.kind === 'audio' ? player.progressFor(entry) : null)
  const showProg = $derived(resumeAt(prog) > 0)
  const tags = $derived(entry.tags?.slice(0, 2) ?? [])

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

<div class="tile" class:offline={badges.offline} role="presentation" onpointerenter={enter} onpointerleave={leave} onpointermove={move}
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
    {#if tags.length}
      <div class="tags">{#each tags as t (t)}<span class="tag">{t}</span>{/each}</div>
    {/if}
    {#if showProg}<div class="prog" aria-hidden="true"><span style="width:{fraction(prog) * 100}%"></span></div>{/if}
    {#if isItem || badges.location || badges.offline}
      <div class="badges">
        {#if isItem}<span class="badge" aria-hidden="true"><KindIcon kind="dir" size={16} /></span>{/if}
        {#if badges.location}<span class="badge text loc">{badges.location}</span>{/if}
        {#if badges.offline}<span class="badge text off">💾 offline</span>{/if}
      </div>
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
  .tile.offline { opacity: 0.45; }
  .thumb { background: var(--surface-3); transition: transform 0.15s var(--ease), box-shadow 0.15s var(--ease); }
  .tile:hover .thumb { box-shadow: var(--shadow); }
  .tags { position: absolute; top: 5px; left: 5px; right: 5px; display: flex; gap: 4px; pointer-events: none; }
  .tag { min-width: 0; max-width: 100%; padding: 1px 7px; border-radius: 999px; background: rgba(0, 0, 0, 0.62); color: #fff; font-size: 11px; font-weight: 600; line-height: 16px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; backdrop-filter: blur(4px); }
  .prog { position: absolute; left: 0; right: 0; bottom: 0; height: 4px; background: rgba(255, 255, 255, 0.25); pointer-events: none; }
  .prog span { display: block; height: 100%; background: var(--accent); }
  .badges { position: absolute; left: 5px; bottom: 8px; right: 4px; display: flex; gap: 4px; align-items: center; pointer-events: none; }
  .badge { display: grid; flex: none; background: rgba(0, 0, 0, 0.6); border-radius: 6px; padding: 2px; color: #fff; }
  .badge.text { flex: 0 1 auto; min-width: 0; padding: 1px 5px; color: #fff; font-size: 11px; line-height: 16px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .label {
    padding: 6px 4px 0; font-size: 12.5px; font-weight: 500; line-height: 16px; text-align: center; word-break: break-word;
    display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden;
  }
</style>
