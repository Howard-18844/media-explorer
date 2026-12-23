<script lang="ts">
  import { untrack } from 'svelte'
  import { native } from '../lib/native'
  import { player } from '../lib/player.svelte'
  import { say } from '../lib/playerText.svelte'
  import { subsNow } from '../lib/subsNow.svelte'
  import FloatingLine from './FloatingLine.svelte'

  // Where a browser has no window of its own for it: a small panel in the page that can be moved.
  const KEY = 'me.floatPos'
  let el: HTMLDivElement | undefined = $state()
  let pos = $state(read())
  function read(): { x: number; y: number } {
    try {
      const p = JSON.parse(localStorage.getItem(KEY) ?? '') as { x: number; y: number }
      if (Number.isFinite(p.x) && Number.isFinite(p.y)) return p
    } catch { /* none kept */ }
    return { x: 16, y: 72 }
  }
  // It stays inside the page, however the window has changed since.
  function place(x: number, y: number) {
    const w = el?.offsetWidth ?? 0, h = el?.offsetHeight ?? 0
    pos = { x: Math.max(0, Math.min(x, innerWidth - w)), y: Math.max(0, Math.min(y, innerHeight - h)) }
  }
  function keep() {
    try { localStorage.setItem(KEY, JSON.stringify(pos)) } catch { /* private mode */ }
  }
  // Only when it appears: place() sets what it would read.
  $effect(() => { if (el) untrack(() => place(pos.x, pos.y)) })
  $effect(() => { if (!player.current) subsNow.close() })
  // The Android app draws its own window, over other apps too, instead of the panel here.
  const phone = native?.floatLyrics ? native : null
  $effect(() => { phone?.floatLyrics!(JSON.stringify({ on: subsNow.floating, line: subsNow.line, next: subsNow.next, look: subsNow.look })) })

  let from: { x: number; y: number } | null = null
  function down(e: PointerEvent) {
    if ((e.target as Element).closest('button')) return
    from = { x: e.clientX - pos.x, y: e.clientY - pos.y }
    el?.setPointerCapture(e.pointerId)
  }
  const move = (e: PointerEvent) => { if (from) place(e.clientX - from.x, e.clientY - from.y) }
  function up() {
    if (from) keep()
    from = null
  }
  function key(e: KeyboardEvent) {
    const d = { ArrowLeft: [-20, 0], ArrowRight: [20, 0], ArrowUp: [0, -20], ArrowDown: [0, 20] }[e.key]
    if (!d || e.target !== el) return
    e.preventDefault()
    e.stopPropagation() // the arrows do not seek while the panel has the keys
    place(pos.x + d[0], pos.y + d[1])
    keep()
  }
</script>

<svelte:window onresize={() => place(pos.x, pos.y)} />

{#if subsNow.floating && !phone}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <div class="floating" bind:this={el} role="group" tabindex="0" aria-label={say('Floating lyrics, move with the arrow keys')}
    style="left:{pos.x}px;top:{pos.y}px" onpointerdown={down} onpointermove={move} onpointerup={up} onpointercancel={up} onkeydown={key}>
    <FloatingLine />
  </div>
{/if}

<style>
  .floating { position: fixed; z-index: 68; width: min(420px, 100vw); border: 1px solid rgba(255, 255, 255, 0.12); border-radius: var(--radius-lg); overflow: hidden; box-shadow: var(--shadow-lg); cursor: move; touch-action: none; user-select: none; }
</style>
