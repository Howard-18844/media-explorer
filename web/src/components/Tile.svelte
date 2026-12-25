<script lang="ts">
  import { tagName } from '../lib/tagWords.svelte'
  import { jaLang } from '../lib/i18n.svelte'
  import { t as tx } from '../lib/i18n.svelte'
  import Icon from './Icon.svelte'
  import { itemLoc } from '../lib/nav'
  import { cardFor, nameOf, sfw, tipOf } from '../lib/sfw.svelte'
  import { cards } from '../lib/cards.svelte'
  import { fmtTime } from '../lib/time'
  import CoverBadge from './CoverBadge.svelte'
  import WorkWords from './WorkWords.svelte'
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

  // Fingers have no right-click (a long press plays the preview), so a button opens the same menu.
  function more(e: MouseEvent) {
    e.currentTarget!.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: e.clientX, clientY: e.clientY }))
  }

  onDestroy(() => {
    clearTimeout(pressTimer)
    onLeave(entry.id)
  })
  const card = $derived(cardFor(entry))
  const words = $derived(!cards.compact && !!entry.work)
  // The code has the top corner of the cover; the user's own tags go under it, or among the words.
  const onCover = $derived(words ? [] : tags)
  // Marks sit in the other corner, a row lower where they would meet something.
  const marksRow = $derived((onCover.length ? 1 : 0) + (card.code && (onCover.length || size < 176) ? 1 : 0))
</script>

<div class="tile" data-go={entry.kind !== 'dir' || entry.offline ? undefined : isItem ? itemLoc(entry.path) : entry.path} class:offline={badges.offline} role="presentation" onpointerenter={enter} onpointerleave={leave} onpointermove={move}
  onpointerdown={down} onpointerup={up} onpointercancel={up} oncontextmenu={ctx}>
  <div class="thumb" data-cover={entry.kind === 'dir' ? entry.path : undefined} style="height:{size}px" bind:this={frame}>
    {#if entry.kind !== 'dir' && entry.broken}
      <div class="broken" title={entry.broken}><Icon name="warn" size={30} /></div>
    {:else if isItem}
      {#if entry.item!.tile}
        <ThumbImg url={entry.item!.tile + '&v=' + v} kind={itemKind} {iconSize} />
      {:else}
        <KindIcon kind={itemKind} size={iconSize} />
      {/if}
    {:else if entry.kind === 'dir'}
      {#if entry.cover}
        <ThumbImg url={entry.cover + '&v=' + v} kind="dir" {iconSize} />
      {:else if entry.mosaic?.length}
        <div class="mosaic" class:one={entry.mosaic.length < 4}>
          {#each entry.mosaic.slice(0, entry.mosaic.length < 4 ? 1 : 4) as id (id)}
            <div class="mcell"><ThumbImg url={'/api/thumb/' + id + '?v=256'} quiet={false} /></div>
          {/each}
        </div>
      {:else}
        <KindIcon kind="dir" size={iconSize} />
      {/if}
    {:else if entry.thumb}
      <ThumbImg url={entry.thumb + '&v=' + v} kind={entry.kind} {iconSize} />
    {:else}
      <KindIcon kind={entry.kind} size={iconSize} />
    {/if}
    {#if hovering && hoverable}
      <HoverMedia {entry} {frac} {hoverSound} {hoverVolume} />
    {/if}
    {#if card.code}<CoverBadge code={card.code} age={card.age} small={size < 150} />{/if}
    {#if onCover.length}
      <div class="tags" class:low={!!card.code}>{#each onCover as t (t)}<span class="tag">{tagName(t)}</span>{/each}</div>
    {/if}
    {#if entry.watched || entry.watchedCount || entry.favorite}
      <div class="marks" style="top:{6 + marksRow * 24}px">
        {#if entry.favorite}
          <span class="mk fav" role="img" aria-label={tx('Favourite')}><svg viewBox="0 0 16 16"><path d="M8 13.5S2.5 10.2 2.5 6.3A2.8 2.8 0 018 5a2.8 2.8 0 015.5 1.3C13.5 10.2 8 13.5 8 13.5z" /></svg></span>
        {/if}
        {#if entry.watched}
          <span class="mk seen" role="img" aria-label={tx('Watched')}><svg viewBox="0 0 16 16"><path d="M3 8.5l3.2 3.2L13 4.8" /></svg></span>
        {:else if entry.watchedCount}
          <span class="mk part" title={tx('Watched {n} of {total}', { n: entry.watchedCount ?? 0, total: entry.mediaCount ?? 0 })}>{entry.watchedCount}/{entry.mediaCount}</span>
        {/if}
      </div>
    {/if}
    <button class="more" aria-label={tx('More for {name}', { name: nameOf(entry) })} tabindex="-1" onpointerdown={(e) => e.stopPropagation()}
      ondblclick={(e) => e.stopPropagation()} onclick={more}><Icon name="dots" size={18} /></button>
    {#if showProg}<div class="prog" aria-hidden="true"><span style="width:{fraction(prog) * 100}%"></span></div>{/if}
    {#if isItem || card.playMs || badges.location || badges.offline}
      <div class="badges">
        {#if card.playMs}<span class="badge text" style="flex:none">{fmtTime(card.playMs)}</span>
        {:else if isItem}<span class="badge" aria-hidden="true"><KindIcon kind="dir" size={16} /></span>{/if}
        {#if badges.location && size >= 150 && !sfw.hides(entry.path)}<span class="badge text loc">{badges.location}</span>{/if}
        {#if badges.offline}<span class="badge text off"><Icon name="drive" size={12} />{tx('Offline')}</span>{/if}
      </div>
    {/if}
  </div>
  <div class="label" lang={jaLang(card.title)} title={tipOf(entry)}>{card.title}</div>
  {#if words}<WorkWords {card} own={tags} rows={2} />{/if}
</div>

<style>
  .tile { height: 100%; display: flex; flex-direction: column; -webkit-touch-callout: none; }
  .thumb { flex: none; position: relative; display: flex; align-items: center; justify-content: center; overflow: hidden; width: 100%; border-radius: var(--radius); }
  /* A hairline keeps the edge of a dark cover visible. */
  .thumb::after { content: ''; position: absolute; inset: 0; border-radius: inherit; box-shadow: var(--edge); pointer-events: none; }
  .mosaic { width: 100%; height: 100%; display: grid; grid-template: 1fr 1fr / 1fr 1fr; gap: 2px; background: var(--border); }
  .mosaic.one { grid-template: 1fr / 1fr; }
  .mcell { overflow: hidden; min-width: 0; min-height: 0; background: var(--surface); display: grid; }
  .broken { display: grid; place-items: center; width: 100%; height: 100%; font-size: 32px; color: var(--danger); }
  .tile.offline { opacity: 0.45; }
  .thumb { background: var(--surface-3); transition: box-shadow 0.2s var(--ease); }
  .thumb :global(> img) { transition: transform 0.45s var(--ease), opacity 0.25s; }
  @media (hover: hover) { .tile:hover .thumb :global(> img) { transform: scale(1.035); } }
  .tile:hover .thumb { box-shadow: var(--shadow); }
  .tags { position: absolute; top: 5px; left: 5px; right: 5px; display: flex; gap: 4px; pointer-events: none; }
  .tag { min-width: 0; max-width: 100%; padding: 1px 7px; border-radius: 999px; background: rgba(0, 0, 0, 0.62); color: #fff; font-size: 11px; font-weight: 600; line-height: 16px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; backdrop-filter: blur(4px); }
  .marks { position: absolute; right: 6px; display: flex; gap: 4px; pointer-events: none; }
  .tags.low { top: 30px; }
  .mk { display: grid; place-items: center; height: 22px; min-width: 22px; border-radius: 999px; background: rgba(0, 0, 0, 0.7); color: #fff; }
  .mk svg { width: 14px; height: 14px; fill: none; stroke: currentColor; stroke-width: 2.2; stroke-linecap: round; stroke-linejoin: round; }
  .mk.fav { color: #ebcf9f; }
  .mk.fav svg { fill: currentColor; }
  .mk.seen { background: rgba(0, 0, 0, 0.7); color: #a9dab4; }
  .mk.part { padding: 0 8px; font-size: 11px; font-weight: 600; font-variant-numeric: tabular-nums; }
  .more { display: none; position: absolute; right: 2px; bottom: 6px; width: 34px; height: 34px; padding: 0; border: 0; border-radius: 999px; background: rgba(0, 0, 0, 0.6); color: #fff; font-size: 18px; line-height: 1; }
  @media (pointer: coarse) {
    .more { display: grid; place-items: center; }
  }
  .prog { position: absolute; left: 0; right: 0; bottom: 0; height: 3px; background: rgba(0, 0, 0, 0.55); pointer-events: none; z-index: 1; }
  .prog span { display: block; height: 100%; background: #e2bf83; }
  .badges { position: absolute; left: 6px; bottom: 6px; right: 4px; display: flex; gap: 4px; align-items: center; pointer-events: none; }
  @media (pointer: coarse) { .badges { right: 40px; } }
  .badge { display: grid; flex: none; background: rgba(0, 0, 0, 0.6); border-radius: 6px; padding: 3px; color: #fff; }
  .badge :global(.ki) { color: #fff; }
  .badge.text { display: flex; align-items: center; gap: 4px; flex: 0 1 auto; min-width: 0; padding: 2px 7px; color: #fff; font-size: 11px; line-height: 16px; font-variant-numeric: tabular-nums; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .badge.loc { display: block; }
  .label {
    flex: none; padding: 0 4px; margin-top: 8px; font-size: 13px; font-weight: 500; line-height: 17px; word-break: break-word;
    display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden;
  }
</style>
